// 模块职责：项目收藏——切换收藏状态（Toggle）、查询收藏状态与总数（Status，可匿名）、我的收藏列表（List）。
// 调用链路：cmd/api/main.go 路由 POST /api/v1/projects/{id}/favorite、GET /api/v1/favorites（requireAuth）
// 及 GET /api/v1/projects/{id}/favorite（无中间件，handler 内可选认证）→ FavoritesHandler
// → internal/repo.ToggleFavorite / GetFavoriteStatus / ListUserFavorites。
// 关键不变量 / 安全边界：
//   - Toggle 是“翻转”而非幂等置位：repo 在单事务内先 DELETE，未删到行再 INSERT（ON CONFLICT DO NOTHING），
//     重复调用会交替收藏/取消；并发双击由事务+唯一约束兜底，不会产生重复行。若需幂等“确保已收藏”，
//     客户端应先查 Status 再决定是否 Toggle。
//   - 所有权/可见性规则在 repo SQL 强制：Toggle 仅允许对 public 或本人项目操作；List 只返回
//     public 或本人的收藏项（他人项目转私有后自动从列表隐去）；userID 一律来自认证上下文或已验签 JWT。
//   - Status 对游客开放：Cookie 缺失/验签失败静默按匿名处理（favorited=false，仍返回总数），绝不 401。
package handler

import (
	"net/http"
	"strings"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
)

type FavoritesHandler struct {
	pool      *db.Pool
	jwtSecret []byte
}

func NewFavoritesHandler(pool *db.Pool, jwtSecret []byte) *FavoritesHandler {
	return &FavoritesHandler{pool: pool, jwtSecret: jwtSecret}
}

type favoriteStatusResponse struct {
	Favorited bool `json:"favorited"`
	Count     int  `json:"count"`
}

// Toggle handles POST /api/v1/projects/{id}/favorite.
func (h *FavoritesHandler) Toggle(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	// 步骤 1：认证（requireAuth 已注入）+ 项目 ID 形状校验。
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	projectID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	// 步骤 2：repo 事务内原子翻转并回读最新总数；目标项目不可见/不存在时 ErrNotFound→404。
	favorited, count, err := repo.ToggleFavorite(r.Context(), h.pool, userID, projectID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, favoriteStatusResponse{Favorited: favorited, Count: count})
}

// Status handles GET /api/v1/projects/{id}/favorite with optional auth.
func (h *FavoritesHandler) Status(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())

	projectID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	// 可选认证：本路由未挂 requireAuth（详情页游客也要看到收藏数）。
	// 自行验签 Cookie JWT，任何失败都保持 userID 为空 → repo 只返回总数、favorited=false。
	userID := ""
	if cookie, err := r.Cookie(auth.CookieName); err == nil && cookie.Value != "" {
		if claims, err := auth.Parse(h.jwtSecret, cookie.Value, time.Now()); err == nil && isUUID(claims.Sub) {
			userID = claims.Sub
		}
	}

	favorited, count, err := repo.GetFavoriteStatus(r.Context(), h.pool, userID, projectID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, favoriteStatusResponse{Favorited: favorited, Count: count})
}

// List handles GET /api/v1/favorites.
// repo 联查收藏表并过滤 public 或本人项目，按收藏时间倒序；返回结构复用探索页条目（ExploreItem）。
func (h *FavoritesHandler) List(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	userID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	items, err := repo.ListUserFavorites(r.Context(), h.pool, userID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]any{
		"items": items,
		"total": len(items),
	})
}
