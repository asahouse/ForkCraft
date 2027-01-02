// 模块职责：积分账务 HTTP 层——卡密兑换（POST /api/v1/billing/redeem）与流水分页查询
// （GET /api/v1/billing/ledger）。只做鉴权、参数校验与错误→HTTP 语义映射，
// 资金逻辑全部下沉 internal/billing（架构红线：核心账务必须在 Go 后端且原子）。
// 调用链路：Nginx /api/* 直连 go-api → 鉴权中间件向 ctx 注入 user_id / request_id →
// 本文件 Redeem / Ledger → BillingService（生产实现为 poolBillingService）→
// billing.RedeemCode / billing.ListLedger → PostgreSQL（事务 + FOR UPDATE 行锁）。
// 关键不变量 / 安全边界：
//   - 未登录一律 401；兑换请求体限 4KB，防恶意大包耗尽资源。
//   - 响应走 httpx 统一信封 {code,message,request_id,data}；余额/流水均为整数积分（100 积分 = ¥1.00）。
//   - 错误映射不泄露内部细节：可预期业务失败给 400/404 语义提示，未知错误统一 500。
//   - BillingService 接口隔离持久化，便于测试注入 fake，不改变生产资金路径。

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
	// 步骤 1：取 request_id 与鉴权中间件注入的 user_id；未登录 401，服务未装配则 500。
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

	// 步骤 2：限流 body（4KB）→ 解析 JSON → 卡密去空白后非空校验；格式合法性由 billing 层判定。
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

	// 步骤 3：进入 billing 原子事务（锁行 → 核销卡密 → 加积分 → 写流水），
	// 业务错误经 writeBillingError 映射为对应 HTTP 状态码。
	creditsAdded, balanceAfter, err := h.svc.RedeemCode(r.Context(), userID, code)
	if err != nil {
		writeBillingError(w, reqID, err)
		return
	}
	// 步骤 4：返回本次充值额与最新余额（整数积分），前端据此刷新余额展示。
	httpx.WriteJSON(w, http.StatusOK, reqID, redeemResponse{
		CreditsAdded:  creditsAdded,
		CreditBalance: balanceAfter,
	})
}

// Ledger handles GET /api/v1/billing/ledger?page=.
func (h *BillingHandler) Ledger(w http.ResponseWriter, r *http.Request) {
	// 步骤 1：鉴权取 user_id；流水严格按当前用户过滤，不存在跨用户查询入口。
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

	// 步骤 2：页码容错——非法/缺省回落为 1，并钳制上限，防止恶意深分页拖垮数据库。
	page := 1
	if raw := strings.TrimSpace(r.URL.Query().Get("page")); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 {
			page = n
		}
	}
	if page > maxLedgerQueryPage {
		page = maxLedgerQueryPage
	}

	// 步骤 3：只读查询（无需行锁）：当前余额 + 按时间倒序的一页流水。
	balance, items, err := h.svc.ListLedger(r.Context(), userID, page)
	if err != nil {
		writeBillingError(w, reqID, err)
		return
	}
	// 步骤 4：nil 切片归一为空数组，保证 JSON 输出 items:[] 而非 null，前端免判空。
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

// writeBillingError 把 billing 层业务错误映射为 HTTP 语义：卡密类错误统一 400（前端按 message
// 区分不存在/已用/过期），用户不存在 404；DB 未配置与未知错误一律 500，不向客户端泄露内部细节。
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
