package handler

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/billing"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/optimizer"
	"forkcraft/backend/internal/repo"
)

const (
	optimizeTestUserID    = "aaaaaaaa-1111-4111-8111-111111111111"
	optimizeTestProjectID = "bbbbbbbb-2222-4222-8222-222222222222"
	optimizeTestTargetID  = "cccccccc-3333-4333-8333-333333333333"
	optimizeTestNodeA     = "dddddddd-4444-4444-8444-444444444444"
	optimizeTestNodeB     = "eeeeeeee-5555-4555-8555-555555555555"
)

type savedEvalScore struct {
	ProjectID string
	NodeID    string
	Payload   []byte
}

type optimizeStubStore struct {
	mu         sync.Mutex
	project    *repo.ProjectRecord
	chain      []repo.ChainNode
	candidates map[string]repo.CandidateNode
	saved      []savedEvalScore
}

func newOptimizeStubStore() *optimizeStubStore {
	return &optimizeStubStore{
		project: &repo.ProjectRecord{
			ID:       optimizeTestProjectID,
			OwnerID:  optimizeTestUserID,
			Category: "html_app",
		},
		chain: []repo.ChainNode{
			{ID: optimizeTestTargetID, Role: "user", Content: "第一轮：请生成一个 HTML 太阳系页面"},
			{ID: "cccccccc-3333-4333-8333-333333333334", Role: "assistant", Content: "好的，以下是代码"},
			{ID: optimizeTestTargetID, Role: "user", Content: "最终版：加上移动端适配"},
		},
		candidates: map[string]repo.CandidateNode{
			optimizeTestNodeA: {
				ID:            optimizeTestNodeA,
				ParentID:      optimizeTestTargetID,
				ParentContent: "最终版：加上移动端适配",
				Role:          "assistant",
				Content:       "<!DOCTYPE html><html><body>model A</body></html>",
				ModelName:     "deepseek-ai/DeepSeek-V3",
				TokenIn:       100,
				TokenOut:      500,
				CostCredits:   3,
				EstCostCNY:    0.02,
			},
			optimizeTestNodeB: {
				ID:            optimizeTestNodeB,
				ParentID:      optimizeTestTargetID,
				ParentContent: "最终版：加上移动端适配",
				Role:          "assistant",
				Content:       "<!DOCTYPE html><html><body>model B</body></html>",
				ModelName:     "qwen-max",
				TokenIn:       120,
				TokenOut:      800,
				CostCredits:   9,
				EstCostCNY:    0.08,
			},
		},
	}
}

func (s *optimizeStubStore) GetProjectForOwner(_ context.Context, projectID, ownerID string) (*repo.ProjectRecord, error) {
	if s.project == nil || s.project.ID != projectID || s.project.OwnerID != ownerID {
		return nil, repo.ErrNotFound
	}
	return s.project, nil
}

func (s *optimizeStubStore) GetAncestorChain(_ context.Context, _, _ string, _ []string) ([]repo.ChainNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]repo.ChainNode(nil), s.chain...), nil
}

func (s *optimizeStubStore) LoadCandidateNodes(_ context.Context, projectID string, nodeIDs []string) ([]repo.CandidateNode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if projectID != s.project.ID {
		return nil, repo.ErrNotFound
	}
	out := make([]repo.CandidateNode, 0, len(nodeIDs))
	for _, id := range nodeIDs {
		if n, ok := s.candidates[id]; ok {
			out = append(out, n)
		}
	}
	return out, nil
}

func (s *optimizeStubStore) SaveEvalScores(_ context.Context, projectID, nodeID string, scoresJSON []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved = append(s.saved, savedEvalScore{
		ProjectID: projectID,
		NodeID:    nodeID,
		Payload:   append([]byte(nil), scoresJSON...),
	})
	return nil
}

func (s *optimizeStubStore) savedScores() []savedEvalScore {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]savedEvalScore(nil), s.saved...)
}

type mockOptimizerUpstream struct {
	server      *httptest.Server
	mu          sync.Mutex
	requests    int
	lastModel   string
	lastStream  bool
	lastFormat  string
	lastMessage string
}

