package handler

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
)

const maxProjectUpdateBodyBytes = 16 << 10
const maxForkBodyBytes = 4 << 10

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
	Summary  *string   `json:"summary"`
}

type forkProjectRequest struct {
	FromNodeID string `json:"from_node_id"`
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

	item, err := repo.UpdateProjectMeta(r.Context(), h.pool, projectID, ownerID, req.Title, req.Category, req.Tags, req.Summary)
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

	fromNodeID, ok := parseForkFromNodeID(w, r, reqID)
	if !ok {
		return
	}

	newProjectID, slug, err := repo.ForkProjectFromNode(r.Context(), h.pool, projectID, ownerID, fromNodeID)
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

// parseForkFromNodeID accepts an empty body (whole-project fork) or an optional
// JSON body {"from_node_id": "<uuid>"}. It writes the error response itself and
// returns ok=false when the request must not proceed.
func parseForkFromNodeID(w http.ResponseWriter, r *http.Request, reqID string) (string, bool) {
	if r.Body == nil || r.Body == http.NoBody {
		return "", true
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxForkBodyBytes)
	var req forkProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		if errors.Is(err, io.EOF) {
			return "", true
		}
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return "", false
	}
	fromNodeID := strings.TrimSpace(req.FromNodeID)
	if fromNodeID != "" && !isUUID(fromNodeID) {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid from_node_id")
		return "", false
	}
	return fromNodeID, true
}

// Redact handles POST /api/v1/projects/{id}/redact: one-click re-redaction of
// the owner's draft project. Only aggregate counts are returned, never raw text.
func (h *ProjectsHandler) Redact(w http.ResponseWriter, r *http.Request) {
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

	redactedCount, byCategory, err := repo.RedactProjectForOwner(r.Context(), h.pool, projectID, ownerID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, map[string]any{
		"project_id":     projectID,
		"redacted_count": redactedCount,
		"by_category":    byCategory,
	})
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
