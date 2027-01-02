// 模块职责：提示词优化引擎 HTTP 层——compress（对话祖先链压缩重写）与
// judge（多候选回复裁判评分排名），均为一次性非流式 REST（统一响应信封），
// 共享每用户单飞锁与积分预扣/结算逻辑（beginOptimizeRun）。
// 调用链路：POST /api/v1/projects/{id}/optimize/{compress|judge}
//
//	→ OptimizeHandler → repo（归属校验/祖先链/候选节点/评分落库）
//	→ billing.RunLocker + billing.Ledger → optimizer.Compress/Judge
//	→ 各上游模型平台（单次 HTTP 调用，90s 超时）。
//
// 关键不变量 / 安全边界：
//   - 计费：预扣 2 积分，成功实扣 1、失败全额退；结算在 Ledger 内部使用独立
//     context.Background()+超时，客户端断连不影响退款落账。
//   - done 回调必须 defer：先结算再放锁，任何 early-return 路径都不能泄漏锁或吞掉预扣。
//   - BYOK 密钥仅经 X-BYOK-Config 头进入局部变量，零持久化零日志。

package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/billing"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/llm"
	"forkcraft/backend/internal/optimizer"
	"forkcraft/backend/internal/repo"
)

// 请求护栏：64KB 体上限、judge 候选至多 6 个、单次上游调用 90s 超时。
const (
	optimizeMaxBodyBytes  = 64 << 10
	optimizeMaxCandidates = 6
	optimizeTimeout       = 90 * time.Second
)

var defaultOptimizeModels = map[string]string{
	llm.ProviderSiliconFlow:   "deepseek-ai/DeepSeek-V3",
	llm.ProviderAliyunBailian: "qwen-plus",
	llm.ProviderVolcengine:    "doubao-1-5-lite-32k-250115",
}

// OptimizeStore isolates optimizer handlers from concrete persistence for testing.
type OptimizeStore interface {
	GetProjectForOwner(ctx context.Context, projectID, ownerID string) (*repo.ProjectRecord, error)
	GetAncestorChain(ctx context.Context, projectID, parentNodeID string, prunedNodeIDs []string) ([]repo.ChainNode, error)
	LoadCandidateNodes(ctx context.Context, projectID string, nodeIDs []string) ([]repo.CandidateNode, error)
	SaveEvalScores(ctx context.Context, projectID, nodeID string, scoresJSON []byte) error
}

type poolOptimizeStore struct {
	pool *db.Pool
}

func (s poolOptimizeStore) GetProjectForOwner(ctx context.Context, projectID, ownerID string) (*repo.ProjectRecord, error) {
	return repo.GetProjectForOwner(ctx, s.pool, projectID, ownerID)
}

func (s poolOptimizeStore) GetAncestorChain(ctx context.Context, projectID, parentNodeID string, prunedNodeIDs []string) ([]repo.ChainNode, error) {
	return repo.GetAncestorChain(ctx, s.pool, projectID, parentNodeID, prunedNodeIDs)
}

func (s poolOptimizeStore) LoadCandidateNodes(ctx context.Context, projectID string, nodeIDs []string) ([]repo.CandidateNode, error) {
	return repo.LoadCandidateNodes(ctx, s.pool, projectID, nodeIDs)
}

func (s poolOptimizeStore) SaveEvalScores(ctx context.Context, projectID, nodeID string, scoresJSON []byte) error {
	return repo.SaveEvalScores(ctx, s.pool, projectID, nodeID, scoresJSON)
}

type OptimizeHandler struct {
	store      OptimizeStore
	cfg        config.Config
	httpClient *http.Client
	logger     *slog.Logger
	ledger     *billing.Ledger
	locker     billing.RunLocker
}

func NewOptimizeHandler(pool *db.Pool, cfg config.Config) *OptimizeHandler {
	h := NewOptimizeHandlerWithStore(poolOptimizeStore{pool: pool}, cfg)
	if pool != nil {
		h.WithBilling(billing.NewLedger(pool), billing.NewRunLocker(cfg.RedisAddr))
	}
	return h
}

