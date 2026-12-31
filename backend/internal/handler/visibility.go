package handler

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"
	"strings"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/redactor"
	"forkcraft/backend/internal/repo"
)

const maxVisibilityBodyBytes = 4 << 10

// VisibilityStore isolates the visibility handler from concrete persistence for testing.
type VisibilityStore interface {
	GetProjectForOwner(ctx context.Context, projectID, ownerID string) (*repo.ProjectRecord, error)
	GetProjectScanTexts(ctx context.Context, projectID string) ([]string, error)
	UpdateProjectVisibility(ctx context.Context, projectID, visibility string) error
}

type poolVisibilityStore struct {
	pool *db.Pool
}

func (s poolVisibilityStore) GetProjectForOwner(ctx context.Context, projectID, ownerID string) (*repo.ProjectRecord, error) {
	return repo.GetProjectForOwner(ctx, s.pool, projectID, ownerID)
}

func (s poolVisibilityStore) GetProjectScanTexts(ctx context.Context, projectID string) ([]string, error) {
	return repo.GetProjectScanTexts(ctx, s.pool, projectID)
}

func (s poolVisibilityStore) UpdateProjectVisibility(ctx context.Context, projectID, visibility string) error {
	return repo.UpdateProjectVisibility(ctx, s.pool, projectID, visibility)
}

type VisibilityHandler struct {
	store     VisibilityStore
	moderator redactor.Moderator
}

func NewVisibilityHandler(pool *db.Pool, cfg config.Config) *VisibilityHandler {
	return NewVisibilityHandlerWithModerator(pool, cfg, redactor.NewModeratorFromEnv(cfg.ModerationMock))
}

func NewVisibilityHandlerWithModerator(pool *db.Pool, cfg config.Config, mod redactor.Moderator) *VisibilityHandler {
	return NewVisibilityHandlerWithStore(poolVisibilityStore{pool: pool}, cfg, mod)
}

func NewVisibilityHandlerWithStore(store VisibilityStore, cfg config.Config, mod redactor.Moderator) *VisibilityHandler {
	if mod == nil {
		mod = redactor.NewModeratorFromEnv(cfg.ModerationMock)
	}
	return &VisibilityHandler{store: store, moderator: mod}
}

func (h *VisibilityHandler) moderatorOrDefault() redactor.Moderator {
	if h.moderator != nil {
		return h.moderator
	}
	return redactor.UnconfiguredModerator{}
}

type visibilityRequest struct {
	Visibility string `json:"visibility"`
}

type visibilityResponse struct {
	ProjectID   string `json:"project_id"`
	Visibility  string `json:"visibility"`
	AuditStatus string `json:"audit_status,omitempty"`
}

// Update handles PATCH /api/v1/projects/{id}/visibility.
func (h *VisibilityHandler) Update(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	projectID := r.PathValue("id")
	if !isUUID(projectID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxVisibilityBodyBytes)
	var req visibilityRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}
	visibility := strings.TrimSpace(req.Visibility)
	switch visibility {
	case repo.VisibilityPrivate, repo.VisibilityUnlisted, repo.VisibilityPublic:
	default:
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "visibility must be private, unlisted or public")
		return
	}

	if h.store == nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	if _, err := h.store.GetProjectForOwner(r.Context(), projectID, ownerID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	if visibility != repo.VisibilityPublic {
		if err := h.store.UpdateProjectVisibility(r.Context(), projectID, visibility); err != nil {
			httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
			return
		}
		httpx.WriteJSON(w, http.StatusOK, reqID, visibilityResponse{
			ProjectID:  projectID,
			Visibility: visibility,
		})
		return
	}

	texts, err := h.store.GetProjectScanTexts(r.Context(), projectID)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}
	categories := highRiskCategories(texts)
	if len(categories) > 0 {
		httpx.WriteErrorWithData(w, http.StatusBadRequest, httpx.CodeHighRiskSecret, reqID,
			"high-risk secret detected in categories: "+strings.Join(categories, ", "),
			map[string]any{"categories": categories})
		return
	}

	moderator := h.moderatorOrDefault()
	for _, text := range texts {
		if strings.TrimSpace(text) == "" {
			continue
		}
		allowed, reason, modErr := moderator.CheckText(r.Context(), text)
		if modErr != nil || !allowed {
			if strings.TrimSpace(reason) == "" {
				if modErr != nil {
					reason = redactor.ReasonModerationAPIError
				} else {
					reason = "moderation_rejected"
				}
			}
			httpx.WriteErrorWithData(w, http.StatusForbidden, httpx.CodeModerationRejected, reqID,
				"content rejected by moderation",
				map[string]any{"reason": reason})
			return
		}
	}

	if err := h.store.UpdateProjectVisibility(r.Context(), projectID, repo.VisibilityPublic); err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, visibilityResponse{
		ProjectID:   projectID,
		Visibility:  repo.VisibilityPublic,
		AuditStatus: "approved",
	})
}

// highRiskCategories scans texts and returns sorted category names only.
// Raw matched text is never returned to callers.
func highRiskCategories(texts []string) []string {
	set := make(map[string]struct{})
	for _, text := range texts {
		for _, hit := range redactor.ScanHighRisk(text) {
			set[string(hit.Category)] = struct{}{}
		}
	}
	if len(set) == 0 {
		return nil
	}
	categories := make([]string, 0, len(set))
	for c := range set {
		categories = append(categories, c)
	}
	sort.Strings(categories)
	return categories
}

func isUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch i {
		case 8, 13, 18, 23:
			if c != '-' {
				return false
			}
		default:
			if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
				return false
			}
		}
	}
	return true
}
