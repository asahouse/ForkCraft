package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"forkcraft/backend/internal/billing"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
)

type stubBillingService struct {
	redeemFn   func(ctx context.Context, userID, rawCode string) (int, int, error)
	ledgerFn   func(ctx context.Context, userID string, page int) (int, []billing.LedgerEntry, error)
	redeemCall int
	ledgerCall int
	lastUser   string
	lastCode   string
	lastPage   int
}

func (s *stubBillingService) RedeemCode(ctx context.Context, userID, rawCode string) (int, int, error) {
	s.redeemCall++
	s.lastUser = userID
	s.lastCode = rawCode
	if s.redeemFn == nil {
		return 0, 0, errors.New("redeemFn not configured")
	}
	return s.redeemFn(ctx, userID, rawCode)
}

func (s *stubBillingService) ListLedger(ctx context.Context, userID string, page int) (int, []billing.LedgerEntry, error) {
	s.ledgerCall++
	s.lastUser = userID
	s.lastPage = page
	if s.ledgerFn == nil {
		return 0, nil, errors.New("ledgerFn not configured")
	}
	return s.ledgerFn(ctx, userID, page)
}

func TestBillingRedeemUnauthorized(t *testing.T) {
	h := NewBillingHandlerWithService(&stubBillingService{})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/billing/redeem", strings.NewReader(`{"code":"ABCD1234EFGH5678"}`))
	rec := httptest.NewRecorder()
	h.Redeem(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeUnauthorized {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeUnauthorized)
	}
}

func TestBillingRedeemSuccess(t *testing.T) {
	svc := &stubBillingService{
		redeemFn: func(_ context.Context, userID, rawCode string) (int, int, error) {
			if userID == "" {
				t.Error("userID must not be empty")
			}
			return 500, 700, nil
		},
	}
	h := NewBillingHandlerWithService(svc)
	req := newAuthedRequest(http.MethodPost, "/api/v1/billing/redeem", strings.NewReader(`{"code":"  ABCD1234EFGH5678  "}`))
	rec := httptest.NewRecorder()
	h.Redeem(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	if svc.redeemCall != 1 {
		t.Errorf("RedeemCode calls = %d, want 1", svc.redeemCall)
	}
	if svc.lastCode != "ABCD1234EFGH5678" {
		t.Errorf("service received code = %q, want trimmed code", svc.lastCode)
	}
	var data struct {
		CreditsAdded  int `json:"credits_added"`
		CreditBalance int `json:"credit_balance"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.CreditsAdded != 500 || data.CreditBalance != 700 {
		t.Errorf("data = %+v, want credits_added=500 credit_balance=700", data)
	}
}

func TestBillingRedeemValidation(t *testing.T) {
	svc := &stubBillingService{
		redeemFn: func(context.Context, string, string) (int, int, error) {
			t.Error("service must not be called for invalid requests")
			return 0, 0, nil
		},
	}
	h := NewBillingHandlerWithService(svc)

	cases := []struct {
		name string
		body string
	}{
		{name: "invalid json", body: "{bad"},
		{name: "empty code", body: `{"code":"   "}`},
		{name: "missing code", body: `{}`},
		{name: "too large", body: `{"code":"` + strings.Repeat("A", 8<<10) + `"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := newAuthedRequest(http.MethodPost, "/api/v1/billing/redeem", strings.NewReader(tc.body))
			rec := httptest.NewRecorder()
			h.Redeem(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", rec.Code)
			}
			if env := decodeEnvelope(t, rec); env.Code != httpx.CodeBadRequest {
				t.Errorf("code = %d, want %d", env.Code, httpx.CodeBadRequest)
			}
		})
	}
	if svc.redeemCall != 0 {
		t.Errorf("service calls = %d, want 0", svc.redeemCall)
	}
}

