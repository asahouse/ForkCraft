package optimizer

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forkcraft/backend/internal/llm"
)

func testTarget(serverURL, key string) Target {
	return Target{
		BaseURL:  serverURL + "/v1",
		APIKey:   key,
		Model:    "mock-judge-model",
		Provider: "byok",
	}
}

func newMockUpstream(t *testing.T, wantKey string, handler func(w http.ResponseWriter, r *http.Request)) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
			t.Errorf("unexpected path %q", r.URL.Path)
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+wantKey {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"error":{"message":"bad key"}}`)
			return
		}
		handler(w, r)
	}))
}

func decodeChatRequest(t *testing.T, r *http.Request) jsonChatRequest {
	t.Helper()
	var req jsonChatRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		t.Errorf("decode chat request: %v", err)
	}
	if req.Stream {
		t.Errorf("optimizer request must be non-streaming")
	}
	if req.ResponseFormat.Type != "json_object" {
		t.Errorf("response_format.type = %q, want json_object", req.ResponseFormat.Type)
	}
	if len(req.Messages) < 2 {
		t.Errorf("messages length = %d, want >= 2", len(req.Messages))
	}
	return req
}

func writeChatCompletion(t *testing.T, w http.ResponseWriter, content string) {
	t.Helper()
	resp := map[string]any{
		"choices": []map[string]any{
			{"message": map[string]any{"role": "assistant", "content": content}},
		},
		"usage": map[string]any{"prompt_tokens": 123, "completion_tokens": 45},
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(resp); err != nil {
		t.Errorf("encode chat response: %v", err)
	}
}

func validCompressJSON() string {
	return `{
		"optimized_system_prompt": "你是精通单文件网页的工程师",
		"optimized_user_prompt": "请生成单文件 HTML 太阳系",
		"removed_noise_summary": ["剔除第 3-5 轮 CDN 排查废话"],
		"estimated_token_saving_pct": 68,
		"key_constraints_preserved": ["单文件自包含", "响应式适配"]
	}`
}

func TestCompressFencedJSONParsed(t *testing.T) {
	key := "sk-" + "optimizer-test-" + "0123456789abcdef"
	upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
		decodeChatRequest(t, r)
		fenced := "好的，以下是压缩结果：\n```json\n" + validCompressJSON() + "\n```\n希望有帮助。"
		writeChatCompletion(t, w, fenced)
	})
	defer upstream.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	turns := []DialogueTurn{
		{NodeID: "n1", Role: "user", Content: "做个太阳系网页"},
		{NodeID: "n2", Role: "assistant", Content: "好的"},
	}
	res, chat, err := Compress(ctx, nil, testTarget(upstream.URL, key), turns)
	if err != nil {
		t.Fatalf("Compress() error = %v", err)
	}
	if chat == nil || chat.TokenIn != 123 || chat.TokenOut != 45 {
		t.Errorf("chat usage = %+v", chat)
	}
	if res.OptimizedSystemPrompt == "" || res.OptimizedUserPrompt == "" {
		t.Errorf("compressed prompts are empty: %+v", res)
	}
	if res.EstimatedTokenSavingPct != 68 {
		t.Errorf("pct = %v, want 68", res.EstimatedTokenSavingPct)
	}
	if len(res.RemovedNoiseSummary) != 1 || len(res.KeyConstraintsPreserved) != 2 {
		t.Errorf("unexpected slices: %+v", res)
	}
}

func TestCompressClampsOutOfRangeSavingPct(t *testing.T) {
	key := "sk-" + "optimizer-clamp-" + "0123456789abcdef"
	cases := []struct {
		name string
		raw  string
		want float64
	}{
		{
			name: "above 100",
			raw:  strings.Replace(validCompressJSON(), `"estimated_token_saving_pct": 68`, `"estimated_token_saving_pct": 250`, 1),
			want: 100,
		},
		{
			name: "below 0",
			raw:  strings.Replace(validCompressJSON(), `"estimated_token_saving_pct": 68`, `"estimated_token_saving_pct": -30`, 1),
			want: 0,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
				decodeChatRequest(t, r)
				writeChatCompletion(t, w, "```json\n"+tc.raw+"\n```")
			})
			defer upstream.Close()

			res, _, err := Compress(context.Background(), nil, testTarget(upstream.URL, key), []DialogueTurn{
				{NodeID: "n1", Role: "user", Content: "历史内容"},
			})
			if err != nil {
				t.Fatalf("Compress() error = %v", err)
			}
			if res.EstimatedTokenSavingPct != tc.want {
				t.Errorf("pct = %v, want %v", res.EstimatedTokenSavingPct, tc.want)
			}
		})
	}
}

func TestCompressRejectsMalformedJSON(t *testing.T) {
	key := "sk-" + "optimizer-malformed-" + "0123456789abcdef"
	bodies := map[string]string{
		"not json":           "抱歉，我无法输出 JSON",
		"truncated object":   `{"optimized_system_prompt": "x"`,
		"empty required":     `{"optimized_system_prompt":"","optimized_user_prompt":"u","removed_noise_summary":["a"],"estimated_token_saving_pct":10,"key_constraints_preserved":["c"]}`,
		"missing pct":        `{"optimized_system_prompt":"s","optimized_user_prompt":"u","removed_noise_summary":["a"],"key_constraints_preserved":["c"]}`,
		"missing noise":      `{"optimized_system_prompt":"s","optimized_user_prompt":"u","removed_noise_summary":[],"estimated_token_saving_pct":10,"key_constraints_preserved":["c"]}`,
		"missing constraint": `{"optimized_system_prompt":"s","optimized_user_prompt":"u","removed_noise_summary":["a"],"estimated_token_saving_pct":10,"key_constraints_preserved":[]}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
				decodeChatRequest(t, r)
				writeChatCompletion(t, w, body)
			})
			defer upstream.Close()

			_, _, err := Compress(context.Background(), nil, testTarget(upstream.URL, key), []DialogueTurn{
				{NodeID: "n1", Role: "user", Content: "历史内容"},
			})
			if err == nil {
				t.Fatal("Compress() error = nil, want error")
			}
			if strings.Contains(err.Error(), key) {
				t.Errorf("error leaked api key: %v", err)
			}
		})
	}
}

