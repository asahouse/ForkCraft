// 模块职责：账号体系 REST handler——注册（含邀请码校验与注册赠分）、登录、
// 当前用户（Me）、会话探测（Session）、登出；密码用 bcrypt，会话凭证为 HS256 JWT。
// 调用链路：cmd/api/main.go 注册路由 → 本文件各 handler → db.Pool（pgx）读写
// users / credit_ledger；JWT 签发与验签在 jwt.go，cookie 写入/清除在 middleware.go。
// 关键不变量 / 安全边界：密码只存 bcrypt 哈希，明文不落库不落日志；
// 建用户与注册赠分流水必须同事务提交（余额与账本原子一致）；JWT 仅经 HttpOnly cookie 传递；
// BYOK 密钥与本模块完全无关——它们只经请求头瞬态流向 LLM 网关，此处不存储、不记录。

package auth

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/crypto/bcrypt"

	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
)

// maxPasswordBytes=72 的由来：bcrypt 只取输入前 72 字节，超长部分被静默截断；
// 显式拒绝而非默默截断，避免用户误以为超长密码的全部熵都参与了哈希。
const (
	signupBonusCredits = 200
	maxAuthBodyBytes   = 16 << 10
	minPasswordRunes   = 8
	maxPasswordBytes   = 72 // bcrypt input limit
	maxNicknameRunes   = 64
)

var emailPattern = regexp.MustCompile(`^[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}$`)

type Handler struct {
	pool   *db.Pool
	cfg    config.Config
	secret []byte
}

func NewHandler(pool *db.Pool, cfg config.Config) *Handler {
	return &Handler{
		pool:   pool,
		cfg:    cfg,
		secret: []byte(cfg.JWTSecret),
	}
}

type registerRequest struct {
	Email      string `json:"email"`
	Password   string `json:"password"`
	Nickname   string `json:"nickname"`
	InviteCode string `json:"invite_code"`
}

type loginRequest struct {
	Email    string `json:"email"`
	Password string `json:"password"`
}

type authUser struct {
	ID            string `json:"id"`
	Email         string `json:"email"`
	Nickname      string `json:"nickname"`
	CreditBalance int    `json:"credit_balance"`
}

// Register 处理 POST /api/v1/auth/register：邀请码准入的注册 + 一次性赠分。
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())

	// 步骤 1：限长解析请求体（16KB 上限，防超大 payload 耗尽内存）。
	var req registerRequest
	if err := decodeBody(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID)
		return
	}

	// 步骤 2：字段校验。邮箱统一小写归一化（与 DB 唯一索引口径一致）；
	// 密码长度按 rune 计下限、按 byte 计上限（bcrypt 72 字节限制）。
	email := normalizeEmail(req.Email)
	if len(email) > 255 || !emailPattern.MatchString(email) {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid email format")
		return
	}
	if utf8.RuneCountInString(req.Password) < minPasswordRunes {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "password must be at least 8 characters")
		return
	}
	if len(req.Password) > maxPasswordBytes {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "password is too long")
		return
	}

	inviteCode := strings.TrimSpace(req.InviteCode)
	if !h.cfg.ValidInviteCode(inviteCode) {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid invite code")
		return
	}

	nickname := strings.TrimSpace(req.Nickname)
	if nickname == "" {
		nickname = defaultNickname(email)
	}
	if utf8.RuneCountInString(nickname) > maxNicknameRunes {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "nickname must be at most 64 characters")
		return
	}

	// 步骤 3：bcrypt 哈希。刻意放在开事务之前——哈希是百毫秒级 CPU 操作，
	// 不应占用数据库事务与连接的存活时间。
	hash, err := bcrypt.GenerateFromPassword([]byte(req.Password), bcrypt.DefaultCost)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	rawPool := h.pool.Raw()
	if rawPool == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	// 步骤 4：同一事务内插入用户（初始余额=注册赠分）并写 credit_ledger 流水，
	// 保证余额与账本原子一致；defer Rollback 兜底任何中途失败（Commit 后 Rollback 为空操作）。
	ctx := r.Context()
	tx, err := rawPool.Begin(ctx)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var user authUser
	err = tx.QueryRow(ctx,
		`INSERT INTO users (email, nickname, password_hash, credit_balance, invite_code_used)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id::text, COALESCE(email, ''), nickname, credit_balance`,
		email, nickname, string(hash), signupBonusCredits, inviteCode,
	).Scan(&user.ID, &user.Email, &user.Nickname, &user.CreditBalance)
	if err != nil {
		// 邮箱重复靠 DB 唯一索引（23505）裁决而非"先查后插"：并发注册同一邮箱时
		// 预检查存在竞态，唯一约束才是权威判定。
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "email already registered")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	// 赠分流水与用户插入同事务：balance_after 直接取自 RETURNING 的余额，账本可完整对账。
	if _, err := tx.Exec(ctx,
		`INSERT INTO credit_ledger (user_id, delta, balance_after, reason, ref_id)
		 VALUES ($1::uuid, $2, $3, 'signup_bonus', $4)`,
		user.ID, signupBonusCredits, user.CreditBalance, inviteCode,
	); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	if err := tx.Commit(ctx); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	// 步骤 5：事务提交成功后才签发 JWT cookie（注册即登录），返回用户信息。
	if !h.issueCookie(w, user.ID, reqID) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, user)
}

