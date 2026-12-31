package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

var testAPIKey = "sk-" + "unit-test-" + "key-abcdef0123456789"

func TestStreamChatParsesReasoningContentAndUsage(t *testing.T) {
	requestBody := make(chan map[string]any, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			t.Errorf("path = %q, want /v1/chat/completions", r.URL.Path)
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+testAPIKey {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode request body: %v", err)
		}
		requestBody <- body

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, ok := w.(http.Flusher)
		if !ok {
			t.Errorf("response writer is not a flusher")
			return
		}
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"reasoning_content\":\"先分析\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"你好\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"世界\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: {\"choices\":[],\"usage\":{\"prompt_tokens\":12,\"completion_tokens\":7}}\n\n")
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer srv.Close()

	var reasoning, content strings.Builder
	result, err := NewClient().StreamChat(
		context.Background(),
		srv.URL+"/v1",
		testAPIKey,
		"mock-model",
		[]Message{{Role: "user", Content: "hello"}},
		StreamCallbacks{
			OnReasoning: func(d string) { reasoning.WriteString(d) },
			OnContent:   func(d string) { content.WriteString(d) },
		},
	)
	if err != nil {
		t.Fatalf("StreamChat error: %v", err)
	}

	body := <-requestBody
	if stream, _ := body["stream"].(bool); !stream {
		t.Fatalf("request body stream = %v, want true", body["stream"])
	}
	opts, ok := body["stream_options"].(map[string]any)
	if !ok {
		t.Fatalf("stream_options missing in request body: %v", body)
	}
	if include, _ := opts["include_usage"].(bool); !include {
		t.Fatalf("stream_options.include_usage = %v, want true", opts["include_usage"])
	}
	if body["model"] != "mock-model" {
		t.Fatalf("model = %v, want mock-model", body["model"])
	}

	if reasoning.String() != "先分析" {
		t.Errorf("reasoning = %q", reasoning.String())
	}
	if content.String() != "你好世界" {
		t.Errorf("content = %q", content.String())
	}
	if result.Reasoning != "先分析" || result.Content != "你好世界" {
		t.Errorf("result = %+v", result)
	}
	if result.TokenIn != 12 || result.TokenOut != 7 {
		t.Errorf("tokens = (%d, %d), want (12, 7)", result.TokenIn, result.TokenOut)
	}
	if !result.UsageReported {
		t.Errorf("UsageReported = false, want true")
	}
	if result.Latency <= 0 {
		t.Errorf("Latency = %v, want > 0", result.Latency)
	}
}

func TestStreamChatFallsBackToEstimatedUsage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"hello world from mock upstream\"}}]}\n\n")
		flusher.Flush()
		fmt.Fprint(w, "data: [DONE]\n\n")
		flusher.Flush()
	}))
	defer srv.Close()

	prompt := "please describe this project in detail"
	result, err := NewClient().StreamChat(
		context.Background(),
		srv.URL+"/v1",
		testAPIKey,
		"mock-model",
		[]Message{{Role: "user", Content: prompt}},
		StreamCallbacks{},
	)
	if err != nil {
		t.Fatalf("StreamChat error: %v", err)
	}
	if result.UsageReported {
		t.Errorf("UsageReported = true, want false when upstream omits usage")
	}
	if result.TokenIn != EstimateTokens(prompt+"\n") || result.TokenIn < 1 {
		t.Errorf("TokenIn = %d, want estimated %d", result.TokenIn, EstimateTokens(prompt+"\n"))
	}
	wantOut := EstimateTokens("hello world from mock upstream")
	if result.TokenOut != wantOut || wantOut < 1 {
		t.Errorf("TokenOut = %d, want estimated %d", result.TokenOut, wantOut)
	}
}

