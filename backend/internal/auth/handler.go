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

func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())

	var req registerRequest
	if err := decodeBody(w, r, &req); err != nil {
		httpx.WriteError(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID)
		return
	}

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
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "email already registered")
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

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

	if !h.issueCookie(w, user.ID, reqID) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, user)
}

func (h *Handler) Login(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())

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

	if !h.issueCookie(w, user.ID, reqID) {
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, user)
}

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
			ClearTokenCookie(w, h.cfg.IsProduction())
			httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, user)
}

func (h *Handler) Logout(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ClearTokenCookie(w, h.cfg.IsProduction())
	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]bool{"logged_out": true})
}

func (h *Handler) issueCookie(w http.ResponseWriter, userID, reqID string) bool {
	token, err := Sign(h.secret, userID, DefaultTokenTTL, time.Now())
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return false
	}
	SetTokenCookie(w, token, int(DefaultTokenTTL.Seconds()), h.cfg.IsProduction())
	return true
}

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