// Login 处理 POST /api/v1/auth/login：邮箱 + bcrypt 密码校验，成功即签发会话 cookie。
func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())

	// 步骤 1：限长解析并做最基本的非空校验。
	var req loginRequest
	if err := decodeBody(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID)
		return
	}

	email := normalizeEmail(req.Email)
	if email == "" || req.Password == "" {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "email and password are required")
		return
	}

	rawPool := h.pool.Raw()
	if rawPool == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	// 步骤 2：查用户并比对 bcrypt。"邮箱不存在"与"密码错误"返回同一文案，
	// 不泄漏邮箱是否已注册（防账号枚举）；password_hash 为空的历史行一律拒绝登录。
	var (
		user         authUser
		passwordHash string
	)
	ctx := r.Context()
	err := rawPool.QueryRow(ctx,
		`SELECT id::text, COALESCE(email, ''), nickname, credit_balance, COALESCE(password_hash, '')
		 FROM users WHERE email = $1`,
		email,
	).Scan(&user.ID, &user.Email, &user.Nickname, &user.CreditBalance, &passwordHash)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.WriteErrorWithMessage(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID, "invalid email or password")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}
	if passwordHash == "" || bcrypt.CompareHashAndPassword([]byte(passwordHash), []byte(req.Password)) != nil {
		httpx.WriteErrorWithMessage(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID, "invalid email or password")
		return
	}

	// 步骤 3：签发 JWT cookie 并返回用户信息。
	if !h.issueCookie(w, user.ID, reqID) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, user)
}

// Me 处理 GET /api/v1/auth/me：严格登录态接口（路由被 requireAuth 包裹，游客必得 401）。
// 与 Session 的分工见 Session 的注释——本接口保持 401 语义不变，是既有安全契约。
func (h *Handler) Me(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	userID, ok := UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	rawPool := h.pool.Raw()
	if rawPool == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	var user authUser
	err := rawPool.QueryRow(r.Context(),
		`SELECT id::text, COALESCE(email, ''), nickname, credit_balance
		 FROM users WHERE id = $1::uuid`,
		userID,
	).Scan(&user.ID, &user.Email, &user.Nickname, &user.CreditBalance)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			// JWT 仍在有效期但用户已被删除：主动清 cookie，终止"僵尸登录态"。
			ClearTokenCookie(w, h.cfg.IsProduction())
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, user)
}

// Session 处理 GET /api/v1/auth/session：可选鉴权的会话探测接口。
// 为什么在 /auth/me 之外还需要 /auth/session：
// 游客（未登录）打开公开页面时，前端需要探测登录态来决定展示工作台入口还是登录按钮。
// 若直接调用 /auth/me，游客每次都会收到 401，在浏览器控制台/网络面板产生大量红色报错噪音。
// /auth/session 对“未登录/凭证失效”一律返回 200 + {authenticated:false, user:null}，
// 消除这种噪音；而 /auth/me 保持严格 requireAuth（401）语义不变，既有安全契约不受影响。
func (h *Handler) Session(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	writeGuest := func() {
		httpx.WriteJSON(w, http.StatusOK, reqID, map[string]any{"authenticated": false, "user": nil})
	}

	// 步骤 1：无 cookie 即游客，直接 200。
	cookie, err := r.Cookie(CookieName)
	if err != nil || cookie.Value == "" {
		writeGuest()
		return
	}

	// 步骤 2：验签 + 过期 + sub 格式校验；凭证失效顺手清 cookie 并按游客处理（而非 401）。
	claims, err := Parse(h.secret, cookie.Value, time.Now())
	if err != nil || !isUUID(claims.Sub) {
		ClearTokenCookie(w, h.cfg.IsProduction())
		writeGuest()
		return
	}

	// 步骤 3：回查 DB 取最新余额/昵称。注意基础设施故障（池未配置/查询失败）仍返回 500，
	// 不伪装成游客——前端需要区分"未登录"与"服务异常"两种状态。
	rawPool := h.pool.Raw()
	if rawPool == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	var user authUser
	err = rawPool.QueryRow(r.Context(),
		`SELECT id::text, COALESCE(email, ''), nickname, credit_balance
		 FROM users WHERE id = $1::uuid`,
		claims.Sub,
	).Scan(&user.ID, &user.Email, &user.Nickname, &user.CreditBalance)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			ClearTokenCookie(w, h.cfg.IsProduction())
			writeGuest()
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]any{"authenticated": true, "user": user})
}

// Logout 处理 POST /api/v1/auth/logout：JWT 无状态、服务端无会话表，
// 登出即清除浏览器 cookie；令牌本体在 exp 前理论上仍有效，靠短 TTL 与 HttpOnly 控制风险。
func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ClearTokenCookie(w, h.cfg.IsProduction())
	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]bool{"logged_out": true})
}

// issueCookie 签发 JWT 并写 cookie；cookie MaxAge 与令牌 TTL 取同一值，
// 保证浏览器侧与服务侧同时过期，不出现"cookie 还在但 token 已过期"的错位。
func (h *Handler) issueCookie(w http.ResponseWriter, userID, reqID string) bool {
	token, err := Sign(h.secret, userID, DefaultTokenTTL, time.Now())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return false
	}
	SetTokenCookie(w, token, int(DefaultTokenTTL.Seconds()), h.cfg.IsProduction())
	return true
}

// decodeBody 用 MaxBytesReader 硬性限制请求体大小：认证接口只需几百字节，
// 16KB 上限防止恶意超大 body 消耗内存/带宽。
func decodeBody(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxAuthBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

func normalizeEmail(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

func defaultNickname(email string) string {
	if idx := strings.IndexByte(email, '@'); idx > 0 {
		name := email[:idx]
		if utf8.RuneCountInString(name) > maxNicknameRunes {
			name = string([]rune(name)[:maxNicknameRunes])
		}
		return name
	}
	return "user"
}
