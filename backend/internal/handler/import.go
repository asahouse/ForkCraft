package handler

import (
	"encoding/json"
	"errors"
	"net/http"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
	"forkcraft/backend/internal/ucas"
)

const maxImportBodyBytes = 20 << 20

type ImportHandler struct {
	pool *db.Pool
}

func NewImportHandler(pool *db.Pool) *ImportHandler {
	return &ImportHandler{pool: pool}
}

type importValidationData struct {
	Errors []ucas.FieldError `json:"errors"`
}

type importResponse struct {
	ProjectID string `json:"project_id"`
	Slug      string `json:"slug"`
}

// Import handles POST /api/v1/import/ucas.
// Private imports intentionally allow draft storage with high-risk secrets still
// present; the hard 40002 gate runs when the owner requests public visibility.
func (h *ImportHandler) Import(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxImportBodyBytes)
	var doc ucas.Document
	if err := json.NewDecoder(r.Body).Decode(&doc); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "request body exceeds 20MB limit")
			return
		}
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}

	if fieldErrs := ucas.Validate(&doc); len(fieldErrs) > 0 {
		httpx.WriteErrorWithData(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "ucas validation failed", importValidationData{Errors: fieldErrs})
		return
	}
	if !doc.RedactionConfirmed {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "redaction_confirmed must be true")
		return
	}

	projectID, slug, err := repo.ImportProject(r.Context(), h.pool, ownerID, &doc)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, importResponse{ProjectID: projectID, Slug: slug})
}