func newMockOptimizerUpstream(t *testing.T, wantKey string, content string, status int, rawBody string) *mockOptimizerUpstream {
	t.Helper()
	m := &mockOptimizerUpstream{}
	m.server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("unexpected upstream path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+wantKey {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			// Echo the presented key to prove the handler never leaks raw upstream bodies.
			fmt.Fprintf(w, `{"error":{"message":"invalid api key %s"}}`, r.Header.Get("Authorization"))
			return
		}
		var body struct {
			Model          string `json:"model"`
			Stream         bool   `json:"stream"`
			ResponseFormat struct {
				Type string `json:"type"`
			} `json:"response_format"`
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode upstream request: %v", err)
		}
		m.mu.Lock()
		m.requests++
		m.lastModel = body.Model
		m.lastStream = body.Stream
		m.lastFormat = body.ResponseFormat.Type
		if len(body.Messages) > 0 {
			m.lastMessage = body.Messages[0].Content + "\n" + body.Messages[len(body.Messages)-1].Content
		}
		m.mu.Unlock()

		if status != http.StatusOK {
			w.WriteHeader(status)
			fmt.Fprint(w, rawBody)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": content}},
			},
			"usage": map[string]any{"prompt_tokens": 210, "completion_tokens": 95},
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Errorf("encode upstream response: %v", err)
		}
	}))
	t.Cleanup(m.server.Close)
	return m
}

func newOptimizeTestHandler(t *testing.T, store *optimizeStubStore, logBuf *bytes.Buffer) *OptimizeHandler {
	t.Helper()
	h := NewOptimizeHandlerWithStore(store, config.Config{AppEnv: config.EnvDevelopment})
	if logBuf != nil {
		h.logger = slog.New(slog.NewTextHandler(logBuf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	}
	return h
}

func encodeOptimizeBYOKHeader(t *testing.T, payload map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal byok header: %v", err)
	}
	return base64.StdEncoding.EncodeToString(raw)
}

func newOptimizeRequest(method, path, body string, byokHeader string) *http.Request {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	parts := strings.Split(strings.Trim(path, "/"), "/")
	// /api/v1/projects/{id}/optimize/...
	if len(parts) >= 4 {
		req.SetPathValue("id", parts[3])
	}
	req.Header.Set("Content-Type", "application/json")
	if byokHeader != "" {
		req.Header.Set("X-BYOK-Config", byokHeader)
	}
	ctx := auth.WithUserID(req.Context(), optimizeTestUserID)
	ctx = httpx.WithRequestID(ctx, "req_optimize_test")
	return req.WithContext(ctx)
}

func compressResultJSON() string {
	return `{
		"optimized_system_prompt": "你是精通单文件交互网页开发的工程师",
		"optimized_user_prompt": "请生成单文件 HTML 太阳系页面，支持移动端",
		"removed_noise_summary": ["剔除了第 2 轮报错排查废话"],
		"estimated_token_saving_pct": 68,
		"key_constraints_preserved": ["单文件自包含", "响应式适配"]
	}`
}

func TestOptimizeCompressCreditsMode(t *testing.T) {
	key := "sk-" + "optimize-credits-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, "```json\n"+compressResultJSON()+"\n```", http.StatusOK, "")
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	var logBuf bytes.Buffer
	h := newOptimizeTestHandler(t, store, &logBuf)

	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"credits"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, "")
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	var res optimizer.CompressResult
	if err := json.Unmarshal(env.Data, &res); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if res.OptimizedSystemPrompt == "" || res.OptimizedUserPrompt == "" {
		t.Errorf("empty prompts: %+v", res)
	}
	if res.EstimatedTokenSavingPct != 68 {
		t.Errorf("pct = %v, want 68", res.EstimatedTokenSavingPct)
	}
	if len(res.RemovedNoiseSummary) != 1 || len(res.KeyConstraintsPreserved) != 2 {
		t.Errorf("unexpected slices: %+v", res)
	}

	upstream.mu.Lock()
	reqCount := upstream.requests
	model := upstream.lastModel
	stream := upstream.lastStream
	format := upstream.lastFormat
	msg := upstream.lastMessage
	upstream.mu.Unlock()
	if reqCount != 1 {
		t.Errorf("upstream requests = %d, want 1", reqCount)
	}
	if model != "deepseek-ai/DeepSeek-V3" {
		t.Errorf("model = %q, want default credits model", model)
	}
	if stream {
		t.Errorf("stream = true, want non-streaming")
	}
	if format != "json_object" {
		t.Errorf("response_format.type = %q, want json_object", format)
	}
	if !strings.Contains(msg, "第一轮") || !strings.Contains(msg, "最终版") {
		t.Errorf("upstream prompt missing history: %q", msg)
	}
	safeLogs := logBuf.String()
	for _, forbidden := range []string{key, "第一轮", "最终版"} {
		if strings.Contains(safeLogs, forbidden) {
			t.Errorf("log leaked sensitive content %q: %s", forbidden, safeLogs)
		}
	}
}

