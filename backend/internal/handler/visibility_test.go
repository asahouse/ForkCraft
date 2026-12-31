package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/httpx"
)

const testProjectID = "22222222-2222-4222-8222-222222222222"

func newVisibilityRequest(body string) *http.Request {
	req := newAuthedRequest(http.MethodPatch, "/api/v1/projects/"+testProjectID+"/visibility", strings.NewReader(body))
	req.SetPathValue("id", testProjectID)
	return req
}

func TestVisibilityUnauthorized(t *testing.T) {
	h := NewVisibilityHandler(nil, config.Config{ModerationMock: true})
	req := httptest.NewRequest(http.MethodPatch, "/api/v1/projects/"+testProjectID+"/visibility", strings.NewReader(`{"visibility":"private"}`))
	req.SetPathValue("id", testProjectID)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeUnauthorized {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeUnauthorized)
	}
}

func TestVisibilityInvalidIDReturnsNotFound(t *testing.T) {
	h := NewVisibilityHandler(nil, config.Config{ModerationMock: true})
	req := newAuthedRequest(http.MethodPatch, "/api/v1/projects/not-a-uuid/visibility", strings.NewReader(`{"visibility":"public"}`))
	req.SetPathValue("id", "not-a-uuid")
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeNotFound {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeNotFound)
	}
}

func TestVisibilityInvalidJSON(t *testing.T) {
	h := NewVisibilityHandler(nil, config.Config{ModerationMock: true})
	req := newVisibilityRequest("{bad")
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
}

func TestVisibilityInvalidEnum(t *testing.T) {
	h := NewVisibilityHandler(nil, config.Config{ModerationMock: true})
	req := newVisibilityRequest(`{"visibility":"world"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	if !strings.Contains(env.Message, "visibility") {
		t.Errorf("message = %q, want visibility hint", env.Message)
	}
}

func TestVisibilityNoDatabaseReturnsInternal(t *testing.T) {
	h := NewVisibilityHandler(nil, config.Config{ModerationMock: true})
	for _, visibility := range []string{"private", "unlisted", "public"} {
		t.Run(visibility, func(t *testing.T) {
			req := newVisibilityRequest(`{"visibility":"` + visibility + `"}`)
			rec := httptest.NewRecorder()
			h.Update(rec, req)

			if rec.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want 500", rec.Code)
			}
			if env := decodeEnvelope(t, rec); env.Code != httpx.CodeInternal {
				t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
			}
		})
	}
}

func TestHighRiskCategories(t *testing.T) {
	apiKey := "sk-" + "1234567890abcdef1234567890"
	cloudKey := "AK" + "IAIOSFODNN7EXAMPLE"

	cats := highRiskCategories([]string{
		"prefix " + cloudKey + " suffix",
		"token " + apiKey,
		"medium only 13800138000 user@example.com",
	})
	if len(cats) != 2 || cats[0] != "api_key" || cats[1] != "cloud_key" {
		t.Fatalf("highRiskCategories() = %v, want [api_key cloud_key]", cats)
	}
	for _, c := range cats {
		if strings.Contains(c, apiKey) || strings.Contains(c, cloudKey) {
			t.Errorf("category leaked raw secret: %q", c)
		}
	}

	if got := highRiskCategories([]string{"phone 13800138000", "mail a@b.com", "ip 192.168.1.1"}); got != nil {
		t.Errorf("medium-only categories = %v, want nil", got)
	}
	if got := highRiskCategories(nil); got != nil {
		t.Errorf("empty categories = %v, want nil", got)
	}
}
