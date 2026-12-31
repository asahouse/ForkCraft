package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"forkcraft/backend/internal/sandbox"
)

const (
	testSecret   = "sandbox-main-test-secret-0123456789"
	testArtID    = "33333333-3333-4333-8333-333333333333"
	testFrameAnc = "http://localhost:3000"
)

type fakeLoader struct {
	records map[string]*ArtifactRecord
}

func (f *fakeLoader) LoadArtifact(_ context.Context, artifactID string) (*ArtifactRecord, error) {
	rec, ok := f.records[artifactID]
	if !ok {
		return nil, ErrArtifactNotFound
	}
	return rec, nil
}

func newTestRender(loader ArtifactLoader) *RenderHandler {
	return NewRenderHandler(loader, testSecret, testFrameAnc)
}

func doRender(h *RenderHandler, artifactID, rawQuery string) *httptest.ResponseRecorder {
	target := "/render/" + artifactID
	if rawQuery != "" {
		target += "?" + rawQuery
	}
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.SetPathValue("artifact_id", artifactID)
	rec := httptest.NewRecorder()
	h.Render(rec, req)
	return rec
}

func assertSecurityHeaders(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if got := rec.Header().Get("Content-Type"); got != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q, want text/html; charset=utf-8", got)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
	csp := rec.Header().Get("Content-Security-Policy")
	for _, want := range []string{
		"default-src 'none'",
		"connect-src 'none'",
		"form-action 'none'",
		"frame-ancestors " + testFrameAnc,
	} {
		if !strings.Contains(csp, want) {
			t.Errorf("CSP missing %q: %s", want, csp)
		}
	}
}

func signedQuery(artifactID string, ttl time.Duration) string {
	token, exp := sandbox.SignArtifactToken(testSecret, artifactID, ttl)
	q := url.Values{}
	q.Set("t", token)
	q.Set("exp", itoa(exp))
	return q.Encode()
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	neg := v < 0
	if neg {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func TestRenderInvalidUUIDReturns400(t *testing.T) {
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{}})
	rec := doRender(h, "not-a-uuid", "")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	assertSecurityHeaders(t, rec)
}

func TestRenderPublicCheckedAllowsUnsigned(t *testing.T) {
	code := "<!DOCTYPE html><html><body>hello public</body></html>"
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "public",
			SafetyChecked: true,
			ArtifactType:  "html",
			SourceCode:    code,
		},
	}})
	rec := doRender(h, testArtID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	if rec.Body.String() != code {
		t.Errorf("body = %q, want raw html", rec.Body.String())
	}
}

func TestRenderPrivateNoTokenReturns403(t *testing.T) {
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "private",
			SafetyChecked: true,
			ArtifactType:  "html",
			SourceCode:    "<p>secret draft</p>",
		},
	}})
	rec := doRender(h, testArtID, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	if strings.Contains(rec.Body.String(), "secret draft") {
		t.Error("forbidden response leaked artifact content")
	}
}

func TestRenderPrivateValidTokenAllows(t *testing.T) {
	code := "<!DOCTYPE html><html><body>private ok</body></html>"
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "private",
			SafetyChecked: false,
			ArtifactType:  "html",
			SourceCode:    code,
		},
	}})
	rec := doRender(h, testArtID, signedQuery(testArtID, time.Hour))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	if rec.Body.String() != code {
		t.Errorf("body = %q, want raw html", rec.Body.String())
	}
}

func TestRenderPrivateExpiredTokenReturns403(t *testing.T) {
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "private",
			SafetyChecked: true,
			ArtifactType:  "html",
			SourceCode:    "<p>draft</p>",
		},
	}})
	rec := doRender(h, testArtID, signedQuery(testArtID, -time.Minute))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
	assertSecurityHeaders(t, rec)
}

func TestRenderPublicUncheckedRequiresToken(t *testing.T) {
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "public",
			SafetyChecked: false,
			ArtifactType:  "html",
			SourceCode:    "<p>unchecked</p>",
		},
	}})

	rec := doRender(h, testArtID, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("unsigned status = %d, want 403", rec.Code)
	}
	rec = doRender(h, testArtID, signedQuery(testArtID, time.Hour))
	if rec.Code != http.StatusOK {
		t.Fatalf("signed status = %d, want 200", rec.Code)
	}
}

func TestRenderWrongSecretTokenReturns403(t *testing.T) {
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "private",
			SafetyChecked: true,
			ArtifactType:  "html",
			SourceCode:    "<p>draft</p>",
		},
	}})
	token, exp := sandbox.SignArtifactToken("other-secret", testArtID, time.Hour)
	q := url.Values{}
	q.Set("t", token)
	q.Set("exp", itoa(exp))
	rec := doRender(h, testArtID, q.Encode())
	if rec.Code != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", rec.Code)
	}
}

func TestRenderSVGWrapsCenteredHTML(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><circle cx="5" cy="5" r="4"/></svg>`
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{
		testArtID: {
			ID:            testArtID,
			Visibility:    "public",
			SafetyChecked: true,
			ArtifactType:  "svg",
			SourceCode:    svg,
		},
	}})
	rec := doRender(h, testArtID, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	assertSecurityHeaders(t, rec)
	body := rec.Body.String()
	if !strings.Contains(body, "<!DOCTYPE html>") || !strings.Contains(body, svg) {
		t.Errorf("svg wrapper missing expected content: %s", body)
	}
	if !strings.Contains(body, "display: flex") {
		t.Error("svg wrapper should center content with flex")
	}
}

func TestRenderNotFoundReturns404(t *testing.T) {
	h := newTestRender(&fakeLoader{records: map[string]*ArtifactRecord{}})
	rec := doRender(h, testArtID, "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	assertSecurityHeaders(t, rec)
}

func TestHealthUnconfiguredDB(t *testing.T) {
	mux := newMux(&fakeLoader{records: map[string]*ArtifactRecord{}}, testSecret, testFrameAnc, nil)
	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var payload map[string]string
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if payload["status"] != "ok" {
		t.Errorf("status = %q, want ok", payload["status"])
	}
	if payload["db"] != "unconfigured" {
		t.Errorf("db = %q, want unconfigured", payload["db"])
	}
}