func NewOptimizeHandlerWithStore(store OptimizeStore, cfg config.Config) *OptimizeHandler {
	return &OptimizeHandler{
		store:      store,
		cfg:        cfg,
		httpClient: &http.Client{},
		logger:     slog.Default(),
	}
}

// WithBilling injects the credit ledger and per-user run locker (used by
// production wiring and tests; nil disables the respective behavior).
func (h *OptimizeHandler) WithBilling(ledger *billing.Ledger, locker billing.RunLocker) *OptimizeHandler {
	h.ledger = ledger
	h.locker = locker
	return h
}

func (h *OptimizeHandler) loggerOrDefault() *slog.Logger {
	if h.logger != nil {
		return h.logger
	}
	return slog.Default()
}

// beginOptimizeRun enforces the per-user single-flight lock and, in credits
// mode, pre-holds 2 credits. The returned done callback settles the hold
// (actual=1 on success, full refund otherwise) and releases the lock; it must
// always be deferred. ok=false means an error response was already written.
// 结算走 Ledger 的独立 background ctx（见 SettleCreditsWithReason），断连不吞退款；
// 预扣失败必须立刻放锁，否则用户会被锁死到 TTL 过期。
func (h *OptimizeHandler) beginOptimizeRun(w http.ResponseWriter, r *http.Request, ownerID, reqID, mode string) (done func(success bool), ok bool) {
	release := func() {}
	if h.locker != nil {
		rel, acquired, err := h.locker.Acquire(r.Context(), ownerID, optimizeTimeout+15*time.Second)
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
			return nil, false
		}
		if !acquired {
			httpx.WriteErrorWithMessage(w, http.StatusTooManyRequests, httpx.CodeRateLimited, reqID,
				"当前已有正在运行的对比任务，请稍候或先停止当前任务")
			return nil, false
		}
		release = rel
	}

	settle := func(bool) {}
	if mode == "credits" && h.ledger != nil {
		const heldAmount = 2
		if _, err := h.ledger.HoldCredits(r.Context(), ownerID, heldAmount, billing.ReasonOptimizeHold, reqID); err != nil {
			release()
			if errors.Is(err, billing.ErrInsufficientCredits) {
				httpx.WriteErrorWithMessage(w, http.StatusPaymentRequired, httpx.CodeInsufficientCredits, reqID,
					"平台积分余额不足，请先兑换充值卡密或切换为自有 API Key")
				return nil, false
			}
			writeStoreError(w, reqID, err)
			return nil, false
		}
		settle = func(success bool) {
			actual := 0
			if success {
				actual = 1
			}
			if _, err := h.ledger.SettleCreditsWithReason(ownerID, heldAmount, actual, reqID, billing.ReasonOptimizeSettle); err != nil {
				h.loggerOrDefault().Warn("optimize_settle_failed", "request_id", reqID)
			}
		}
	}

	return func(success bool) {
		settle(success)
		release()
	}, true
}

type optimizeCompressRequest struct {
	TargetNodeID string `json:"target_node_id"`
	Mode         string `json:"mode"`
	Provider     string `json:"provider"`
	ModelName    string `json:"model_name"`
}

type optimizeJudgeRequest struct {
	CandidateNodeIDs []string `json:"candidate_node_ids"`
	Mode             string   `json:"mode"`
	Provider         string   `json:"provider"`
	ModelName        string   `json:"model_name"`
}

type optimizeFailure struct {
	status  int
	code    int
	message string
}

func badOptimizeRequest(message string) *optimizeFailure {
	return &optimizeFailure{status: http.StatusBadRequest, code: httpx.CodeBadRequest, message: message}
}

func writeOptimizeFailure(w http.ResponseWriter, reqID string, f *optimizeFailure) {
	if f == nil {
		return
	}
	if f.message == "" {
		httpx.WriteError(w, f.status, f.code, reqID)
		return
	}
	httpx.WriteErrorWithMessage(w, f.status, f.code, reqID, f.message)
}