func TestOptimizeCompressBYOKFencedJSONAndSecretRedaction(t *testing.T) {
	key := "sk-" + "optimize-byok-" + "fedcba9876543210"
	upstream := newMockOptimizerUpstream(t, key,
		"分析完成：\n```json\n"+compressResultJSON()+"\n```\n以上。", http.StatusOK, "")

	store := newOptimizeStubStore()
	var logBuf bytes.Buffer
	h := newOptimizeTestHandler(t, store, &logBuf)

	byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
		"optimizer": map[string]string{
			"base_url": upstream.server.URL + "/v1",
			"api_key":  key,
		},
	})
	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"byok","model_name":"claude-sonnet-4"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, byokHeader)
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	var res optimizer.CompressResult
	if err := json.Unmarshal(env.Data, &res); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if res.OptimizedUserPrompt == "" {
		t.Errorf("empty optimized_user_prompt")
	}
	if strings.Contains(rec.Body.String(), key) || strings.Contains(logBuf.String(), key) {
		t.Errorf("response or log leaked BYOK key")
	}
	if strings.Contains(rec.Body.String(), byokHeader) || strings.Contains(logBuf.String(), byokHeader) {
		t.Errorf("response or log leaked X-BYOK-Config header")
	}

	upstream.mu.Lock()
	model := upstream.lastModel
	upstream.mu.Unlock()
	if model != "claude-sonnet-4" {
		t.Errorf("model = %q, want claude-sonnet-4", model)
	}
}

func TestOptimizeCompressAcceptsRawSingleCredentialByok(t *testing.T) {
	key := "sk-" + "optimize-rawbyok-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, compressResultJSON(), http.StatusOK, "")

	store := newOptimizeStubStore()
	h := newOptimizeTestHandler(t, store, nil)

	byokHeader := fmt.Sprintf(`{"base_url":%q,"api_key":%q}`, upstream.server.URL+"/v1", key)
	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"byok","model_name":"my-model"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, byokHeader)
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), key) {
		t.Errorf("response leaked BYOK key")
	}
}

func TestOptimizeCompressUpstreamErrorsDoNotLeakKey(t *testing.T) {
	cases := []struct {
		name       string
		status     int
		content    string
		rawBody    string
		wantStatus int
		wantMsg    string
	}{
		{
			name:       "malformed json content",
			status:     http.StatusOK,
			content:    "sorry, cannot output json",
			wantStatus: http.StatusBadGateway,
			wantMsg:    "上游模型返回格式异常",
		},
		{
			name:       "upstream unauthorized echoing key",
			status:     http.StatusUnauthorized,
			rawBody:    `{"error":{"message":"bad key"}}`,
			wantStatus: http.StatusBadGateway,
			wantMsg:    "上游模型鉴权失败，请检查密钥配置",
		},
		{
			name:       "upstream 500",
			status:     http.StatusInternalServerError,
			rawBody:    `{"error":"boom"}`,
			wantStatus: http.StatusBadGateway,
			wantMsg:    "上游模型调用失败",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			key := "sk-" + "optimize-errcase-" + "0123456789abcdef"
			upstream := newMockOptimizerUpstream(t, key, tc.content, tc.status, tc.rawBody)
			store := newOptimizeStubStore()
			var logBuf bytes.Buffer
			h := newOptimizeTestHandler(t, store, &logBuf)

			byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
				"base_url": upstream.server.URL + "/v1",
				"api_key":  key,
			})
			body := fmt.Sprintf(`{"target_node_id":%q,"mode":"byok","model_name":"m"}`, optimizeTestTargetID)
			req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, byokHeader)
			rec := httptest.NewRecorder()
			h.Compress(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d, body=%s", rec.Code, tc.wantStatus, rec.Body.String())
			}
			env := decodeEnvelope(t, rec)
			if env.Message != tc.wantMsg {
				t.Errorf("message = %q, want %q", env.Message, tc.wantMsg)
			}
			if strings.Contains(rec.Body.String(), key) || strings.Contains(logBuf.String(), key) {
				t.Errorf("response or log leaked BYOK key")
			}
		})
	}
}

