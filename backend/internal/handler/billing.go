package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/billing"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
)

const (
	maxBillingBodyBytes = 4 << 10
	maxLedgerQueryPage  = 10_000
)

// BillingService isolates billing handlers from concrete persistence for testing.
type BillingService interface {
	RedeemCode(ctx context.Context, userID, rawCode string) (creditsAdded int, balanceAfter int, err error)
	ListLedger(ctx context.Context, userID string, page int) (balance int, items []billing.LedgerEntry, err error)
}

type poolBillingService struct {
	pool *db.Pool
}

func (s poolBillingService) RedeemCode(ctx context.Context, userID, rawCode string) (int, int, error) {
	return billing.RedeemCode(ctx, s.pool, userID, rawCode)
}

func (s poolBillingService) ListLedger(ctx context.Context, userID string, page int) (int, []billing.LedgerEntry, error) {
	return billing.ListLedger(ctx, s.pool, userID, page)
}

type BillingHandler struct {
	svc BillingService
}

func NewBillingHandler(pool *db.Pool) *BillingHandler {
	return &BillingHandler{svc: poolBillingService{pool: pool}}
}

func NewBillingHandlerWithService(svc BillingService) *BillingHandler {
	return &BillingHandler{svc: svc}
}

type redeemRequest struct {
	Code string `json:"code"`
}

type redeemResponse struct {
	CreditsAdded  int `json:"credits_added"`
	CreditBalance int `json:"credit_balance"`
}

type ledgerResponse struct {
	Balance  int                   `json:"balance"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	Items    []billing.LedgerEntry `json:"items"`
}

// Redeem handles POST /api/v1/billing/redeem.
func (h *BillingHandler) Redeem(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}
	if h.svc == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxBillingBodyBytes)
	var req redeemRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}
	code := strings.TrimSpace(req.Code)
	if code == "" {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "redeem code is required")
		return
	}

	creditsAdded, balanceAfter, err := h.svc.RedeemCode(r.Context(), userID, code)
	if err != nil {
		writeBillingError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, redeemResponse{
		CreditsAdded:  creditsAdded,
		CreditBalance: balanceAfter,
	})
}

// Ledger handles GET /api/v1/billing/ledger?page=.
func (h *BillingHandler) Ledger(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}
	if h.svc == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	page := 1
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 {
			page = n
		}
	}
	if page > maxLedgerQueryPage {
		page = maxLedgerQueryPage
	}

	balance, items, err := h.svc.ListLedger(r.Context(), userID, page)
	if err != nil {
		writeBillingError(w, reqID, err)
		return
	}
	if items == nil {
		items = []billing.LedgerEntry{}
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, ledgerResponse{
		Balance:  balance,
		Page:     page,
		PageSize: billing.LedgerPageSize,
		Items:    items,
	})
}

func writeBillingError(w http.ResponseWriter, reqID string, err error) {
	switch {
	case errors.Is(err, billing.ErrInvalidCode):
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "redeem code must be 16 characters")
	case errors.Is(err, billing.ErrCodeNotFound):
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid redeem code")
	case errors.Is(err, billing.ErrCodeAlreadyUsed):
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "redeem code already used")
	case errors.Is(err, billing.ErrCodeExpired):
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "redeem code expired")
	case errors.Is(err, billing.ErrUserNotFound):
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
	case errors.Is(err, db.ErrNotConfigured):
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
	default:
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
	}
}
