package handler

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"forkcraft/backend/internal/httpx"
)

const forkNodeTestID = "44444444-4444-4444-8444-444444444444"

func newForkRequest(body string) *http.Request {
	var req *http.Request
	if body == "" {
		req = newAuthedRequest(http.MethodPost, "/api/v1/projects/"+testProjectID+"/fork", nil)
	} else {
		req = newAuthedRequest(http.MethodPost, "/api/v1/projects/"+testProjectID+"/fork", strings.NewReader(body))
	}
	req.SetPathValue("id", testProjectID)
	return req
}

func TestForkUnauthorized(t *testing.T) {
	h := NewProjectsHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+testProjectID+"/fork", nil)
	req.SetPathValue("id", testProjectID)
	rec := httptest.NewRecorder()
	h.Fork(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestForkInvalidProjectIDReturnsNotFound(t *testing.T) {
	h := NewProjectsHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/projects/not-a-uuid/fork", nil)
	req.SetPathValue("id", "not-a-uuid")
	rec := httptest.NewRecorder()
	h.Fork(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

// With no database configured, a request that passes body parsing fails at the
// store layer (500), proving the empty body was accepted as a whole-project fork.
func TestForkEmptyBodyAccepted(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Fork(rec, newForkRequest(""))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (store reached), body=%s", rec.Code, rec.Body.String())
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
	}
}

func TestForkEmptyJSONObjectAccepted(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Fork(rec, newForkRequest(`{}`))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (store reached), body=%s", rec.Code, rec.Body.String())
	}
}

func TestForkValidFromNodeIDAccepted(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Fork(rec, newForkRequest(`{"from_node_id":"`+forkNodeTestID+`"}`))

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (store reached), body=%s", rec.Code, rec.Body.String())
	}
}

func TestForkMalformedFromNodeIDRejected(t *testing.T) {
	for _, bad := range []string{"not-a-uuid", "123", "44444444-4444-4444-8444-44444444444g", strings.Repeat("a", 36)} {
		h := NewProjectsHandler(nil)
		rec := httptest.NewRecorder()
		h.Fork(rec, newForkRequest(`{"from_node_id":"`+bad+`"}`))

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("from_node_id %q: status = %d, want 400", bad, rec.Code)
		}
		env := decodeEnvelope(t, rec)
		if env.Code != httpx.CodeBadRequest {
			t.Errorf("from_node_id %q: code = %d, want %d", bad, env.Code, httpx.CodeBadRequest)
		}
		if env.Message != "invalid from_node_id" {
			t.Errorf("from_node_id %q: message = %q, want invalid from_node_id", bad, env.Message)
		}
	}
}

