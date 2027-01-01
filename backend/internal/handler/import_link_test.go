package handler

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/linkfetch"
)

func newFetchLinkRequest(body string) *http.Request {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/fetch-link", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return req.WithContext(httpx.WithRequestID(req.Context(), testRequestID))
}

func TestFetchLinkExtractedSuccessWithoutAuth(t *testing.T) {
	h := newImportLinkHandler(func(ctx context.Context, rawURL string) (*linkfetch.FetchResult, error) {
		return &linkfetch.FetchResult{
			Status:           linkfetch.StatusExtracted,
			DetectedPlatform: "deepseek",
			PlatformLabel:    "DeepSeek",
			NormalizedURL:    rawURL,
			Title:            "太阳系演示",
			Content:          "### 用户\n\n做一个太阳系",
			Summary:          "做一个太阳系",
			ExportGuide:      "复制分享链接",
		}, nil
	})

	rec := httptest.NewRecorder()
	h.FetchLink(rec, newFetchLinkRequest(`{"url":"https://chat.deepseek.com/share/abc"}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK || env.Message != "ok" || env.RequestID != testRequestID {
		t.Fatalf("envelope = %+v", env)
	}
	var data linkfetch.FetchResult
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.Status != linkfetch.StatusExtracted {
		t.Errorf("status = %q, want extracted", data.Status)
	}
	if data.DetectedPlatform != "deepseek" || data.Title != "太阳系演示" || data.Content == "" {
		t.Errorf("unexpected data: %+v", data)
	}
}

func TestFetchLinkManualAssistReturnsOKEnvelope(t *testing.T) {
	h := newImportLinkHandler(func(ctx context.Context, rawURL string) (*linkfetch.FetchResult, error) {
		return &linkfetch.FetchResult{
			Status:           linkfetch.StatusManualAssist,
			DetectedPlatform: "qoder",
			PlatformLabel:    "Qoder",
			NormalizedURL:    rawURL,
			TitleHint:        "Qoder 分享",
			Reason:           "页面需要登录",
			ExportGuide:      "在 QoderWork 菜单点击「导出对话记录」",
		}, nil
	})

	rec := httptest.NewRecorder()
	h.FetchLink(rec, newFetchLinkRequest(`{"url":"https://qoder.com/share/1"}`))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	var data linkfetch.FetchResult
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.Status != linkfetch.StatusManualAssist || data.ExportGuide == "" || data.Reason == "" {
		t.Errorf("unexpected data: %+v", data)
	}
}

func TestFetchLinkRejectsUnknownDomain(t *testing.T) {
	h := NewImportLinkHandler()
	rec := httptest.NewRecorder()
	h.FetchLink(rec, newFetchLinkRequest(`{"url":"https://evil.example.com/share/1"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	if !strings.Contains(env.Message, "domain") {
		t.Errorf("message = %q, want domain hint", env.Message)
	}
}

func TestFetchLinkRejectsNonHTTPS(t *testing.T) {
	h := NewImportLinkHandler()
	rec := httptest.NewRecorder()
	h.FetchLink(rec, newFetchLinkRequest(`{"url":"http://chat.deepseek.com/share/1"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	if !strings.Contains(env.Message, "https") {
		t.Errorf("message = %q, want https hint", env.Message)
	}
}

func TestFetchLinkRejectsMalformedRequests(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"invalid json", `{not json`},
		{"missing url", `{}`},
		{"blank url", `{"url":"   "}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewImportLinkHandler()
			rec := httptest.NewRecorder()
			h.FetchLink(rec, newFetchLinkRequest(tc.body))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if env := decodeEnvelope(t, rec); env.Code != httpx.CodeBadRequest {
				t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
			}
		})
	}
}

func TestFetchLinkRateLimitsPerIP(t *testing.T) {
	h := newImportLinkHandler(func(ctx context.Context, rawURL string) (*linkfetch.FetchResult, error) {
		return &linkfetch.FetchResult{
			Status:           linkfetch.StatusExtracted,
			DetectedPlatform: "deepseek",
			PlatformLabel:    "DeepSeek",
			NormalizedURL:    rawURL,
			Title:            "t",
			Content:          "c",
		}, nil
	})

	for i := 0; i < linkFetchRateLimit; i++ {
		rec := httptest.NewRecorder()
		h.FetchLink(rec, newFetchLinkRequest(`{"url":"https://chat.deepseek.com/share/1"}`))
		if rec.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i+1, rec.Code)
		}
	}

	rec := httptest.NewRecorder()
	h.FetchLink(rec, newFetchLinkRequest(`{"url":"https://chat.deepseek.com/share/1"}`))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request %d status = %d, want 429", linkFetchRateLimit+1, rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeRateLimited {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeRateLimited)
	}

	otherIP := newFetchLinkRequest(`{"url":"https://chat.deepseek.com/share/1"}`)
	otherIP.Header.Set("X-Forwarded-For", "203.0.113.9")
	recOther := httptest.NewRecorder()
	h.FetchLink(recOther, otherIP)
	if recOther.Code != http.StatusOK {
		t.Errorf("other IP status = %d, want 200", recOther.Code)
	}
}