func TestOptimizeCompressValidation(t *testing.T) {
	store := newOptimizeStubStore()
	h := newOptimizeTestHandler(t, store, nil)

	validBody := fmt.Sprintf(`{"target_node_id":%q,"mode":"byok","model_name":"m"}`, optimizeTestTargetID)

	t.Run("unauthorized", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress",
			strings.NewReader(validBody))
		req.SetPathValue("id", optimizeTestProjectID)
		rec := httptest.NewRecorder()
		h.Compress(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})

	cases := []struct {
		name      string
		projectID string
		body      string
		wantCode  int
	}{
		{name: "invalid project id", projectID: "not-a-uuid", body: validBody, wantCode: http.StatusBadRequest},
		{name: "invalid json", projectID: optimizeTestProjectID, body: "{oops", wantCode: http.StatusBadRequest},
		{name: "missing target node", projectID: optimizeTestProjectID, body: `{"mode":"credits"}`, wantCode: http.StatusBadRequest},
		{name: "invalid target node uuid", projectID: optimizeTestProjectID, body: `{"target_node_id":"bad","mode":"credits"}`, wantCode: http.StatusBadRequest},
		{name: "invalid mode", projectID: optimizeTestProjectID, body: fmt.Sprintf(`{"target_node_id":%q,"mode":"free"}`, optimizeTestTargetID), wantCode: http.StatusBadRequest},
		{name: "byok missing header", projectID: optimizeTestProjectID, body: validBody, wantCode: http.StatusBadRequest},
		{name: "byok missing model", projectID: optimizeTestProjectID, body: fmt.Sprintf(`{"target_node_id":%q,"mode":"byok"}`, optimizeTestTargetID), wantCode: http.StatusBadRequest},
		{name: "project not owned", projectID: "99999999-9999-4999-8999-999999999999", body: validBody, wantCode: http.StatusNotFound},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+tc.projectID+"/optimize/compress", tc.body, "")
			rec := httptest.NewRecorder()
			h.Compress(rec, req)
			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d, body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
			if env := decodeEnvelope(t, rec); env.Code != httpx.CodeBadRequest && tc.wantCode == http.StatusBadRequest {
				t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
			}
		})
	}
}

func judgeResultJSON() string {
	return fmt.Sprintf(`{
		"prompt_diagnosis": {
			"weaknesses": ["未指定移动端视口适配规则"],
			"suggested_prompt_diff": "建议追加：请确保在 375px 窄屏下无横向滚动条"
		},
		"model_rankings": [
			{
				"node_id": %q,
				"model_name": "deepseek-ai/DeepSeek-V3",
				"overall_score": 12,
				"dimensions": {
					"instruction_following": 9,
					"visual_or_structure_quality": 8,
					"completeness_and_edge_cases": 8,
					"conciseness": 15,
					"cost_efficiency": 0
				},
				"verdict": "单文件可运行且成本低"
			},
			{
				"node_id": %q,
				"model_name": "qwen-max",
				"overall_score": 6,
				"dimensions": {
					"instruction_following": 6,
					"visual_or_structure_quality": 6,
					"completeness_and_edge_cases": 5,
					"conciseness": 7,
					"cost_efficiency": 5
				},
				"verdict": "基本可用但成本偏高"
			}
		],
		"winner_node_id": %q,
		"battle_card_headline": "12轮对话压缩成1轮，DeepSeek-V3 成本直降 92%%"
	}`, optimizeTestNodeA, optimizeTestNodeB, optimizeTestNodeA)
}