// writeOptimizerError 将 optimizer 错误码映射为 HTTP 状态与固定中文文案；
// 不回显上游原始响应，避免泄漏密钥或内部实现细节。
func writeOptimizerError(w http.ResponseWriter, reqID string, err error) {
	code := optimizer.ErrorCode(err)
	status := http.StatusBadGateway
	httpCode := httpx.CodeInternal
	message := "上游模型调用失败"

	switch code {
	case "UPSTREAM_AUTH":
		message = "上游模型鉴权失败，请检查密钥配置"
	case "UPSTREAM_RATE_LIMIT":
		message = "上游模型请求过于频繁，请稍后重试"
	case "UPSTREAM_TIMEOUT":
		status = http.StatusGatewayTimeout
		message = "上游模型响应超时，请稍后重试"
	case "UPSTREAM_UNREACHABLE":
		message = "无法连接上游模型服务"
	case "INVALID_JSON", "INVALID_SCHEMA", "UPSTREAM_BAD_RESPONSE", "UPSTREAM_EMPTY", "UPSTREAM_RESPONSE_TOO_LARGE":
		message = "上游模型返回格式异常"
	case "INVALID_BASE_URL":
		status = http.StatusBadRequest
		httpCode = httpx.CodeBadRequest
		message = "无效的上游接口地址"
	case "INVALID_MODEL":
		status = http.StatusBadRequest
		httpCode = httpx.CodeBadRequest
		message = "缺少模型名称"
	case "CONTEXT_CANCELED":
		status = http.StatusRequestTimeout
		message = "请求已取消"
	}
	httpx.WriteErrorWithMessage(w, status, httpCode, reqID, message)
}

// setupOptimizeRequest 是 Compress/Judge 共享的请求前置检查：鉴权（401）、
// 项目 UUID 格式（400）、64KB 限长解码 JSON 到 body（400）、归属校验
// （仅项目所有者可优化；不存在/非本人统一 404，存储故障 500）。
// 失败时自行写错误响应并返回 ok=false，调用方直接 return。
func (h *OptimizeHandler) setupOptimizeRequest(w http.ResponseWriter, r *http.Request, reqID string, body any) (ownerID, projectID string, ok bool) {
	ownerID, ok = auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return "", "", false
	}

	projectID = strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid project id")
		return "", "", false
	}

	r.Body = http.MaxBytesReader(w, r.Body, optimizeMaxBodyBytes)
	if err := json.NewDecoder(r.Body).Decode(body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "request body too large")
			return "", "", false
		}
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return "", "", false
	}

	project, err := h.store.GetProjectForOwner(r.Context(), projectID, ownerID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return "", "", false
	}
	if project == nil {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return "", "", false
	}
	return ownerID, projectID, true
}

