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