func TestUpstreamNon200DoesNotLeakKey(t *testing.T) {
	key := "sk-" + "optimizer-secret-" + "abcdef0123456789"
	upstream := newMockUpstream(t, "some-other-key-"+key, func(w http.ResponseWriter, r *http.Request) {
		// Upstream echoes the rejected key in its error body; we must never surface it.
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `{"error":{"message":"invalid key %s"}}`, key)
	})
	defer upstream.Close()

	_, _, err := Compress(context.Background(), nil, testTarget(upstream.URL, key), []DialogueTurn{
		{NodeID: "n1", Role: "user", Content: "历史内容"},
	})
	if err == nil {
		t.Fatal("Compress() error = nil, want upstream auth error")
	}
	if ErrorCode(err) != "UPSTREAM_AUTH" {
		t.Errorf("ErrorCode(err) = %q, want UPSTREAM_AUTH", ErrorCode(err))
	}
	if strings.Contains(err.Error(), key) {
		t.Errorf("error leaked api key: %v", err)
	}
	if strings.Contains(err.Error(), "invalid key") {
		t.Errorf("error leaked upstream body: %v", err)
	}

	// Also check judge path on non-200 upstream.
	_, _, jerr := Judge(context.Background(), nil, testTarget(upstream.URL, key), JudgeInput{
		Candidates: []JudgeCandidate{{NodeID: "n1", ModelName: "m", Content: "x"}},
	})
	if jerr == nil {
		t.Fatal("Judge() error = nil, want upstream auth error")
	}
	if strings.Contains(jerr.Error(), key) {
		t.Errorf("judge error leaked api key: %v", jerr)
	}
}

func validJudgeJSON() string {
	return `{
		"prompt_diagnosis": {
			"weaknesses": ["未指定移动端视口适配规则"],
			"suggested_prompt_diff": "建议追加：请确保 375px 窄屏无横向滚动条"
		},
		"model_rankings": [
			{
				"node_id": "node-a",
				"model_name": "model-a",
				"overall_score": 12.5,
				"dimensions": {
					"instruction_following": 15,
					"visual_or_structure_quality": 0,
					"completeness_and_edge_cases": 8,
					"conciseness": 8,
					"cost_efficiency": -5
				},
				"verdict": "效果不错"
			},
			{
				"node_id": "node-b",
				"model_name": "model-b",
				"overall_score": 0,
				"dimensions": {
					"instruction_following": 5,
					"visual_or_structure_quality": 5,
					"completeness_and_edge_cases": 5,
					"conciseness": 5,
					"cost_efficiency": 5
				},
				"verdict": "及格"
			}
		],
		"winner_node_id": "node-a",
		"battle_card_headline": "12轮压缩成1轮，成本直降 92%"
	}`
}