func TestOptimizeJudgePersistsClampedScores(t *testing.T) {
	key := "sk-" + "optimize-judge-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, "```json\n"+judgeResultJSON()+"\n```", http.StatusOK, "")

	store := newOptimizeStubStore()
	var logBuf bytes.Buffer
	h := newOptimizeTestHandler(t, store, &logBuf)

	byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
		"base_url": upstream.server.URL + "/v1",
		"api_key":  key,
	})
	body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"byok","model_name":"judge-model"}`,
		optimizeTestNodeA, optimizeTestNodeB)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, byokHeader)
	rec := httptest.NewRecorder()
	h.Judge(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	var res optimizer.JudgeResult
	if err := json.Unmarshal(env.Data, &res); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if res.WinnerNodeID != optimizeTestNodeA {
		t.Errorf("winner = %q, want %q", res.WinnerNodeID, optimizeTestNodeA)
	}
	if res.BattleCardHeadline == "" {
		t.Errorf("empty battle_card_headline")
	}
	if len(res.ModelRankings) != 2 {
		t.Fatalf("rankings = %d, want 2", len(res.ModelRankings))
	}
	if res.ModelRankings[0].OverallScore != 10 {
		t.Errorf("overall_score = %v, want clamped 10", res.ModelRankings[0].OverallScore)
	}
	if res.ModelRankings[0].Dimensions.Conciseness != 10 {
		t.Errorf("conciseness = %v, want clamped 10", res.ModelRankings[0].Dimensions.Conciseness)
	}
	if res.ModelRankings[0].Dimensions.CostEfficiency != 1 {
		t.Errorf("cost_efficiency = %v, want clamped 1", res.ModelRankings[0].Dimensions.CostEfficiency)
	}

	saved := store.savedScores()
	if len(saved) != 2 {
		t.Fatalf("saved eval scores = %d, want 2", len(saved))
	}
	byNode := make(map[string]optimizer.ModelRanking, len(saved))
	for _, s := range saved {
		if s.ProjectID != optimizeTestProjectID {
			t.Errorf("saved project id = %q", s.ProjectID)
		}
		var ranking optimizer.ModelRanking
		if err := json.Unmarshal(s.Payload, &ranking); err != nil {
			t.Fatalf("saved eval_scores is not valid ranking JSON: %v", err)
		}
		if ranking.NodeID != s.NodeID {
			t.Errorf("ranking node id = %q, stored for %q", ranking.NodeID, s.NodeID)
		}
		if ranking.Dimensions.InstructionFollowing == 0 ||
			ranking.Dimensions.VisualOrStructureQuality == 0 ||
			ranking.Dimensions.CompletenessAndEdgeCases == 0 ||
			ranking.Dimensions.Conciseness == 0 ||
			ranking.Dimensions.CostEfficiency == 0 {
			t.Errorf("saved ranking missing dimensions: %+v", ranking)
		}
		byNode[s.NodeID] = ranking
	}
	if _, ok := byNode[optimizeTestNodeA]; !ok {
		t.Errorf("missing saved score for node A")
	}
	if _, ok := byNode[optimizeTestNodeB]; !ok {
		t.Errorf("missing saved score for node B")
	}

	upstream.mu.Lock()
	msg := upstream.lastMessage
	format := upstream.lastFormat
	stream := upstream.lastStream
	upstream.mu.Unlock()
	if format != "json_object" || stream {
		t.Errorf("upstream request format=%q stream=%v, want json_object non-stream", format, stream)
	}
	if !strings.Contains(msg, optimizeTestNodeA) || !strings.Contains(msg, optimizeTestNodeB) {
		t.Errorf("judge prompt missing candidate node ids")
	}
	if !strings.Contains(msg, "5 分为及格可用") {
		t.Errorf("judge system prompt missing anti-inflation instruction")
	}
	if strings.Contains(rec.Body.String(), key) || strings.Contains(logBuf.String(), key) {
		t.Errorf("response or log leaked BYOK key")
	}
}

func TestOptimizeJudgeValidationAndUpstreamFailure(t *testing.T) {
	store := newOptimizeStubStore()
	var logBuf bytes.Buffer
	h := newOptimizeTestHandler(t, store, &logBuf)

	cases := []struct {
		name     string
		body     string
		wantCode int
	}{
		{name: "missing candidates", body: `{"mode":"credits"}`, wantCode: http.StatusBadRequest},
		{name: "invalid uuid", body: `{"candidate_node_ids":["bad"],"mode":"credits"}`, wantCode: http.StatusBadRequest},
		{name: "duplicate ids", body: fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"credits"}`, optimizeTestNodeA, optimizeTestNodeA), wantCode: http.StatusBadRequest},
		{name: "too many ids", body: `{"candidate_node_ids":["11111111-1111-4111-8111-111111111111","22222222-2222-4222-8222-222222222222","33333333-3333-4333-8333-333333333333","44444444-4444-4444-8444-444444444444","55555555-5555-4555-8555-555555555555","66666666-6666-4666-8666-666666666666","77777777-7777-4777-8777-777777777777"],"mode":"credits"}`, wantCode: http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", tc.body, "")
			rec := httptest.NewRecorder()
			h.Judge(rec, req)
			if rec.Code != tc.wantCode {
				t.Errorf("status = %d, want %d, body=%s", rec.Code, tc.wantCode, rec.Body.String())
			}
		})
	}

	t.Run("missing candidate node returns 404", func(t *testing.T) {
		body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"byok","model_name":"m"}`,
			optimizeTestNodeA, "ffffffff-ffff-4fff-8fff-ffffffffffff")
		byokHeader := fmt.Sprintf(`{"base_url":"http://127.0.0.1:1/v1","api_key":%q}`, "sk-"+"dummy-unused-"+"0123456789abcdef")
		req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, byokHeader)
		rec := httptest.NewRecorder()
		h.Judge(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("status = %d, want 404, body=%s", rec.Code, rec.Body.String())
		}
	})

	t.Run("malformed upstream judge output returns 502 without leaking key", func(t *testing.T) {
		key := "sk-" + "optimize-judge-bad-" + "0123456789abcdef"
		upstream := newMockOptimizerUpstream(t, key, `{"model_rankings":[]}`, http.StatusOK, "")
		byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
			"base_url": upstream.server.URL + "/v1",
			"api_key":  key,
		})
		body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"byok","model_name":"judge-model"}`,
			optimizeTestNodeA, optimizeTestNodeB)
		req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, byokHeader)
		rec := httptest.NewRecorder()
		h.Judge(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502, body=%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), key) || strings.Contains(logBuf.String(), key) {
			t.Errorf("response or log leaked BYOK key")
		}
		if len(store.savedScores()) != 0 {
			t.Errorf("malformed judge output must not persist eval_scores")
		}
	})

	t.Run("upstream unauthorized not leaking key", func(t *testing.T) {
		key := "sk-" + "optimize-judge-401-" + "0123456789abcdef"
		upstream := newMockOptimizerUpstream(t, "unexpected-"+key, "", http.StatusOK, "")
		byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
			"base_url": upstream.server.URL + "/v1",
			"api_key":  key,
		})
		body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"byok","model_name":"judge-model"}`,
			optimizeTestNodeA, optimizeTestNodeB)
		req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, byokHeader)
		rec := httptest.NewRecorder()
		h.Judge(rec, req)
		if rec.Code != http.StatusBadGateway {
			t.Errorf("status = %d, want 502, body=%s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), key) || strings.Contains(logBuf.String(), key) {
			t.Errorf("response or log leaked BYOK key")
		}
	})
}

func TestOptimizeCompressCreditsHoldsAndSettles(t *testing.T) {
	key := "sk-" + "optimize-bill-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, "```json\n"+compressResultJSON()+"\n```", http.StatusOK, "")
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 100)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"credits"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, "")
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(optimizeTestUserID); bal != 99 {
		t.Errorf("balance = %d, want 99 (hold 2, actual 1)", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2: %+v", len(entries), entries)
	}
	if entries[0].Reason != billing.ReasonOptimizeHold || entries[0].Delta != -2 {
		t.Errorf("hold entry = %+v, want optimize_hold -2", entries[0])
	}
	if entries[1].Reason != billing.ReasonOptimizeSettle || entries[1].Delta != 1 {
		t.Errorf("settle entry = %+v, want optimize_settle +1", entries[1])
	}
}

func TestOptimizeCompressCreditsRefundsOnUpstreamFailure(t *testing.T) {
	key := "sk-" + "optimize-billfail-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, "", http.StatusInternalServerError, `{"error":"boom"}`)
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 100)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"credits"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, "")
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(optimizeTestUserID); bal != 100 {
		t.Errorf("balance = %d, want full refund to 100", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 || entries[0].Delta != -2 || entries[1].Delta != 2 {
		t.Fatalf("entries = %+v, want hold -2 then refund +2", entries)
	}
}

func TestOptimizeCompressCreditsInsufficientBalance402(t *testing.T) {
	key := "sk-" + "optimize-poor-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, compressResultJSON(), http.StatusOK, "")
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 1)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"credits"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, "")
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	assertInsufficientCreditsEnvelope(t, rec)
	upstream.mu.Lock()
	reqCount := upstream.requests
	upstream.mu.Unlock()
	if reqCount != 0 {
		t.Errorf("upstream requests = %d, want 0 on insufficient balance", reqCount)
	}
	if entries := fb.ledgerEntries(); len(entries) != 0 {
		t.Errorf("insufficient hold must not append entries: %+v", entries)
	}
	if bal := fb.balance(optimizeTestUserID); bal != 1 {
		t.Errorf("balance = %d, want untouched 1", bal)
	}
}

func TestOptimizeCompressBYOKNeverDeductsCredits(t *testing.T) {
	key := "sk-" + "optimize-byoknobill-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, compressResultJSON(), http.StatusOK, "")

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 0)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
		"base_url": upstream.server.URL + "/v1",
		"api_key":  key,
	})
	body := fmt.Sprintf(`{"target_node_id":%q,"mode":"byok","model_name":"m"}`, optimizeTestTargetID)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", body, byokHeader)
	rec := httptest.NewRecorder()
	h.Compress(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if calls := fb.txCallCount(); calls != 0 {
		t.Errorf("billing transactions = %d, want 0 for byok", calls)
	}
	if bal := fb.balance(optimizeTestUserID); bal != 0 {
		t.Errorf("balance = %d, want untouched 0", bal)
	}
}

func TestOptimizeJudgeCreditsHoldsAndSettles(t *testing.T) {
	key := "sk-" + "optimize-judgebill-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, "```json\n"+judgeResultJSON()+"\n```", http.StatusOK, "")
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 100)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"credits"}`, optimizeTestNodeA, optimizeTestNodeB)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, "")
	rec := httptest.NewRecorder()
	h.Judge(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(optimizeTestUserID); bal != 99 {
		t.Errorf("balance = %d, want 99 (hold 2, actual 1)", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 ||
		entries[0].Reason != billing.ReasonOptimizeHold || entries[0].Delta != -2 ||
		entries[1].Reason != billing.ReasonOptimizeSettle || entries[1].Delta != 1 {
		t.Fatalf("entries = %+v, want optimize_hold -2 then optimize_settle +1", entries)
	}
	if len(store.savedScores()) != 2 {
		t.Errorf("saved scores = %d, want 2", len(store.savedScores()))
	}
}

func TestOptimizeJudgeCreditsRefundsOnUpstreamFailure(t *testing.T) {
	key := "sk-" + "optimize-judgebillfail-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, `{"model_rankings":[]}`, http.StatusOK, "")
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 100)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"credits"}`, optimizeTestNodeA, optimizeTestNodeB)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, "")
	rec := httptest.NewRecorder()
	h.Judge(rec, req)

	if rec.Code != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502, body=%s", rec.Code, rec.Body.String())
	}
	if bal := fb.balance(optimizeTestUserID); bal != 100 {
		t.Errorf("balance = %d, want full refund to 100", bal)
	}
	entries := fb.ledgerEntries()
	if len(entries) != 2 || entries[0].Delta != -2 || entries[1].Delta != 2 {
		t.Fatalf("entries = %+v, want hold -2 then refund +2", entries)
	}
}

func TestOptimizeJudgeCreditsInsufficientBalance402(t *testing.T) {
	key := "sk-" + "optimize-judgepoor-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, judgeResultJSON(), http.StatusOK, "")
	t.Setenv("SILICONFLOW_BASE_URL", upstream.server.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 1)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"credits"}`, optimizeTestNodeA, optimizeTestNodeB)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, "")
	rec := httptest.NewRecorder()
	h.Judge(rec, req)

	assertInsufficientCreditsEnvelope(t, rec)
	upstream.mu.Lock()
	reqCount := upstream.requests
	upstream.mu.Unlock()
	if reqCount != 0 {
		t.Errorf("upstream requests = %d, want 0 on insufficient balance", reqCount)
	}
	if bal := fb.balance(optimizeTestUserID); bal != 1 {
		t.Errorf("balance = %d, want untouched 1", bal)
	}
}