func TestStreamChatNon200ReturnsTypedError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprint(w, `{"error":{"message":"bad key `+testAPIKey+`"}}`)
	}))
	defer srv.Close()

	_, err := NewClient().StreamChat(
		context.Background(),
		srv.URL+"/v1",
		testAPIKey,
		"mock-model",
		[]Message{{Role: "user", Content: "hi"}},
		StreamCallbacks{},
	)
	if err == nil {
		t.Fatal("expected error for non-200 response")
	}
	if code := ErrorCode(err); code != "UPSTREAM_AUTH" {
		t.Errorf("ErrorCode = %q, want UPSTREAM_AUTH", code)
	}
	var llmErr *Error
	if !errors.As(err, &llmErr) || llmErr.StatusCode != http.StatusUnauthorized {
		t.Errorf("StatusCode = %d, want 401", llmErr.StatusCode)
	}
	if strings.Contains(err.Error(), testAPIKey) {
		t.Errorf("error message leaked API key: %q", err.Error())
	}
}

func TestStreamChatContextCancelAbortsUpstream(t *testing.T) {
	upstreamDone := make(chan time.Time, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher := w.(http.Flusher)
		fmt.Fprint(w, "data: {\"choices\":[{\"delta\":{\"content\":\"first\"}}]}\n\n")
		flusher.Flush()
		<-r.Context().Done()
		select {
		case upstreamDone <- time.Now():
		default:
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	var cancelAt time.Time
	_, err := NewClient().StreamChat(
		ctx,
		srv.URL+"/v1",
		testAPIKey,
		"mock-model",
		[]Message{{Role: "user", Content: "stream forever"}},
		StreamCallbacks{
			OnContent: func(string) {
				cancelAt = time.Now()
				cancel()
			},
		},
	)
	if err == nil {
		t.Fatal("expected error after context cancellation")
	}

	select {
	case doneAt := <-upstreamDone:
		if elapsed := doneAt.Sub(cancelAt); elapsed > 200*time.Millisecond {
			t.Fatalf("upstream observed cancel after %v, want <= 200ms", elapsed)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("upstream did not observe context cancellation")
	}
}

func TestRegistryOverridesAndCost(t *testing.T) {
	t.Setenv("SILICONFLOW_BASE_URL", "https://override.example.test/v1")
	if got := ResolveBaseURL(ProviderSiliconFlow); got != "https://override.example.test/v1" {
		t.Errorf("ResolveBaseURL = %q, want override", got)
	}
	if got := ResolveBaseURL(ProviderAliyunBailian); !strings.Contains(got, "dashscope.aliyuncs.com") {
		t.Errorf("default aliyun base url = %q", got)
	}

	t.Setenv("DASHSCOPE_API_KEY", "env-key-value")
	if got := EnvAPIKey(ProviderAliyunBailian); got != "env-key-value" {
		t.Errorf("EnvAPIKey = %q", got)
	}

	info := Lookup(ProviderSiliconFlow, "deepseek-ai/DeepSeek-V3")
	if info.FilingNo == "" {
		t.Errorf("FilingNo must be non-empty placeholder")
	}
	if info.InputCNYPerMillion <= 0 || info.OutputCNYPerMillion <= 0 {
		t.Errorf("pricing must be positive: %+v", info)
	}

	if got := CalcCostCredits(0); got != 0 {
		t.Errorf("CalcCostCredits(0) = %d, want 0", got)
	}
	if got := CalcCostCredits(0.000001); got != 1 {
		t.Errorf("CalcCostCredits(tiny) = %d, want 1", got)
	}
	if got := CalcCostCredits(0.01); got != 2 { // 0.01 * 100 * 1.3 = 1.3 -> ceil 2
		t.Errorf("CalcCostCredits(0.01) = %d, want 2", got)
	}
	if got := EstimateTokens(""); got != 0 {
		t.Errorf("EstimateTokens(empty) = %d, want 0", got)
	}
	if got := EstimateTokens("你好世界"); got < 1 {
		t.Errorf("EstimateTokens(cjk) = %d, want >= 1", got)
	}
}