func TestJudgeFencedJSONAndClampsScores(t *testing.T) {
	key := "sk-" + "judge-test-" + "0123456789abcdef"
	upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
		req := decodeChatRequest(t, r)
		joined := req.Messages[0].Content + req.Messages[1].Content
		if !strings.Contains(req.Messages[0].Content, "5 分为及格可用") {
			t.Errorf("judge system prompt missing anti-inflation rule")
		}
		if !strings.Contains(joined, "node-a") || !strings.Contains(joined, "node-b") {
			t.Errorf("judge user prompt missing candidates")
		}
		writeChatCompletion(t, w, "```json\n"+validJudgeJSON()+"\n```")
	})
	defer upstream.Close()

	candidates := []JudgeCandidate{
		{NodeID: "node-a", ModelName: "model-a", Content: "<html>a</html>", TokenIn: 100, TokenOut: 200, CostCredits: 3},
		{NodeID: "node-b", ModelName: "model-b", Content: "<html>b</html>", TokenIn: 100, TokenOut: 300, CostCredits: 9},
	}
	res, _, err := Judge(context.Background(), nil, testTarget(upstream.URL, key), JudgeInput{
		Prompt:     "请生成页面",
		Candidates: candidates,
	})
	if err != nil {
		t.Fatalf("Judge() error = %v", err)
	}
	if res.WinnerNodeID != "node-a" {
		t.Errorf("winner = %q, want node-a", res.WinnerNodeID)
	}
	if res.BattleCardHeadline == "" {
		t.Errorf("empty battle card headline")
	}
	if len(res.ModelRankings) != 2 {
		t.Fatalf("rankings len = %d, want 2", len(res.ModelRankings))
	}
	r0 := res.ModelRankings[0]
	if r0.OverallScore != 10 {
		t.Errorf("overall_score = %v, want clamped 10", r0.OverallScore)
	}
	if r0.Dimensions.InstructionFollowing != 10 {
		t.Errorf("instruction_following = %v, want clamped 10", r0.Dimensions.InstructionFollowing)
	}
	if r0.Dimensions.VisualOrStructureQuality != 1 {
		t.Errorf("visual_or_structure_quality = %v, want clamped 1", r0.Dimensions.VisualOrStructureQuality)
	}
	if r0.Dimensions.CostEfficiency != 1 {
		t.Errorf("cost_efficiency = %v, want clamped 1", r0.Dimensions.CostEfficiency)
	}
	r1 := res.ModelRankings[1]
	if r1.OverallScore != 1 {
		t.Errorf("overall_score = %v, want clamped 1", r1.OverallScore)
	}
}

func TestJudgeRejectsMalformedOrInvalidSchema(t *testing.T) {
	key := "sk-" + "judge-bad-" + "0123456789abcdef"
	replace := func(old, new string) string {
		return strings.Replace(validJudgeJSON(), old, new, 1)
	}
	bodies := map[string]string{
		"not json":          "cannot judge",
		"empty rankings":    replace(`"model_rankings": [`, `"model_rankings": [], "ignored": [`),
		"unknown node id":   strings.Replace(validJudgeJSON(), `"node_id": "node-a"`, `"node_id": "node-x"`, 1),
		"bad winner":        strings.Replace(validJudgeJSON(), `"winner_node_id": "node-a"`, `"winner_node_id": "node-x"`, 1),
		"missing dimension": strings.Replace(validJudgeJSON(), `"conciseness": 8,`, ``, 1),
		"empty headline":    replace(`"battle_card_headline": "12轮压缩成1轮，成本直降 92%"`, `"battle_card_headline": ""`),
		"empty weaknesses":  strings.Replace(validJudgeJSON(), `"weaknesses": ["未指定移动端视口适配规则"]`, `"weaknesses": []`, 1),
		"string score":      strings.Replace(validJudgeJSON(), `"overall_score": 12.5`, `"overall_score": "8"`, 1),
	}
	candidates := []JudgeCandidate{
		{NodeID: "node-a", ModelName: "model-a", Content: "a"},
		{NodeID: "node-b", ModelName: "model-b", Content: "b"},
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
				decodeChatRequest(t, r)
				writeChatCompletion(t, w, body)
			})
			defer upstream.Close()

			_, _, err := Judge(context.Background(), nil, testTarget(upstream.URL, key), JudgeInput{Candidates: candidates})
			if err == nil {
				t.Fatal("Judge() error = nil, want error")
			}
			if strings.Contains(err.Error(), key) {
				t.Errorf("error leaked api key: %v", err)
			}
		})
	}
}

