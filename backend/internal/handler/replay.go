package handler

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"forkcraft/backend/internal/artifact"
	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/billing"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/llm"
	"forkcraft/backend/internal/repo"
	"forkcraft/backend/internal/sandbox"
	"forkcraft/backend/internal/ucas"
)

const (
	replayMaxTargets        = 3
	replayMaxBodyBytes      = 1 << 20
	replayMaxBYOKHeaderSize = 64 << 10
	replayTotalTimeout      = 120 * time.Second
	replaySlotTimeout       = 60 * time.Second
)

// ReplayStore isolates the replay handler from concrete persistence for testing.
type ReplayStore interface {
	GetProjectForOwner(ctx context.Context, projectID, ownerID string) (*repo.ProjectRecord, error)
	GetAncestorChain(ctx context.Context, projectID, parentNodeID string, prunedNodeIDs []string) ([]repo.ChainNode, error)
	InsertUserReplayNode(ctx context.Context, in repo.UserReplayNode) (string, error)
	InsertAssistantReplayNode(ctx context.Context, in repo.AssistantReplayNode) (string, error)
	InsertArtifact(ctx context.Context, projectID, artifactType, title, sourceCode string) (string, error)
	GetUserCreditBalance(ctx context.Context, userID string) (int, error)
}

// projectVerifierStore is an optional narrow extension implemented by
// poolReplayStore to auto-unlock the is_verified recommendation gate.
type projectVerifierStore interface {
	MarkProjectVerified(ctx context.Context, projectID string) error
}

type poolReplayStore struct {
	pool *db.Pool
}

func (s poolReplayStore) GetProjectForOwner(ctx context.Context, projectID, ownerID string) (*repo.ProjectRecord, error) {
	return repo.GetProjectForOwner(ctx, s.pool, projectID, ownerID)
}

func (s poolReplayStore) GetAncestorChain(ctx context.Context, projectID, parentNodeID string, prunedNodeIDs []string) ([]repo.ChainNode, error) {
	return repo.GetAncestorChain(ctx, s.pool, projectID, parentNodeID, prunedNodeIDs)
}

func (s poolReplayStore) InsertUserReplayNode(ctx context.Context, in repo.UserReplayNode) (string, error) {
	return repo.InsertUserReplayNode(ctx, s.pool, in)
}

func (s poolReplayStore) InsertAssistantReplayNode(ctx context.Context, in repo.AssistantReplayNode) (string, error) {
	return repo.InsertAssistantReplayNode(ctx, s.pool, in)
}

func (s poolReplayStore) InsertArtifact(ctx context.Context, projectID, artifactType, title, sourceCode string) (string, error) {
	return repo.InsertArtifact(ctx, s.pool, projectID, artifactType, title, sourceCode)
}

func (s poolReplayStore) GetUserCreditBalance(ctx context.Context, userID string) (int, error) {
	return repo.GetUserCreditBalance(ctx, s.pool, userID)
}

func (s poolReplayStore) MarkProjectVerified(ctx context.Context, projectID string) error {
	if s.pool == nil || s.pool.Raw() == nil {
		return db.ErrNotConfigured
	}
	_, err := s.pool.Raw().Exec(ctx,
		`UPDATE projects SET is_verified = TRUE, updated_at = NOW() WHERE id = $1::uuid`,
		projectID,
	)
	return err
}

type ReplayHandler struct {
	store   ReplayStore
	cfg     config.Config
	client  *llm.Client
	logger  *slog.Logger
	nowFunc func() time.Time
	ledger  *billing.Ledger
	locker  billing.RunLocker
}

func NewReplayHandler(pool *db.Pool, cfg config.Config) *ReplayHandler {
	h := NewReplayHandlerWithStore(poolReplayStore{pool: pool}, cfg)
	if pool != nil {
		h.WithBilling(billing.NewLedger(pool), billing.NewRunLocker(cfg.RedisAddr))
	}
	return h
}