func TestBillingRedeemErrorMapping(t *testing.T) {
	rawCode := "ABCD1234EFGH5678"
	cases := []struct {
		name        string
		err         error
		wantStatus  int
		wantCode    int
		wantMessage string
	}{
		{name: "invalid code", err: billing.ErrInvalidCode, wantStatus: http.StatusBadRequest, wantCode: httpx.CodeBadRequest, wantMessage: "redeem code must be 16 characters"},
		{name: "not found", err: billing.ErrCodeNotFound, wantStatus: http.StatusBadRequest, wantCode: httpx.CodeBadRequest, wantMessage: "invalid redeem code"},
		{name: "already used", err: billing.ErrCodeAlreadyUsed, wantStatus: http.StatusBadRequest, wantCode: httpx.CodeBadRequest, wantMessage: "redeem code already used"},
		{name: "expired", err: billing.ErrCodeExpired, wantStatus: http.StatusBadRequest, wantCode: httpx.CodeBadRequest, wantMessage: "redeem code expired"},
		{name: "user missing", err: billing.ErrUserNotFound, wantStatus: http.StatusNotFound, wantCode: httpx.CodeNotFound},
		{name: "db not configured", err: db.ErrNotConfigured, wantStatus: http.StatusInternalServerError, wantCode: httpx.CodeInternal},
		{name: "unexpected", err: errors.New("boom"), wantStatus: http.StatusInternalServerError, wantCode: httpx.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewBillingHandlerWithService(&stubBillingService{
				redeemFn: func(context.Context, string, string) (int, int, error) {
					return 0, 0, tc.err
				},
			})
			req := newAuthedRequest(http.MethodPost, "/api/v1/billing/redeem", strings.NewReader(`{"code":"`+rawCode+`"}`))
			rec := httptest.NewRecorder()
			h.Redeem(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			env := decodeEnvelope(t, rec)
			if env.Code != tc.wantCode {
				t.Errorf("code = %d, want %d", env.Code, tc.wantCode)
			}
			if tc.wantMessage != "" && env.Message != tc.wantMessage {
				t.Errorf("message = %q, want %q", env.Message, tc.wantMessage)
			}
			if strings.Contains(rec.Body.String(), rawCode) {
				t.Errorf("response leaked the raw redeem code: %s", rec.Body.String())
			}
		})
	}
}

func TestBillingRedeemNoDatabase(t *testing.T) {
	h := NewBillingHandler(nil)
	req := newAuthedRequest(http.MethodPost, "/api/v1/billing/redeem", strings.NewReader(`{"code":"ABCD1234EFGH5678"}`))
	rec := httptest.NewRecorder()
	h.Redeem(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
	}
}

func TestBillingLedgerUnauthorized(t *testing.T) {
	h := NewBillingHandlerWithService(&stubBillingService{})
	req := httptest.NewRequest(http.MethodGet, "/api/v1/billing/ledger", nil)
	rec := httptest.NewRecorder()
	h.Ledger(rec, req)

	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeUnauthorized {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeUnauthorized)
	}
}

func TestBillingLedgerSuccess(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	svc := &stubBillingService{
		ledgerFn: func(_ context.Context, _ string, page int) (int, []billing.LedgerEntry, error) {
			return 700, []billing.LedgerEntry{
				{
					ID:           "led-1",
					UserID:       "11111111-1111-4111-8111-111111111111",
					Delta:        500,
					BalanceAfter: 700,
					Reason:       billing.ReasonRedeemCode,
					RefID:        "hash",
					CreatedAt:    now,
				},
			}, nil
		},
	}
	h := NewBillingHandlerWithService(svc)
	req := newAuthedRequest(http.MethodGet, "/api/v1/billing/ledger?page=2", nil)
	rec := httptest.NewRecorder()
	h.Ledger(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200, body=%s", rec.Code, rec.Body.String())
	}
	if svc.lastPage != 2 {
		t.Errorf("page passed to service = %d, want 2", svc.lastPage)
	}
	env := decodeEnvelope(t, rec)
	if env.Code != httpx.CodeOK {
		t.Fatalf("code = %d, want 0", env.Code)
	}
	var data struct {
		Balance  int                   `json:"balance"`
		Page     int                   `json:"page"`
		PageSize int                   `json:"page_size"`
		Items    []billing.LedgerEntry `json:"items"`
	}
	if err := json.Unmarshal(env.Data, &data); err != nil {
		t.Fatalf("decode data: %v", err)
	}
	if data.Balance != 700 || data.Page != 2 || data.PageSize != billing.LedgerPageSize {
		t.Errorf("data header = %+v", data)
	}
	if len(data.Items) != 1 {
		t.Fatalf("items len = %d, want 1", len(data.Items))
	}
	item := data.Items[0]
	if item.Delta != 500 || item.BalanceAfter != 700 || item.Reason != billing.ReasonRedeemCode {
		t.Errorf("item = %+v", item)
	}
	if !strings.Contains(rec.Body.String(), `"balance_after":700`) || !strings.Contains(rec.Body.String(), `"reason":"redeem_code"`) {
		t.Errorf("response body missing snake_case fields: %s", rec.Body.String())
	}
}