// Compress handles POST /api/v1/projects/{id}/optimize/compress.
func (h *OptimizeHandler) Compress(w http.ResponseWriter, r *http.Request) {
	// 步骤 1：共享前置检查（鉴权/体限额/归属），再做 target_node_id 与计费模式校验。
	reqID := httpx.RequestIDFromContext(r.Context())
	var req optimizeCompressRequest
	ownerID, projectID, ok := h.setupOptimizeRequest(w, r, reqID, &req)
	if !ok {
		return
	}

	req.TargetNodeID = strings.TrimSpace(req.TargetNodeID)
	if req.TargetNodeID == "" {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "target_node_id is required")
		return
	}
	if !isUUID(req.TargetNodeID) {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "target_node_id must be a valid UUID")
		return
	}

	mode, provider, modelName, fail := normalizeOptimizeMode(req.Mode, req.Provider, req.ModelName)
	if fail != nil {
		writeOptimizeFailure(w, reqID, fail)
		return
	}

	// 步骤 2：resolveTarget 按模式解析上游地址与密钥
	// （BYOK 头瞬态凭证或平台环境变量密钥），失败即 4xx/5xx 返回。
	target, fail := h.resolveTarget(r, mode, provider, modelName)
	if fail != nil {
		writeOptimizeFailure(w, reqID, fail)
		return
	}

	// 步骤 3：单飞锁 + 预扣 2 积分；succeeded 默认 false，
	// 任何失败早退路径都由 defer 全额退款并放锁。
	done, runOK := h.beginOptimizeRun(w, r, ownerID, reqID, mode)
	if !runOK {
		return
	}
	succeeded := false
	defer func() { done(succeeded) }()

	// 步骤 4：加载目标节点为止的祖先链，转成 optimizer 的对话轮次序列。
	chain, err := h.store.GetAncestorChain(r.Context(), projectID, req.TargetNodeID, nil)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if len(chain) == 0 {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	turns := make([]optimizer.DialogueTurn, 0, len(chain))
	for _, node := range chain {
		turns = append(turns, optimizer.DialogueTurn{
			NodeID:  node.ID,
			Role:    node.Role,
			Content: node.Content,
		})
	}

	// 步骤 5：90s 超时调用压缩引擎（单次非流式上游 HTTP）；
	// 客户端已断连则静默返回——响应写不出去，退款由 defer 兜底。
	callCtx, cancel := context.WithTimeout(r.Context(), optimizeTimeout)
	defer cancel()

	result, chat, err := optimizer.Compress(callCtx, h.httpClient, target, turns)
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		h.loggerOrDefault().Warn("optimize_compress_failed",
			"request_id", reqID,
			"project_id", projectID,
			"provider", target.Provider,
			"code", optimizer.ErrorCode(err),
		)
		writeOptimizerError(w, reqID, err)
		return
	}

	tokenIn, tokenOut := 0, 0
	if chat != nil {
		tokenIn, tokenOut = chat.TokenIn, chat.TokenOut
	}
	h.loggerOrDefault().Info("optimize_compress_ok",
		"request_id", reqID,
		"project_id", projectID,
		"provider", target.Provider,
		"mode", mode,
		"token_in", tokenIn,
		"token_out", tokenOut,
	)
	// 步骤 6：成功才实扣 1 积分（defer 结算 actual=1），返回压缩结果信封。
	succeeded = true
	httpx.WriteJSON(w, http.StatusOK, reqID, result)
}