func TestOptimizeJudgeBYOKNeverDeductsCredits(t *testing.T) {
	key := "sk-" + "optimize-judgebyoknobill-" + "0123456789abcdef"
	upstream := newMockOptimizerUpstream(t, key, "```json\n"+judgeResultJSON()+"\n```", http.StatusOK, "")

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 0)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	byokHeader := encodeOptimizeBYOKHeader(t, map[string]any{
		"base_url": upstream.server.URL + "/v1",
		"api_key":  key,
	})
	body := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"byok","model_name":"judge-model"}`,
		optimizeTestNodeA, optimizeTestNodeB)
	req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", body, byokHeader)
	rec := httptest.NewRecorder()
	h.Judge(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if calls := fb.txCallCount(); calls != 0 {
		t.Errorf("billing transactions = %d, want 0 for byok", calls)
	}
	if bal := fb.balance(optimizeTestUserID); bal != 0 {
		t.Errorf("balance = %d, want untouched 0", bal)
	}
}

func TestOptimizeConcurrentSecondRequest429AndCleanRelease(t *testing.T) {
	key := "sk-" + "optimize-lock-" + "0123456789abcdef"
	started := make(chan struct{})
	finish := make(chan struct{})
	var reqCount atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if reqCount.Add(1) == 1 {
			close(started)
			<-finish
		}
		w.Header().Set("Content-Type", "application/json")
		resp := map[string]any{
			"choices": []map[string]any{
				{"message": map[string]any{"role": "assistant", "content": compressResultJSON()}},
			},
			"usage": map[string]any{"prompt_tokens": 10, "completion_tokens": 5},
		}
		if err := json.NewEncoder(w).Encode(resp); err != nil {
			t.Errorf("encode upstream response: %v", err)
		}
	}))
	defer upstream.Close()
	t.Setenv("SILICONFLOW_BASE_URL", upstream.URL+"/v1")
	t.Setenv("SILICONFLOW_API_KEY", key)

	store := newOptimizeStubStore()
	fb := newFakeBillingStore()
	fb.seed(optimizeTestUserID, 100)
	h := newOptimizeTestHandler(t, store, nil).
		WithBilling(billing.NewLedgerWithStore(fb), billing.NewRunLocker(""))

	compressBody := fmt.Sprintf(`{"target_node_id":%q,"mode":"credits"}`, optimizeTestTargetID)
	firstDone := make(chan struct{})
	rec1 := httptest.NewRecorder()
	go func() {
		defer close(firstDone)
		req := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", compressBody, "")
		h.Compress(rec1, req)
	}()

	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("first compress did not reach upstream")
	}

	rec2 := httptest.NewRecorder()
	req2 := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", compressBody, "")
	h.Compress(rec2, req2)
	assertRateLimitedEnvelope(t, rec2)

	judgeBody := fmt.Sprintf(`{"candidate_node_ids":[%q,%q],"mode":"credits"}`, optimizeTestNodeA, optimizeTestNodeB)
	recJudge := httptest.NewRecorder()
	reqJudge := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/judge", judgeBody, "")
	h.Judge(recJudge, reqJudge)
	assertRateLimitedEnvelope(t, recJudge)

	if bal := fb.balance(optimizeTestUserID); bal != 98 {
		t.Errorf("balance = %d, want 98 (only first run's hold of 2)", bal)
	}

	close(finish)
	select {
	case <-firstDone:
	case <-time.After(3 * time.Second):
		t.Fatal("first compress did not finish")
	}
	if rec1.Code != http.StatusOK {
		t.Fatalf("first compress status = %d, want 200, body=%s", rec1.Code, rec1.Body.String())
	}
	if bal := fb.balance(optimizeTestUserID); bal != 99 {
		t.Errorf("balance = %d, want 99 after first run settles", bal)
	}

	rec3 := httptest.NewRecorder()
	req3 := newOptimizeRequest(http.MethodPost, "/api/v1/projects/"+optimizeTestProjectID+"/optimize/compress", compressBody, "")
	h.Compress(rec3, req3)
	if rec3.Code != http.StatusOK {
		t.Fatalf("post-release status = %d, want 200 (lock must be released), body=%s", rec3.Code, rec3.Body.String())
	}
}