func TestBillingLedgerPageFallbackAndEmptyItems(t *testing.T) {
	cases := []struct {
		query    string
		wantPage int
	}{
		{query: "", wantPage: 1},
		{query: "?page=abc", wantPage: 1},
		{query: "?page=0", wantPage: 1},
		{query: "?page=-3", wantPage: 1},
		{query: "?page=3", wantPage: 3},
		{query: "?page=999999999", wantPage: maxLedgerQueryPage},
	}
	for _, tc := range cases {
		t.Run(tc.query, func(t *testing.T) {
			svc := &stubBillingService{
				ledgerFn: func(context.Context, string, int) (int, []billing.LedgerEntry, error) {
					return 10, nil, nil
				},
			}
			h := NewBillingHandlerWithService(svc)
			req := newAuthedRequest(http.MethodGet, "/api/v1/billing/ledger"+tc.query, nil)
			rec := httptest.NewRecorder()
			h.Ledger(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rec.Code)
			}
			if svc.lastPage != tc.wantPage {
				t.Errorf("page = %d, want %d", svc.lastPage, tc.wantPage)
			}
			if !strings.Contains(rec.Body.String(), `"items":[]`) {
				t.Errorf("nil items must serialize as []: %s", rec.Body.String())
			}
		})
	}
}

func TestBillingLedgerErrorMapping(t *testing.T) {
	cases := []struct {
		name       string
		err        error
		wantStatus int
		wantCode   int
	}{
		{name: "user missing", err: billing.ErrUserNotFound, wantStatus: http.StatusNotFound, wantCode: httpx.CodeNotFound},
		{name: "db not configured", err: db.ErrNotConfigured, wantStatus: http.StatusInternalServerError, wantCode: httpx.CodeInternal},
		{name: "unexpected", err: errors.New("boom"), wantStatus: http.StatusInternalServerError, wantCode: httpx.CodeInternal},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := NewBillingHandlerWithService(&stubBillingService{
				ledgerFn: func(context.Context, string, int) (int, []billing.LedgerEntry, error) {
					return 0, nil, tc.err
				},
			})
			req := newAuthedRequest(http.MethodGet, "/api/v1/billing/ledger", nil)
			rec := httptest.NewRecorder()
			h.Ledger(rec, req)

			if rec.Code != tc.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if env := decodeEnvelope(t, rec); env.Code != tc.wantCode {
				t.Errorf("code = %d, want %d", env.Code, tc.wantCode)
			}
		})
	}
}

func TestBillingLedgerNoDatabase(t *testing.T) {
	h := NewBillingHandler(nil)
	req := newAuthedRequest(http.MethodGet, "/api/v1/billing/ledger", nil)
	rec := httptest.NewRecorder()
	h.Ledger(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if env := decodeEnvelope(t, rec); env.Code != httpx.CodeInternal {
		t.Errorf("code = %d, want %d", env.Code, httpx.CodeInternal)
	}
}