// Judge handles POST /api/v1/projects/{id}/optimize/judge.
func (h *OptimizeHandler) Judge(w http.ResponseWriter, r *http.Request) {
	// 步骤 1：共享前置检查（鉴权/体限额/归属），再校验候选 ID（≤6、UUID、去重）与计费模式。
	reqID := httpx.RequestIDFromContext(r.Context())
	var req optimizeJudgeRequest
	ownerID, projectID, ok := h.setupOptimizeRequest(w, r, reqID, &req)
	if !ok {
		return
	}

	nodeIDs, msg := normalizeCandidateIDs(req.CandidateNodeIDs)
	if msg != "" {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, msg)
		return
	}

	mode, provider, modelName, fail := normalizeOptimizeMode(req.Mode, req.Provider, req.ModelName)
	if fail != nil {
		writeOptimizeFailure(w, reqID, fail)
		return
	}

	// 步骤 2：解析上游调用目标（同 Compress）。
	target, fail := h.resolveTarget(r, mode, provider, modelName)
	if fail != nil {
		writeOptimizeFailure(w, reqID, fail)
		return
	}

	// 步骤 3：单飞锁 + 预扣 2 积分，defer 保证失败全额退款并放锁。
	done, runOK := h.beginOptimizeRun(w, r, ownerID, reqID, mode)
	if !runOK {
		return
	}
	succeeded := false
	defer func() { done(succeeded) }()

	// 步骤 4：加载候选节点；数量必须与请求完全一致（任一 ID 不属于本项目即 404，
	// 防止跨项目偷评）。原始 prompt 取候选共同父节点的内容。
	nodes, err := h.store.LoadCandidateNodes(r.Context(), projectID, nodeIDs)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if len(nodes) != len(nodeIDs) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	candidates := make([]optimizer.JudgeCandidate, 0, len(nodes))
	originalPrompt := ""
	for _, n := range nodes {
		if originalPrompt == "" {
			originalPrompt = strings.TrimSpace(n.ParentContent)
		}
		modelName := strings.TrimSpace(n.ModelName)
		if modelName == "" {
			modelName = "unknown-model"
		}
		candidates = append(candidates, optimizer.JudgeCandidate{
			NodeID:      n.ID,
			ModelName:   modelName,
			Content:     n.Content,
			TokenIn:     n.TokenIn,
			TokenOut:    n.TokenOut,
			CostCredits: n.CostCredits,
			EstCostCNY:  n.EstCostCNY,
		})
	}

	// 步骤 5：90s 超时调用裁判引擎；断连则静默返回，退款由 defer 兜底。
	callCtx, cancel := context.WithTimeout(r.Context(), optimizeTimeout)
	defer cancel()

	result, chat, err := optimizer.Judge(callCtx, h.httpClient, target, optimizer.JudgeInput{
		Prompt:     originalPrompt,
		Candidates: candidates,
	})
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		h.loggerOrDefault().Warn("optimize_judge_failed",
			"request_id", reqID,
			"project_id", projectID,
			"provider", target.Provider,
			"code", optimizer.ErrorCode(err),
		)
		writeOptimizerError(w, reqID, err)
		return
	}

	// 步骤 6：逐候选持久化评分（供工作台展示与后续 fork 决策）；
	// 任一保存失败即报错退出（succeeded 仍为 false，全额退款）。
	for _, ranking := range result.ModelRankings {
		payload, err := json.Marshal(ranking)
		if err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
			return
		}
		if err := h.store.SaveEvalScores(callCtx, projectID, ranking.NodeID, payload); err != nil {
			if r.Context().Err() != nil {
				return
			}
			h.loggerOrDefault().Warn("optimize_judge_save_failed",
				"request_id", reqID,
				"project_id", projectID,
				"node_id", ranking.NodeID,
			)
			writeStoreError(w, reqID, err)
			return
		}
	}

	tokenIn, tokenOut := 0, 0
	if chat != nil {
		tokenIn, tokenOut = chat.TokenIn, chat.TokenOut
	}
	h.loggerOrDefault().Info("optimize_judge_ok",
		"request_id", reqID,
		"project_id", projectID,
		"provider", target.Provider,
		"mode", mode,
		"winner_node_id", result.WinnerNodeID,
		"token_in", tokenIn,
		"token_out", tokenOut,
	)
	// 步骤 7：成功实扣 1 积分并返回排名结果信封。
	succeeded = true
	httpx.WriteJSON(w, http.StatusOK, reqID, result)
}

// normalizeOptimizeMode 规范化计费模式与提供方：byok 模式强制 provider=byok；
// credits 模式拒绝 byok provider 并校验平台白名单，防止计费口径被绕过。
func normalizeOptimizeMode(mode, provider, modelName string) (string, string, string, *optimizeFailure) {
	m := strings.ToLower(strings.TrimSpace(mode))
	if m == "" {
		m = "credits"
	}
	if m != "credits" && m != "byok" {
		return "", "", "", badOptimizeRequest("mode must be credits or byok")
	}
	p := strings.ToLower(strings.TrimSpace(provider))
	name := strings.TrimSpace(modelName)
	if len(name) > 128 {
		return "", "", "", badOptimizeRequest("model_name is too long")
	}
	if m == "byok" {
		if p != "" && p != llm.ProviderBYOK {
			return "", "", "", badOptimizeRequest("provider must be byok in byok mode")
		}
		p = llm.ProviderBYOK
	} else {
		if p == "" {
			p = llm.ProviderSiliconFlow
		}
		if p == llm.ProviderBYOK {
			return "", "", "", badOptimizeRequest("provider byok requires mode=byok")
		}
		if !llm.KnownProvider(p) {
			return "", "", "", badOptimizeRequest("unsupported provider")
		}
	}
	return m, p, name, nil
}

