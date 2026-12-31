package handler

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forkcraft/backend/internal/httpx"
)

func newExtensionRequest() *http.Request {
	req := httptest.NewRequest(http.MethodGet, "/api/v1/public/extension/adapters", nil)
	return req.WithContext(httpx.WithRequestID(req.Context(), testRequestID))
}

func TestExtensionAdaptersReturnsSixPlatforms(t *testing.T) {
	h := NewExtensionHandler()
	rec := httptest.NewRecorder()
	h.Adapters(rec, newExtensionRequest())

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	if !strings.Contains(rec.Header().Get("Content-Type"), "application/json") {
		t.Errorf("Content-Type = %q, want application/json", rec.Header().Get("Content-Type"))
	}
	if rec.Header().Get("Cache-Control") == "" {
		t.Error("Cache-Control header should be set for hot-updatable adapters")
	}

	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK || env.Message != "ok" || env.RequestID != testRequestID {
		t.Fatalf("envelope = %+v", env)
	}

	var data ExtensionAdaptersData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.SchemaVersion != "1.0" {
		t.Errorf("schema_version = %q, want 1.0", data.SchemaVersion)
	}
	if data.UpdatedAt == "" {
		t.Error("updated_at must not be empty")
	}
	if _, err := time.Parse(time.RFC3339, data.UpdatedAt); err != nil {
		t.Errorf("updated_at is not RFC3339: %v", err)
	}
	if data.CacheTTLHours != 24 {
		t.Errorf("cache_ttl_hours = %d, want 24", data.CacheTTLHours)
	}

	wantOrder := []string{"deepseek", "doubao", "kimi", "qwen", "chatgpt", "claude"}
	if len(data.Platforms) != len(wantOrder) {
		t.Fatalf("platforms count = %d, want %d", len(data.Platforms), len(wantOrder))
	}
	seen := map[string]bool{}
	for i, adapter := range data.Platforms {
		if adapter.Platform != wantOrder[i] {
			t.Errorf("platforms[%d] = %q, want %q", i, adapter.Platform, wantOrder[i])
		}
		if seen[adapter.Platform] {
			t.Errorf("duplicate platform %q", adapter.Platform)
		}
		seen[adapter.Platform] = true
		if adapter.Label == "" || len(adapter.Domains) == 0 || adapter.DefaultModel == "" {
			t.Errorf("platform %q missing label/domains/default_model", adapter.Platform)
		}
		sel := adapter.Selectors
		if sel.Turn == "" || sel.UserTurn == "" || sel.AssistantTurn == "" ||
			sel.Content == "" || sel.CodeBlock == "" || sel.Title == "" {
			t.Errorf("platform %q has incomplete selectors: %+v", adapter.Platform, sel)
		}
	}
}

func TestExtensionAdaptersReturnsIndependentSnapshots(t *testing.T) {
	first := DefaultExtensionAdapters()
	first[0].Domains[0] = "mutated.example"
	second := DefaultExtensionAdapters()
	if second[0].Domains[0] == "mutated.example" {
		t.Error("DefaultExtensionAdapters should return fresh snapshots")
	}
}
