package handler

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/ucas"
)

const testRequestID = "req_test_import"

type envelope struct {
	Code      int             `json:"code"`
	Message   string          `json:"message"`
	RequestID string          `json:"request_id"`
	Data      json.RawMessage `json:"data"`
}

func decodeEnvelope(t *testing.T, rec *httptest.ResponseRecorder) envelope {
	t.Helper()
	var env envelope
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body=%s)", err, rec.Body.String())
	}
	return env
}

func newAuthedRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	ctx := auth.WithUserID(req.Context(), "11111111-1111-4111-8111-111111111111")
	ctx = httpx.WithRequestID(ctx, testRequestID)
	return req.WithContext(ctx)
}

func validImportDocument(confirmed bool) ucas.Document {
	return ucas.Document{
		SchemaVersion:      "1.0",
		SourcePlatform:     "manual",
		Title:              "测试对话",
		Category:           "html_app",
		RedactionConfirmed: confirmed,
		Nodes: []ucas.Node{
			{
				ClientID: "n1",
				Role:     "user",
				Content:  "帮我做一个页面",
			},
		},
	}
}

func marshalDoc(t *testing.T, doc ucas.Document) []byte {
	t.Helper()
	b, err := json.Marshal(doc)
	if err != nil {
		t.Fatalf("marshal doc: %v", err)
	}
	return b
}

func TestImportUnauthorized(t *testing.T) {
	h := NewImportHandler(nil)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/import/ucas", bytes.NewReader(marshalDoc(t, validImportDocument(true))))
	rec := httptest.NewRecorder()
	h.Import(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeUnauthorized {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeUnauthorized)
	}
}

func TestImportInvalidJSON(t *testing.T) {
	h := NewImportHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/import/ucas", strings.NewReader("{not json"))
	rec := httptest.NewRecorder()
	h.Import(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
}

func TestImportBodyTooLarge(t *testing.T) {
	h := NewImportHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/import/ucas", &spaceReader{remaining: maxImportBodyBytes + 1})
	rec := httptest.NewRecorder()
	h.Import(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	if !strings.Contains(env.Message, "20MB") {
		t.Errorf("message = %q, want 20MB hint", env.Message)
	}
}

type spaceReader struct {
	remaining int
}

func (s *spaceReader) Read(p []byte) (int, error) {
	if s.remaining <= 0 {
		return 0, io.EOF
	}
	n := len(p)
	if n > s.remaining {
		n = s.remaining
	}
	for i := 0; i < n; i++ {
		p[i] = ' '
	}
	s.remaining -= n
	return n, nil
}

func TestImportValidationErrors(t *testing.T) {
	doc := validImportDocument(true)
	doc.Title = ""
	doc.Nodes = nil

	h := NewImportHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/import/ucas", bytes.NewReader(marshalDoc(t, doc)))
	rec := httptest.NewRecorder()
	h.Import(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Fatalf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	var data importValidationData
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode validation data: %v", err)
	}
	if len(data.Errors) < 2 {
		t.Errorf("errors len = %d, want >= 2: %+v", len(data.Errors), data.Errors)
	}
}

func TestImportRequiresRedactionConfirmed(t *testing.T) {
	h := NewImportHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/import/ucas", bytes.NewReader(marshalDoc(t, validImportDocument(false))))
	rec := httptest.NewRecorder()
	h.Import(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeBadRequest {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
	}
	if !strings.Contains(env.Message, "redaction_confirmed") {
		t.Errorf("message = %q, want redaction_confirmed hint", env.Message)
	}
}

func TestImportAllowsHighRiskDraftWithoutDatabase(t *testing.T) {
	doc := validImportDocument(true)
	doc.Nodes[0].Content = "我的 key 是 " + "sk-" + "1234567890abcdef1234567890"

	h := NewImportHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/import/ucas", bytes.NewReader(marshalDoc(t, doc)))
	rec := httptest.NewRecorder()
	h.Import(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500 (no DB configured)", rec.Code)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d (must not be 40002 at import stage)", env.Code, httpx.CodeInternal)
	}
	for _, forbidden := range []string{"1234567890abcdef1234567890"} {
		if strings.Contains(rec.Body.String(), forbidden) {
			t.Error("response echoed secret content")
		}
	}
}