func TestExtractJSONObject(t *testing.T) {
	cases := []struct {
		name string
		raw  string
		want string
		ok   bool
	}{
		{
			name: "plain object",
			raw:  `{"a":1}`,
			want: `{"a":1}`,
			ok:   true,
		},
		{
			name: "json fence",
			raw:  "前缀\n```json\n{\"a\":{\"b\":\"}\"}}\n```\n后缀",
			want: `{"a":{"b":"}"}}`,
			ok:   true,
		},
		{
			name: "plain fence",
			raw:  "```\n{\"a\":1}\n```",
			want: `{"a":1}`,
			ok:   true,
		},
		{
			name: "prose around object",
			raw:  "结果如下：{\"a\":[1,2,3]} 请查收",
			want: `{"a":[1,2,3]}`,
			ok:   true,
		},
		{
			name: "nested braces and escaped quotes",
			raw:  `{"outer":{"text":"he said \"}\" ok"}}`,
			want: `{"outer":{"text":"he said \"}\" ok"}}`,
			ok:   true,
		},
		{
			name: "no object",
			raw:  "there is no json here",
			ok:   false,
		},
		{
			name: "empty",
			raw:  "   ",
			ok:   false,
		},
		{
			name: "truncated",
			raw:  `{"a": {"b": 1}`,
			ok:   false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ExtractJSONObject(tc.raw)
			if tc.ok {
				if err != nil {
					t.Fatalf("ExtractJSONObject() error = %v", err)
				}
				if string(got) != tc.want {
					t.Errorf("got %s, want %s", got, tc.want)
				}
			} else if err == nil {
				t.Errorf("ExtractJSONObject() = %s, want error", got)
			}
		})
	}
}

func TestRequestJSONChatContextCanceled(t *testing.T) {
	key := "sk-" + "cancel-" + "0123456789abcdef"
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case started <- struct{}{}:
		default:
		}
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}))
	defer upstream.Close()

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-started
		cancel()
	}()
	_, err := RequestJSONChat(ctx, nil, testTarget(upstream.URL, key), []llm.Message{{Role: "user", Content: "hi"}})
	close(release)
	if err == nil {
		t.Fatal("RequestJSONChat() error = nil, want canceled")
	}
	if ErrorCode(err) != "CONTEXT_CANCELED" {
		t.Errorf("ErrorCode = %q, want CONTEXT_CANCELED", ErrorCode(err))
	}
}

func TestRequestJSONChatRejectsOversizedResponse(t *testing.T) {
	key := "sk-" + "oversize-" + "0123456789abcdef"
	upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(make([]byte, MaxJSONResponseBytes+100))
	})
	defer upstream.Close()

	_, err := RequestJSONChat(context.Background(), nil, testTarget(upstream.URL, key), []llm.Message{{Role: "user", Content: "hi"}})
	if err == nil {
		t.Fatal("RequestJSONChat() error = nil, want oversized error")
	}
	if ErrorCode(err) != "UPSTREAM_RESPONSE_TOO_LARGE" {
		t.Errorf("ErrorCode = %q, want UPSTREAM_RESPONSE_TOO_LARGE", ErrorCode(err))
	}
}

func TestRequestJSONChatBadResponseShape(t *testing.T) {
	key := "sk-" + "bads-" + "0123456789abcdef"
	upstream := newMockUpstream(t, key, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"choices":[]}`)
	})
	defer upstream.Close()

	_, err := RequestJSONChat(context.Background(), nil, testTarget(upstream.URL, key), []llm.Message{{Role: "user", Content: "hi"}})
	if err == nil {
		t.Fatal("RequestJSONChat() error = nil, want empty choices error")
	}
	if ErrorCode(err) != "UPSTREAM_EMPTY" {
		t.Errorf("ErrorCode = %q, want UPSTREAM_EMPTY", ErrorCode(err))
	}
	// Base URL validation.
	if _, err := RequestJSONChat(context.Background(), nil, Target{BaseURL: "ftp://bad", Model: "m"}, []llm.Message{{Role: "user", Content: "hi"}}); ErrorCode(err) != "INVALID_BASE_URL" {
		t.Errorf("invalid base url code = %q", ErrorCode(err))
	}
}