func NewReplayHandlerWithStore(store ReplayStore, cfg config.Config) *ReplayHandler {
	return &ReplayHandler{
		store:   store,
		cfg:     cfg,
		client:  llm.NewClient(),
		logger:  slog.Default(),
		nowFunc: time.Now,
	}
}

// WithBilling injects the credit ledger and per-user run locker (used by
// production wiring and tests; nil disables the respective behavior).
func (h *ReplayHandler) WithBilling(ledger *billing.Ledger, locker billing.RunLocker) *ReplayHandler {
	h.ledger = ledger
	h.locker = locker
	return h
}

func (h *ReplayHandler) loggerOrDefault() *slog.Logger {
	if h.logger != nil {
		return h.logger
	}
	return slog.Default()
}

type replayTarget struct {
	SlotID    string `json:"slot_id"`
	Provider  string `json:"provider"`
	ModelName string `json:"model_name"`
}

type replayRequest struct {
	ParentNodeID  string         `json:"parent_node_id"`
	PrunedNodeIDs []string       `json:"pruned_node_ids"`
	BranchLabel   string         `json:"branch_label"`
	UserPrompt    string         `json:"user_prompt"`
	BillingMode   string         `json:"billing_mode"`
	Targets       []replayTarget `json:"targets"`
}

type byokCredential struct {
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
}

type SSEEvent struct {
	Type    string
	Payload any
}

type runStartPayload struct {
	UserNodeID string   `json:"user_node_id"`
	Slots      []string `json:"slots"`
}

type deltaPayload struct {
	SlotID string `json:"slot_id"`
	Delta  string `json:"delta"`
}

type artifactExtractedPayload struct {
	SlotID       string `json:"slot_id"`
	ArtifactID   string `json:"artifact_id"`
	ArtifactType string `json:"artifact_type"`
	SandboxURL   string `json:"sandbox_url"`
}

type runMetricsPayload struct {
	SlotID          string  `json:"slot_id"`
	AssistantNodeID string  `json:"assistant_node_id"`
	TokenIn         int     `json:"token_in"`
	TokenOut        int     `json:"token_out"`
	TTFTMs          int64   `json:"ttft_ms"`
	LatencyMs       int64   `json:"latency_ms"`
	CostCredits     int     `json:"cost_credits"`
	EstCostCNY      float64 `json:"est_cost_cny"`
	ModelFilingNo   string  `json:"model_filing_no"`
}