// resolveTarget 解析上游调用目标：byok 模式用请求头瞬态凭证（必须显式指定模型），
// 平台模式回退默认模型并读取环境变量密钥；密钥只存在于返回的 Target 结构中。
func (h *OptimizeHandler) resolveTarget(r *http.Request, mode, provider, modelName string) (optimizer.Target, *optimizeFailure) {
	if mode == "byok" {
		if modelName == "" {
			return optimizer.Target{}, badOptimizeRequest("model_name is required in byok mode")
		}
		// X-BYOK-Config is only ever held in a local variable, never logged or persisted.
		rawHeader := r.Header.Get("X-BYOK-Config")
		baseURL, apiKey, err := parseOptimizeBYOK(rawHeader)
		if err != nil || baseURL == "" || apiKey == "" {
			return optimizer.Target{}, badOptimizeRequest("invalid X-BYOK-Config header")
		}
		return optimizer.Target{
			BaseURL:  baseURL,
			APIKey:   apiKey,
			Model:    modelName,
			Provider: llm.ProviderBYOK,
		}, nil
	}

	if modelName == "" {
		modelName = defaultOptimizeModels[provider]
	}
	if modelName == "" {
		return optimizer.Target{}, badOptimizeRequest("model_name is required")
	}
	apiKey := llm.EnvAPIKey(provider)
	if apiKey == "" {
		return optimizer.Target{}, &optimizeFailure{
			status:  http.StatusBadGateway,
			code:    httpx.CodeInternal,
			message: "平台未配置该模型的 API Key",
		}
	}
	return optimizer.Target{
		BaseURL:  llm.ResolveBaseURL(provider),
		APIKey:   apiKey,
		Model:    modelName,
		Provider: provider,
	}, nil
}

func normalizeCandidateIDs(rawIDs []string) ([]string, string) {
	if len(rawIDs) == 0 {
		return nil, "candidate_node_ids is required"
	}
	if len(rawIDs) > optimizeMaxCandidates {
		return nil, "candidate_node_ids must contain at most 6 nodes"
	}
	ids := make([]string, 0, len(rawIDs))
	seen := make(map[string]struct{}, len(rawIDs))
	for _, raw := range rawIDs {
		id := strings.TrimSpace(raw)
		if !isUUID(id) {
			return nil, "candidate_node_ids must contain valid UUIDs"
		}
		if _, dup := seen[id]; dup {
			return nil, "duplicate candidate_node_ids"
		}
		seen[id] = struct{}{}
		ids = append(ids, id)
	}
	return ids, ""
}

// parseOptimizeBYOK accepts either a single credential object
// {"base_url":"...","api_key":"..."} or a slot map {"slot_0":{...}}, in raw or
// base64-encoded JSON. Returned values stay in local variables only.
func parseOptimizeBYOK(rawHeader string) (string, string, error) {
	raw := strings.TrimSpace(rawHeader)
	if raw == "" {
		return "", "", errors.New("empty byok config")
	}
	if len(raw) > replayMaxBYOKHeaderSize {
		return "", "", errors.New("byok config too large")
	}

	candidates := [][]byte{[]byte(raw)}
	if decoded, err := decodeBase64Flexible(raw); err == nil {
		candidates = append(candidates, decoded)
	}

	for _, data := range candidates {
		var single byokCredential
		if err := json.Unmarshal(data, &single); err == nil {
			if base, key := strings.TrimSpace(single.BaseURL), strings.TrimSpace(single.APIKey); base != "" && key != "" {
				return base, key, nil
			}
		}

		var cfg map[string]byokCredential
		if err := json.Unmarshal(data, &cfg); err == nil && len(cfg) > 0 {
			// 槽位映射按 optimizer/default/slot_0 优先，否则按键名排序取首个有效
			// 凭证——map 遍历无序，排序保证同一配置每次解析结果确定。
			for _, preferred := range []string{"optimizer", "default", "slot_0"} {
				if cred, ok := cfg[preferred]; ok {
					base, key := strings.TrimSpace(cred.BaseURL), strings.TrimSpace(cred.APIKey)
					if base != "" && key != "" {
						return base, key, nil
					}
				}
			}
			keys := make([]string, 0, len(cfg))
			for k := range cfg {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				cred := cfg[k]
				base, key := strings.TrimSpace(cred.BaseURL), strings.TrimSpace(cred.APIKey)
				if base != "" && key != "" {
					return base, key, nil
				}
			}
		}
	}
	return "", "", errors.New("invalid byok config")
}
