package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
)

const maxProjectUpdateBodyBytes = 16 << 10

type ProjectsHandler struct {
	pool *db.Pool
}

func NewProjectsHandler(pool *db.Pool) *ProjectsHandler {
	return &ProjectsHandler{pool: pool}
}

type updateProjectRequest struct {
	Title    string    `json:"title"`
	Category string    `json:"category"`
	Tags     *[]string `json:"tags"`
}

type forkProjectResponse struct {
	ProjectID string `json:"project_id"`
	Slug      string `json:"slug"`
}

// List handles GET /api/v1/projects?visibility=all|public|unlisted|private.
func (h *ProjectsHandler) List(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	vis := strings.TrimSpace(r.URL.Query().Get("visibility"))
	if vis == "all" {
		vis = ""
	}
	if vis != "" && vis != repo.VisibilityPrivate && vis != repo.VisibilityUnlisted && vis != repo.VisibilityPublic {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid visibility filter")
		return
	}

	items, err := repo.ListProjectsByOwner(r.Context(), h.pool, ownerID, vis)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	stats, err := repo.GetOwnerProjectStats(r.Context(), h.pool, ownerID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]any{
		"items": items,
		"total": len(items),
		"stats": stats,
	})
}

// Update handles PATCH /api/v1/projects/{id}.
func (h *ProjectsHandler) Update(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	projectID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxProjectUpdateBodyBytes)
	var req updateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}

	item, err := repo.UpdateProjectMeta(r.Context(), h.pool, projectID, ownerID, req.Title, req.Category, req.Tags)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, err.Error())
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, item)
}

// Fork handles POST /api/v1/projects/{id}/fork.
func (h *ProjectsHandler) Fork(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	projectID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	newProjectID, slug, err := repo.ForkProject(r.Context(), h.pool, projectID, ownerID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, forkProjectResponse{ProjectID: newProjectID, Slug: slug})
}

// Delete handles DELETE /api/v1/projects/{id}.
func (h *ProjectsHandler) Delete(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	projectID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(projectID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	deleted, err := repo.DeleteProjectForOwner(r.Context(), h.pool, projectID, ownerID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if !deleted {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]any{
		"deleted":    true,
		"project_id": projectID,
	})
}