type runErrorPayload struct {
	SlotID  string `json:"slot_id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

type allDonePayload struct {
	BalanceAfter   int      `json:"balance_after"`
	CompletedSlots []string `json:"completed_slots"`
	FailedSlots    []string `json:"failed_slots"`
}

// Replay handles POST /api/v1/projects/{id}/replay/stream.
func (h *ReplayHandler) Replay(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	projectID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid project id")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, replayMaxBodyBytes)
	var req replayRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "request body too large")
			return
		}
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}

	normalizeReplayRequest(&req)
	if msg := validateReplayRequest(&req); msg != "" {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, msg)
		return
	}

	byok, err := parseBYOKConfig(r.Header.Get("X-BYOK-Config"))
	if err != nil {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid X-BYOK-Config header")
		return
	}

	project, err := h.store.GetProjectForOwner(r.Context(), projectID, ownerID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if project == nil {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	chain, err := h.store.GetAncestorChain(r.Context(), projectID, req.ParentNodeID, req.PrunedNodeIDs)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}

	if h.locker != nil {
		release, acquired, lockErr := h.locker.Acquire(r.Context(), ownerID, replayTotalTimeout+15*time.Second)
		if lockErr != nil {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
			return
		}
		if !acquired {
			httpx.WriteErrorWithMessage(w, http.StatusTooManyRequests, httpx.CodeRateLimited, reqID,
				"当前已有正在运行的对比任务，请稍候或先停止当前任务")
			return
		}
		defer release()
	}

	var (
		mu      sync.Mutex
		outcome = make(map[string]string, len(req.Targets))
	)

	platformSlots := make(map[string]struct{})
	if req.BillingMode == "credits" {
		for _, t := range req.Targets {
			if t.Provider != llm.ProviderBYOK {
				platformSlots[t.SlotID] = struct{}{}
			}
		}
	}
	heldAmount := 0
	var settleOnce sync.Once
	settleCredits := func() {}
	if len(platformSlots) > 0 && h.ledger != nil {
		heldAmount = len(platformSlots) * 2
		if _, err := h.ledger.HoldCredits(r.Context(), ownerID, heldAmount, billing.ReasonReplayHold, reqID); err != nil {
			if errors.Is(err, billing.ErrInsufficientCredits) {
				httpx.WriteErrorWithMessage(w, http.StatusPaymentRequired, httpx.CodeInsufficientCredits, reqID,
					"平台积分余额不足，请先兑换充值卡密或切换为自有 API Key")
				return
			}
			writeStoreError(w, reqID, err)
			return
		}
		settleCredits = func() {
			settleOnce.Do(func() {
				mu.Lock()
				actual := 0
				for slot := range platformSlots {
					if outcome[slot] == "completed" {
						actual += 2
					}
				}
				mu.Unlock()
				if actual > heldAmount {
					actual = heldAmount
				}
				if _, err := h.ledger.SettleCredits(ownerID, heldAmount, actual, reqID); err != nil {
					h.loggerOrDefault().Warn("replay_settle_failed", "request_id", reqID)
				}
			})
		}
		// SettleCredits uses its own background context, so client disconnects
		// still refund the unused hold.
		defer settleCredits()
	}

	messages := make([]llm.Message, 0, len(chain)+1)
	for _, node := range chain {
		role := node.Role
		if role != ucas.RoleSystem && role != ucas.RoleAssistant && role != ucas.RoleUser {
			role = ucas.RoleUser
		}
		messages = append(messages, llm.Message{Role: role, Content: node.Content})
	}
	messages = append(messages, llm.Message{Role: ucas.RoleUser, Content: req.UserPrompt})

	userNodeID, err := h.store.InsertUserReplayNode(r.Context(), repo.UserReplayNode{
		ProjectID:    project.ID,
		ParentNodeID: req.ParentNodeID,
		BranchLabel:  req.BranchLabel,
		Content:      req.UserPrompt,
	})
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)

	streamCtx, cancel := context.WithTimeout(r.Context(), replayTotalTimeout)
	defer cancel()

	slots := make([]string, 0, len(req.Targets))
	for _, target := range req.Targets {
		slots = append(slots, target.SlotID)
	}

	writeFailed := false
	emitFrame := func(event string, payload any) {
		if writeFailed {
			return
		}
		if err := writeSSEFrame(w, event, payload); err != nil {
			writeFailed = true
			cancel()
			return
		}
		flusher.Flush()
	}

	emitFrame("run_start", runStartPayload{UserNodeID: userNodeID, Slots: slots})

	eventCh := make(chan SSEEvent, 128)
	var wg sync.WaitGroup

	for _, target := range req.Targets {
		wg.Add(1)
		go func(t replayTarget) {
			defer wg.Done()
			completed := h.runSlot(
				r.Context(), streamCtx, project, &req, t, userNodeID,
				messages, byok, eventCh,
			)
			mu.Lock()
			if completed {
				outcome[t.SlotID] = "completed"
			} else {
				outcome[t.SlotID] = "failed"
			}
			mu.Unlock()
		}(target)
	}

	go func() {
		wg.Wait()
		close(eventCh)
	}()

	for evt := range eventCh {
		emitFrame(evt.Type, evt.Payload)
	}

	completedSlots := make([]string, 0, len(req.Targets))
	failedSlots := make([]string, 0, len(req.Targets))
	succeededModels := make(map[string]struct{})
	mu.Lock()
	for _, slot := range slots {
		if outcome[slot] == "completed" {
			completedSlots = append(completedSlots, slot)
		} else {
			failedSlots = append(failedSlots, slot)
		}
	}
	for _, t := range req.Targets {
		if outcome[t.SlotID] == "completed" {
			succeededModels[t.Provider+"/"+t.ModelName] = struct{}{}
		}
	}
	mu.Unlock()

	settleCredits()

	if verifier, ok := h.store.(projectVerifierStore); ok && len(succeededModels) >= 2 {
		verifyCtx, cancelVerify := context.WithTimeout(context.Background(), 5*time.Second)
		if err := verifier.MarkProjectVerified(verifyCtx, project.ID); err != nil {
			h.loggerOrDefault().Warn("replay_mark_verified_failed",
				"request_id", reqID,
				"project_id", project.ID,
			)
		}
		cancelVerify()
	}

	balanceAfter, balErr := h.store.GetUserCreditBalance(r.Context(), ownerID)
	if balErr != nil {
		balanceAfter = 0
	}

	emitFrame("all_done", allDonePayload{
		BalanceAfter:   balanceAfter,
		CompletedSlots: completedSlots,
		FailedSlots:    failedSlots,
	})
}

func (h *ReplayHandler) runSlot(
	parentCtx context.Context,
	streamCtx context.Context,
	project *repo.ProjectRecord,
	req *replayRequest,
	target replayTarget,
	userNodeID string,
	messages []llm.Message,
	byok map[string]byokCredential,
	eventCh chan<- SSEEvent,
) bool {
	log := h.loggerOrDefault()

	emit := func(evt SSEEvent) bool {
		select {
		case eventCh <- evt:
			return true
		case <-parentCtx.Done():
			return false
		case <-streamCtx.Done():
			return false
		}
	}

	fail := func(code string) bool {
		log.Warn("replay_slot_failed",
			"request_id", httpx.RequestIDFromContext(parentCtx),
			"slot_id", target.SlotID,
			"provider", target.Provider,
			"code", code,
		)
		emit(SSEEvent{Type: "run_error", Payload: runErrorPayload{
			SlotID:  target.SlotID,
			Code:    code,
			Message: replayErrorMessage(code),
		}})
		return false
	}

	var baseURL, apiKey string
	if target.Provider == llm.ProviderBYOK {
		cred, ok := byok[target.SlotID]
		if !ok || strings.TrimSpace(cred.BaseURL) == "" || strings.TrimSpace(cred.APIKey) == "" {
			return fail("BYOK_CONFIG_MISSING")
		}
		baseURL = cred.BaseURL
		apiKey = cred.APIKey
	} else {
		baseURL = llm.ResolveBaseURL(target.Provider)
		apiKey = llm.EnvAPIKey(target.Provider)
		if apiKey == "" {
			return fail("UPSTREAM_KEY_MISSING")
		}
	}

	slotCtx, cancelSlot := context.WithTimeout(streamCtx, replaySlotTimeout)
	defer cancelSlot()

	cb := llm.StreamCallbacks{
		OnReasoning: func(delta string) {
			if delta == "" {
				return
			}
			emit(SSEEvent{Type: "reasoning_delta", Payload: deltaPayload{SlotID: target.SlotID, Delta: delta}})
		},
		OnContent: func(delta string) {
			if delta == "" {
				return
			}
			emit(SSEEvent{Type: "content_delta", Payload: deltaPayload{SlotID: target.SlotID, Delta: delta}})
		},
	}

	result, err := h.client.StreamChat(slotCtx, baseURL, apiKey, target.ModelName, messages, cb)
	if err != nil {
		if parentCtx.Err() != nil {
			return false
		}
		code := llm.ErrorCode(err)
		if errors.Is(slotCtx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) {
			code = "UPSTREAM_TIMEOUT"
		}
		if code == "CONTEXT_CANCELED" {
			return false
		}
		return fail(code)
	}

	info := llm.Lookup(target.Provider, target.ModelName)
	estCostCNY := llm.CalcCostCNY(info, result.TokenIn, result.TokenOut)
	costCredits := 0
	if req.BillingMode == "credits" {
		costCredits = llm.CalcCostCredits(estCostCNY)
	}

	artifactID := ""
	if arts := artifact.ExtractFromContent(result.Content, project.Category); len(arts) > 0 {
		chosen := chooseReplayArtifact(arts)
		if aid, err := h.store.InsertArtifact(streamCtx, project.ID, chosen.ArtifactType, chosen.Title, chosen.SourceCode); err != nil {
			if parentCtx.Err() != nil {
				return false
			}
			log.Warn("replay_artifact_store_failed",
				"request_id", httpx.RequestIDFromContext(parentCtx),
				"slot_id", target.SlotID,
			)
		} else if aid != "" {
			artifactID = aid
			emit(SSEEvent{Type: "artifact_extracted", Payload: artifactExtractedPayload{
				SlotID:       target.SlotID,
				ArtifactID:   aid,
				ArtifactType: chosen.ArtifactType,
				SandboxURL:   h.replaySandboxURL(aid),
			}})
		}
	}

	assistantID, err := h.store.InsertAssistantReplayNode(streamCtx, repo.AssistantReplayNode{
		ProjectID:     project.ID,
		ParentNodeID:  userNodeID,
		BranchLabel:   req.BranchLabel,
		Content:       result.Content,
		Reasoning:     result.Reasoning,
		ModelProvider: target.Provider,
		ModelName:     target.ModelName,
		ModelFilingNo: info.FilingNo,
		TokenIn:       result.TokenIn,
		TokenOut:      result.TokenOut,
		CostCredits:   costCredits,
		EstCostCNY:    estCostCNY,
		TTFTMs:        result.TTFT.Milliseconds(),
		LatencyMs:     result.Latency.Milliseconds(),
		ArtifactID:    artifactID,
	})
	if err != nil {
		if parentCtx.Err() != nil {
			return false
		}
		return fail("STORAGE_ERROR")
	}

	emit(SSEEvent{Type: "run_metrics", Payload: runMetricsPayload{
		SlotID:          target.SlotID,
		AssistantNodeID: assistantID,
		TokenIn:         result.TokenIn,
		TokenOut:        result.TokenOut,
		TTFTMs:          result.TTFT.Milliseconds(),
		LatencyMs:       result.Latency.Milliseconds(),
		CostCredits:     costCredits,
		EstCostCNY:      estCostCNY,
		ModelFilingNo:   info.FilingNo,
	}})
	return true
}

func (h *ReplayHandler) replaySandboxURL(artifactID string) string {
	origin := strings.TrimRight(strings.TrimSpace(h.cfg.SandboxOrigin), "/")
	if origin == "" {
		origin = config.DefaultDevSandboxOrigin
	}
	base := origin + "/render/" + url.PathEscape(artifactID)
	token, exp := sandbox.SignArtifactToken(h.cfg.SandboxSecret, artifactID, sandboxTokenTTL)
	if token == "" {
		return base
	}
	return base + "?t=" + url.QueryEscape(token) + "&exp=" + strconv.FormatInt(exp, 10)
}

func chooseReplayArtifact(arts []ucas.Artifact) ucas.Artifact {
	for _, a := range arts {
		if a.ArtifactType == ucas.ArtifactHTML {
			return a
		}
	}
	return arts[0]
}

func writeSSEFrame(w io.Writer, event string, payload any) error {
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, data)
	return err
}

func normalizeReplayRequest(req *replayRequest) {
	req.ParentNodeID = strings.TrimSpace(req.ParentNodeID)
	req.UserPrompt = strings.TrimSpace(req.UserPrompt)
	req.BranchLabel = strings.TrimSpace(req.BranchLabel)
	if req.BranchLabel == "" {
		req.BranchLabel = "main"
	}
	if runes := []rune(req.BranchLabel); len(runes) > 64 {
		req.BranchLabel = string(runes[:64])
	}
	req.BillingMode = strings.ToLower(strings.TrimSpace(req.BillingMode))
	if req.BillingMode == "" {
		req.BillingMode = "credits"
	}
	for i := range req.Targets {
		req.Targets[i].SlotID = strings.TrimSpace(req.Targets[i].SlotID)
		req.Targets[i].Provider = strings.ToLower(strings.TrimSpace(req.Targets[i].Provider))
		req.Targets[i].ModelName = strings.TrimSpace(req.Targets[i].ModelName)
	}
}

func validateReplayRequest(req *replayRequest) string {
	if req.UserPrompt == "" {
		return "user_prompt is required"
	}
	if req.ParentNodeID != "" && !isUUID(req.ParentNodeID) {
		return "parent_node_id must be a valid UUID"
	}
	for _, id := range req.PrunedNodeIDs {
		if !isUUID(strings.TrimSpace(id)) {
			return "pruned_node_ids must contain valid UUIDs"
		}
	}
	if req.BillingMode != "credits" && req.BillingMode != "byok" {
		return "billing_mode must be credits or byok"
	}
	if len(req.Targets) < 1 || len(req.Targets) > replayMaxTargets {
		return "targets must contain between 1 and 3 models"
	}
	seen := make(map[string]struct{}, len(req.Targets))
	for _, t := range req.Targets {
		if t.SlotID == "" || len(t.SlotID) > 64 || !isSafeSlotID(t.SlotID) {
			return "invalid slot_id"
		}
		if _, dup := seen[t.SlotID]; dup {
			return "duplicate slot_id"
		}
		seen[t.SlotID] = struct{}{}
		if !llm.IsReplayProvider(t.Provider) {
			return "unsupported provider"
		}
		if t.ModelName == "" || len(t.ModelName) > 128 {
			return "invalid model_name"
		}
	}
	return ""
}

func isSafeSlotID(s string) bool {
	for _, c := range s {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '_' || c == '-' {
			continue
		}
		return false
	}
	return true
}

func parseBYOKConfig(rawHeader string) (map[string]byokCredential, error) {
	rawHeader = strings.TrimSpace(rawHeader)
	if rawHeader == "" {
		return map[string]byokCredential{}, nil
	}
	if len(rawHeader) > replayMaxBYOKHeaderSize {
		return nil, errors.New("byok config too large")
	}

	decoded, err := decodeBase64Flexible(rawHeader)
	if err != nil {
		return nil, errors.New("invalid base64")
	}

	var cfg map[string]byokCredential
	if err := json.Unmarshal(decoded, &cfg); err != nil {
		return nil, errors.New("invalid json")
	}
	if cfg == nil {
		cfg = map[string]byokCredential{}
	}
	return cfg, nil
}

func decodeBase64Flexible(s string) ([]byte, error) {
	encodings := []*base64.Encoding{
		base64.StdEncoding,
		base64.RawStdEncoding,
		base64.URLEncoding,
		base64.RawURLEncoding,
	}
	var lastErr error
	for _, enc := range encodings {
		b, err := enc.DecodeString(s)
		if err == nil {
			return b, nil
		}
		lastErr = err
	}
	return nil, lastErr
}

func replayErrorMessage(code string) string {
	switch code {
	case "UPSTREAM_AUTH":
		return "上游模型鉴权失败，请检查密钥配置"
	case "UPSTREAM_RATE_LIMIT":
		return "上游模型请求过于频繁，请稍后重试"
	case "UPSTREAM_TIMEOUT":
		return "上游模型响应超时(60s)，已自动退还预扣积分"
	case "UPSTREAM_ERROR":
		return "上游模型返回错误"
	case "UPSTREAM_STREAM":
		return "上游模型流式传输中断"
	case "UPSTREAM_UNREACHABLE":
		return "无法连接上游模型服务"
	case "INVALID_BASE_URL":
		return "无效的上游接口地址"
	case "BYOK_CONFIG_MISSING":
		return "缺少 BYOK 密钥配置"
	case "UPSTREAM_KEY_MISSING":
		return "平台未配置该模型的 API Key"
	case "STORAGE_ERROR":
		return "保存生成结果失败"
	default:
		return "上游模型调用失败"
	}
}
