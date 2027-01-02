package auth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/httpx"
)

const sessionTestSecret = "session-probe-test-secret-0123456789"

func newSessionTestHandler() *Handler {
	return NewHandler(nil, config.Config{JWTSecret: sessionTestSecret, AppEnv: config.EnvDevelopment})
}

func decodeSessionEnvelope(t *testing.T, rec *httptest.ResponseRecorder) (int, map[string]any) {
	t.Helper()
	var env struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode envelope: %v (body=%s)", err, rec.Body.String())
	}
	var data map[string]any
	if len(env.Data) > 0 {
		if err := json.Unmarshal(env.Data, &data); err != nil {
			t.Fatalf("decode data: %v", err)
		}
	}
	return env.Code, data
}

func assertGuestSession(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (guest probe must never 401), body=%s", rec.Code, rec.Body.String())
	}
	code, data := decodeSessionEnvelope(t, rec)
	if code != httpx.CodeOK {
		t.Errorf("code = %d, want %d", code, httpx.CodeOK)
	}
	if data["authenticated"] != false {
		t.Errorf("authenticated = %v, want false", data["authenticated"])
	}
	if user, exists := data["user"]; !exists || user != nil {
		t.Errorf("user = %v (exists=%v), want explicit null", user, exists)
	}
}

func TestSessionNoCookieReturns200Guest(t *testing.T) {
	h := newSessionTestHandler()
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	rec := httptest.NewRecorder()
	h.Session(rec, req)
	assertGuestSession(t, rec)
}

func TestSessionInvalidCookieReturns200GuestAndClearsCookie(t *testing.T) {
	for _, bad := range []string{"garbage", "a.b.c", ""} {
		h := newSessionTestHandler()
		req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
		req.AddCookie(&http.Cookie{Name: CookieName, Value: bad})
		rec := httptest.NewRecorder()
		h.Session(rec, req)
		assertGuestSession(t, rec)

		if bad != "" {
			cleared := false
			for _, c := range rec.Result().Cookies() {
				if c.Name == CookieName && c.Value == "" && c.MaxAge < 0 {
					cleared = true
				}
			}
			if !cleared {
				t.Errorf("invalid cookie %q: expected fc_token clearing Set-Cookie, got %v", bad, rec.Result().Cookies())
			}
		}
	}
}

func TestSessionExpiredTokenReturns200Guest(t *testing.T) {
	h := newSessionTestHandler()
	token, err := Sign([]byte(sessionTestSecret), testUserID, time.Hour, time.Now().Add(-2*time.Hour))
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()
	h.Session(rec, req)
	assertGuestSession(t, rec)
}

func TestSessionNonUUIDSubjectReturns200Guest(t *testing.T) {
	h := newSessionTestHandler()
	token, err := Sign([]byte(sessionTestSecret), "not-a-uuid", time.Hour, time.Now())
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()
	h.Session(rec, req)
	assertGuestSession(t, rec)
}

func TestSessionWrongSecretReturns200Guest(t *testing.T) {
	h := newSessionTestHandler()
	token, err := Sign([]byte("another-secret-entirely"), testUserID, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()
	h.Session(rec, req)
	assertGuestSession(t, rec)
}

// A structurally valid token reaches the user lookup; without a database the
// handler must surface 500 rather than silently claiming "guest".
func TestSessionValidTokenNoDatabaseReturnsInternal(t *testing.T) {
	h := newSessionTestHandler()
	token, err := Sign([]byte(sessionTestSecret), testUserID, time.Hour, time.Now())
	if err != nil {
		t.Fatalf("Sign: %v", err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/auth/session", nil)
	req.AddCookie(&http.Cookie{Name: CookieName, Value: token})
	rec := httptest.NewRecorder()
	h.Session(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500, body=%s", rec.Code, rec.Body.String())
	}
	code, _ := decodeSessionEnvelope(t, rec)
	if code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", code, httpx.CodeInternal)
	}
}