func TestForkInvalidJSONRejected(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Fork(rec, newForkRequest(`{bad`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestForkOversizedBodyRejected(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	body := `{"from_node_id":"` + forkNodeTestID + `","pad":"` + strings.Repeat("x", 5<<10) + `"}`
	h.Fork(rec, newForkRequest(body))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func newUpdateProjectRequest(body string) *http.Request {
	req := newAuthedRequest(http.MethodPatch, "/api/v1/projects/"+testProjectID, strings.NewReader(body))
	req.SetPathValue("id", testProjectID)
	return req
}

func TestUpdateSummaryTooLongRejected(t *testing.T) {
	h := NewProjectsHandler(nil)
	long := strings.Repeat("长", 501)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"title":"标题","summary":"`+long+`"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	if !strings.Contains(env.Message, "summary") {
		t.Errorf("message = %q, want summary length error", env.Message)
	}
}

func TestUpdateSummaryAtLimitPassesValidation(t *testing.T) {
	h := NewProjectsHandler(nil)
	exact := strings.Repeat("长", 500)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"title":"标题","summary":"`+exact+`"}`))

	// Validation passes; without a database the store error surfaces instead.
	env := decodeEnvelope(t, rec)
	if strings.Contains(env.Message, "summary") {
		t.Fatalf("500-rune summary rejected: %q", env.Message)
	}
}

func TestUpdateSummaryTrimmedBeforeLengthCheck(t *testing.T) {
	h := NewProjectsHandler(nil)
	padded := "  " + strings.Repeat("长", 500) + "  "
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"title":"标题","summary":"`+padded+`"}`))

	env := decodeEnvelope(t, rec)
	if strings.Contains(env.Message, "summary") {
		t.Fatalf("trimmed 500-rune summary rejected: %q", env.Message)
	}
}

func TestRedactUnauthorized(t *testing.T) {
	h := NewProjectsHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/projects/"+testProjectID+"/redact", nil)
	req.SetPathValue("id", testProjectID)
	rec := httptest.NewRecorder()
	h.Redact(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
}

func TestRedactInvalidProjectIDReturnsNotFound(t *testing.T) {
	h := NewProjectsHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/projects/not-a-uuid/redact", nil)
	req.SetPathValue("id", "not-a-uuid")
	rec := httptest.NewRecorder()
	h.Redact(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
}

func TestRedactNoDatabaseReturnsInternal(t *testing.T) {
	h := NewProjectsHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/projects/"+testProjectID+"/redact", nil)
	req.SetPathValue("id", testProjectID)
	rec := httptest.NewRecorder()
	h.Redact(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestUpdateDefaultNodeIDAloneAccepted(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"default_node_id":"`+forkNodeTestID+`"}`))

	// Validation passes without a title; without a database the store error surfaces as 500.
	assertUpdateStoreError(t, rec)
}

func TestUpdateDefaultNodeIDWithTitleAccepted(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"title":"标题","default_node_id":"`+forkNodeTestID+`"}`))

	assertUpdateStoreError(t, rec)
}

func TestUpdateDefaultNodeIDEmptyStringClearsAccepted(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"default_node_id":"   "}`))

	assertUpdateStoreError(t, rec)
}

// assertUpdateStoreError 验证基础设施错误（此处为 DB 未配置）走 500 通用信封，
// 绝不把驱动/存储错误文本当 400 回显给客户端。
func assertUpdateStoreError(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (store error), body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
	}
	if strings.Contains(env.Message, "database") || strings.Contains(env.Message, "configured") {
		t.Errorf("store error detail leaked to client: %q", env.Message)
	}
}

func TestUpdateValidationErrorReturns400(t *testing.T) {
	cases := []struct {
		name string
		body string
		want string
	}{
		{name: "invalid category", body: `{"title":"标题","category":"not_a_category"}`, want: "category"},
		{name: "title too long", body: `{"title":"` + strings.Repeat("长", 201) + `"}`, want: "title"},
		{name: "summary too long", body: `{"title":"标题","summary":"` + strings.Repeat("长", 501) + `"}`, want: "summary"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewProjectsHandler(nil)
			rec := httptest.NewRecorder()
			h.Update(rec, newUpdateProjectRequest(tc.body))

			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (validation), body=%s", rec.Code, rec.Body.String())
			}
			env := decodeEnvelope(t, rec)
			if env.Code != httpx.CodeBadRequest {
				t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
			}
			if !strings.Contains(env.Message, tc.want) {
				t.Errorf("message = %q, want readable %s validation reason", env.Message, tc.want)
			}
		})
	}
}

func TestUpdateStoreErrorReturns500NotBadRequest(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"title":"合法标题"}`))

	assertUpdateStoreError(t, rec)
}

func TestUpdateMalformedDefaultNodeIDRejected(t *testing.T) {
	for _, bad := range []string{"not-a-uuid", "123", "44444444-4444-4444-8444-44444444444g", strings.Repeat("a", 36)} {
		h := NewProjectsHandler(nil)
		rec := httptest.NewRecorder()
		h.Update(rec, newUpdateProjectRequest(`{"default_node_id":"`+bad+`"}`))

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("default_node_id %q: status = %d, want 400", bad, rec.Code)
		}
		env := decodeEnvelope(t, rec)
		if env.Code != httpx.CodeBadRequest {
			t.Errorf("default_node_id %q: code = %d, want %d", bad, env.Code, httpx.CodeBadRequest)
		}
		if env.Message != "invalid default_node_id" {
			t.Errorf("default_node_id %q: message = %q, want invalid default_node_id", bad, env.Message)
		}
	}
}

func TestUpdateMalformedDefaultNodeIDRejectedEvenWithTitle(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"title":"标题","default_node_id":"bad"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Message != "invalid default_node_id" {
		t.Errorf("message = %q, want invalid default_node_id", env.Message)
	}
}

func TestUpdateEmptyTitleWithoutDefaultNodeIDStillRejected(t *testing.T) {
	h := NewProjectsHandler(nil)
	rec := httptest.NewRecorder()
	h.Update(rec, newUpdateProjectRequest(`{"summary":"仅摘要"}`))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if env := decodeEnvelope(t, rec); !strings.Contains(env.Message, "title") {
		t.Errorf("message = %q, want title validation error", env.Message)
	}
}
