package handler

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/redactor"
	"forkcraft/backend/internal/repo"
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

type visibilityStubStore struct {
	project   *repo.ProjectRecord
	texts     []string
	scanErr   error
	updates   []string
	updateErr error
}

func newVisibilityStubStore(texts ...string) *visibilityStubStore {
	return &visibilityStubStore{
		project: &repo.ProjectRecord{
			ID:          testProjectID,
			OwnerID:     "11111111-1111-4111-8111-111111111111",
			Visibility:  repo.VisibilityPrivate,
			AuditStatus: "pending",
		},
		texts: texts,
	}
}

func (s *visibilityStubStore) GetProjectForOwner(_ context.Context, projectID, ownerID string) (*repo.ProjectRecord, error) {
	if s.project == nil || s.project.ID != projectID || s.project.OwnerID != ownerID {
		return nil, repo.ErrNotFound
	}
	return s.project, nil
}

func (s *visibilityStubStore) GetProjectScanTexts(_ context.Context, _ string) ([]string, error) {
	return s.texts, s.scanErr
}

func (s *visibilityStubStore) UpdateProjectVisibility(_ context.Context, _ string, visibility string) error {
	if s.updateErr != nil {
		return s.updateErr
	}
	s.updates = append(s.updates, visibility)
	return nil
}

type spyModerator struct {
	calls   int
	allowed bool
	reason  string
	err     error
}

func (s *spyModerator) CheckText(_ context.Context, _ string) (bool, string, error) {
	s.calls++
	return s.allowed, s.reason, s.err
}

func TestVisibilityPublicModeratorBlockedStaysPrivate(t *testing.T) {
	store := newVisibilityStubStore("正常内容", "违规测试 "+redactor.ModerationBlockTestMarker)
	h := NewVisibilityHandlerWithStore(store, config.Config{}, redactor.MockModerator{})
	req := newVisibilityRequest(`{"visibility":"public"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeModerationRejected {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeModerationRejected)
	}
	if len(store.updates) != 0 {
		t.Errorf("visibility was updated despite moderation rejection: %v", store.updates)
	}
	if strings.Contains(rec.Body.String(), redactor.ModerationBlockTestMarker) {
		t.Errorf("moderation response leaked blocked content: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), redactor.ReasonModerationMockBlocked) {
		t.Errorf("response missing moderation reason: %s", rec.Body.String())
	}
}

func TestVisibilityPublicUnconfiguredModeratorFailsClosed(t *testing.T) {
	store := newVisibilityStubStore("完全正常的内容")
	h := NewVisibilityHandlerWithStore(store, config.Config{}, redactor.UnconfiguredModerator{})
	req := newVisibilityRequest(`{"visibility":"public"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeModerationRejected {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeModerationRejected)
	}
	if len(store.updates) != 0 {
		t.Errorf("unconfigured moderator must fail closed, updates=%v", store.updates)
	}
	if !strings.Contains(rec.Body.String(), redactor.ReasonModerationUnavailable) {
		t.Errorf("response missing moderation_unavailable reason: %s", rec.Body.String())
	}
}

func TestVisibilityPublicModeratorErrorFailsClosed(t *testing.T) {
	store := newVisibilityStubStore("正常内容")
	mod := &spyModerator{allowed: false, err: errors.New("network down")}
	h := NewVisibilityHandlerWithStore(store, config.Config{}, mod)
	req := newVisibilityRequest(`{"visibility":"public"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeModerationRejected {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeModerationRejected)
	}
	if len(store.updates) != 0 {
		t.Errorf("moderator error must fail closed, updates=%v", store.updates)
	}
	if mod.calls == 0 {
		t.Error("moderator was not called")
	}
}

func TestVisibilityPublicApprovedWithMockModerator(t *testing.T) {
	store := newVisibilityStubStore("正常的公开作品内容")
	h := NewVisibilityHandlerWithStore(store, config.Config{}, redactor.MockModerator{})
	req := newVisibilityRequest(`{"visibility":"public"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	if len(store.updates) != 1 || store.updates[0] != repo.VisibilityPublic {
		t.Fatalf("updates = %v, want [public]", store.updates)
	}
	if !strings.Contains(string(env.Data), `"visibility":"public"`) || !strings.Contains(string(env.Data), `"audit_status":"approved"`) {
		t.Errorf("unexpected response data: %s", string(env.Data))
	}
}

func TestVisibilityHighRiskRejectedBeforeModerator(t *testing.T) {
	fakeKey := "sk-" + "1234567890abcdef1234567890"
	store := newVisibilityStubStore("泄漏密钥 " + fakeKey)
	mod := &spyModerator{allowed: true}
	h := NewVisibilityHandlerWithStore(store, config.Config{}, mod)
	req := newVisibilityRequest(`{"visibility":"public"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeHighRiskSecret {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeHighRiskSecret)
	}
	if mod.calls != 0 {
		t.Errorf("moderator calls = %d, want 0 (high-risk scan must run first)", mod.calls)
	}
	if len(store.updates) != 0 {
		t.Errorf("updates = %v, want none", store.updates)
	}
	if strings.Contains(rec.Body.String(), fakeKey) {
		t.Error("rejection response leaked the raw secret")
	}
}

func TestVisibilityPrivateDoesNotCallModerator(t *testing.T) {
	store := newVisibilityStubStore(redactor.ModerationBlockTestMarker)
	mod := &spyModerator{allowed: true}
	h := NewVisibilityHandlerWithStore(store, config.Config{}, mod)
	req := newVisibilityRequest(`{"visibility":"private"}`)
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if mod.calls != 0 {
		t.Errorf("moderator calls = %d, want 0 for private visibility", mod.calls)
	}
	if len(store.updates) != 1 || store.updates[0] != repo.VisibilityPrivate {
		t.Errorf("updates = %v, want [private]", store.updates)
	}
}

func TestVisibilityNotFoundWithStubStore(t *testing.T) {
	store := newVisibilityStubStore("normal")
	h := NewVisibilityHandlerWithStore(store, config.Config{}, redactor.MockModerator{})
	req := newAuthedRequest(http.MethodPatch, "/api/v1/projects/"+testProjectID+"/visibility", strings.NewReader(`{"visibility":"public"}`))
	req.SetPathValue("id", "33333333-3333-4333-8333-333333333333")
	rec := httptest.NewRecorder()
	h.Update(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeNotFound {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeNotFound)
	}
}
