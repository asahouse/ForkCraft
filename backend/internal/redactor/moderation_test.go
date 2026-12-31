package redactor

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestMockModerator(t *testing.T) {
	m := MockModerator{}
	allowed, reason, err := m.CheckText(context.Background(), "正常的公开作品内容")
	if err != nil || !allowed || reason != "" {
		t.Fatalf("MockModerator normal = (%v, %q, %v), want (true, \"\", nil)", allowed, reason, err)
	}
	blockedText := "prefix " + ModerationBlockTestMarker + " suffix"
	allowed, reason, err = m.CheckText(context.Background(), blockedText)
	if err != nil {
		t.Fatalf("MockModerator blocked err = %v, want nil", err)
	}
	if allowed {
		t.Fatal("MockModerator must block the test marker")
	}
	if reason != ReasonModerationMockBlocked {
		t.Errorf("reason = %q, want %q", reason, ReasonModerationMockBlocked)
	}
}

func TestUnconfiguredModeratorFailsClosed(t *testing.T) {
	m := UnconfiguredModerator{}
	allowed, reason, err := m.CheckText(context.Background(), "任何内容")
	if err != nil {
		t.Fatalf("err = %v, want nil", err)
	}
	if allowed {
		t.Fatal("UnconfiguredModerator must fail closed")
	}
	if reason != ReasonModerationUnavailable {
		t.Errorf("reason = %q, want %q", reason, ReasonModerationUnavailable)
	}
}

func TestNewModeratorSelection(t *testing.T) {
	if _, ok := NewModerator(true, "", "", "").(MockModerator); !ok {
		t.Error("mock=true must select MockModerator")
	}
	if _, ok := NewModerator(false, "", "", "").(UnconfiguredModerator); !ok {
		t.Error("missing credentials must select UnconfiguredModerator")
	}
	if _, ok := NewModerator(false, "ak", "", "").(UnconfiguredModerator); !ok {
		t.Error("missing secret must select UnconfiguredModerator")
	}
	if _, ok := NewModerator(false, "ak", "sk", "").(*AliyunModerator); !ok {
		t.Error("credentials present must select AliyunModerator")
	}

	t.Setenv("ALIYUN_ACCESS_KEY_ID", "")
	t.Setenv("ALIYUN_ACCESS_KEY_SECRET", "")
	if _, ok := NewModeratorFromEnv(false).(UnconfiguredModerator); !ok {
		t.Error("NewModeratorFromEnv without credentials must fail closed")
	}
	t.Setenv("ALIYUN_ACCESS_KEY_ID", "ak")
	t.Setenv("ALIYUN_ACCESS_KEY_SECRET", "sk")
	if _, ok := NewModeratorFromEnv(false).(*AliyunModerator); !ok {
		t.Error("NewModeratorFromEnv with credentials must select AliyunModerator")
	}
}

func TestAliyunModeratorAllowed(t *testing.T) {
	var gotAuth, gotAction, gotVersion, gotBody string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAction = r.Header.Get("X-Acs-Action")
		gotVersion = r.Header.Get("X-Acs-Version")
		raw, _ := io.ReadAll(r.Body)
		gotBody = string(raw)
		if r.Header.Get("X-Acs-Content-Sha256") != sha256Hex(raw) {
			t.Errorf("X-Acs-Content-Sha256 mismatch")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"Code":200,"Message":"OK","Data":{"RiskLevel":"none","Labels":""}}`))
	}))
	t.Cleanup(server.Close)

	m := NewAliyunModerator("test-ak", "test-sk", server.URL)
	allowed, reason, err := m.CheckText(context.Background(), "正常内容")
	if err != nil || !allowed || reason != "" {
		t.Fatalf("CheckText = (%v, %q, %v), want allowed", allowed, reason, err)
	}
	if !strings.HasPrefix(gotAuth, "ACS3-HMAC-SHA256 Credential=test-ak,SignedHeaders=") {
		t.Errorf("Authorization = %q, want ACS3-HMAC-SHA256 credential header", gotAuth)
	}
	if !strings.Contains(gotAuth, "Signature=") {
		t.Errorf("Authorization missing signature: %q", gotAuth)
	}
	if gotAction != aliyunModerationAction || gotVersion != aliyunModerationVersion {
		t.Errorf("action=%q version=%q", gotAction, gotVersion)
	}
	var body struct {
		Service           string `json:"Service"`
		ServiceParameters string `json:"ServiceParameters"`
	}
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("decode outbound body: %v", err)
	}
	if body.Service != aliyunModerationService || !strings.Contains(body.ServiceParameters, "正常内容") {
		t.Errorf("outbound body = %+v", body)
	}
}

func TestAliyunModeratorRejectedAndFailClosed(t *testing.T) {
	responses := []struct {
		name       string
		status     int
		body       string
		wantAllow  bool
		wantReason string
		wantErr    bool
	}{
		{name: "high risk", status: 200, body: `{"Code":200,"Data":{"RiskLevel":"high","Labels":"porn"}}`, wantAllow: false, wantReason: "aliyun_risk_high"},
		{name: "medium risk", status: 200, body: `{"Code":200,"Data":{"RiskLevel":"medium"}}`, wantAllow: false, wantReason: "aliyun_risk_medium"},
		{name: "missing risk", status: 200, body: `{"Code":200,"Data":{}}`, wantAllow: false, wantReason: ReasonModerationAPIError, wantErr: true},
		{name: "invalid json", status: 200, body: `not-json`, wantAllow: false, wantReason: ReasonModerationAPIError, wantErr: true},
		{name: "upstream 500", status: 500, body: `internal error`, wantAllow: false, wantReason: ReasonModerationAPIError, wantErr: true},
	}
	for _, tc := range responses {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			m := NewAliyunModerator("ak", "sk", server.URL)
			allowed, reason, err := m.CheckText(context.Background(), "待审内容")
			if allowed != tc.wantAllow {
				t.Errorf("allowed = %v, want %v", allowed, tc.wantAllow)
			}
			if reason != tc.wantReason {
				t.Errorf("reason = %q, want %q", reason, tc.wantReason)
			}
			if tc.wantErr && err == nil {
				t.Error("expected non-nil error (fail-closed)")
			}
		})
	}
}

func TestAliyunModeratorEmptyTextSkipsNetwork(t *testing.T) {
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()

	m := NewAliyunModerator("ak", "sk", server.URL)
	allowed, reason, err := m.CheckText(context.Background(), "   ")
	if err != nil || !allowed || reason != "" {
		t.Fatalf("empty text = (%v, %q, %v), want allowed", allowed, reason, err)
	}
	if atomic.LoadInt32(&calls) != 0 {
		t.Errorf("network calls = %d, want 0 for empty text", calls)
	}
}
