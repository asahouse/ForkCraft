package handler

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"forkcraft/backend/internal/auth"
	"forkcraft/backend/internal/config"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/httpx"
	"forkcraft/backend/internal/repo"
	"forkcraft/backend/internal/sandbox"
	"forkcraft/backend/internal/ucas"
)

const sandboxTokenTTL = time.Hour

// PublicStore isolates the public handlers from concrete database access for testing.
type PublicStore interface {
	ListExplore(ctx context.Context, filter repo.ExploreFilter) (*repo.ExploreResult, error)
	GetProjectBySlug(ctx context.Context, slug string) (*repo.ProjectDetail, error)
}

type poolPublicStore struct {
	pool *db.Pool
}

func (s poolPublicStore) ListExplore(ctx context.Context, filter repo.ExploreFilter) (*repo.ExploreResult, error) {
	return repo.ListExplore(ctx, s.pool, filter)
}

func (s poolPublicStore) GetProjectBySlug(ctx context.Context, slug string) (*repo.ProjectDetail, error) {
	return repo.GetProjectBySlug(ctx, s.pool, slug)
}

func (s poolPublicStore) GetPublicCreator(ctx context.Context, creatorID string) (*repo.CreatorProfile, error) {
	return repo.GetPublicCreator(ctx, s.pool, creatorID)
}

func (s poolPublicStore) IncrementProjectViews(ctx context.Context, projectID string) error {
	return repo.IncrementProjectViews(ctx, s.pool, projectID)
}

// creatorPublicStore is satisfied by poolPublicStore; keeping it separate avoids
// widening PublicStore for store fakes that only exercise explore/project detail.
type creatorPublicStore interface {
	GetPublicCreator(ctx context.Context, creatorID string) (*repo.CreatorProfile, error)
}

type viewIncrementStore interface {
	IncrementProjectViews(ctx context.Context, projectID string) error
}

type PublicHandler struct {
	store    PublicStore
	cfg      config.Config
	nowFunc  func() time.Time
	viewMu   sync.Mutex
	viewSeen map[string]time.Time
}

func NewPublicHandler(pool *db.Pool, cfg config.Config) *PublicHandler {
	return NewPublicHandlerWithStore(poolPublicStore{pool: pool}, cfg)
}

func NewPublicHandlerWithStore(store PublicStore, cfg config.Config) *PublicHandler {
	return &PublicHandler{
		store:    store,
		cfg:      cfg,
		nowFunc:  time.Now,
		viewSeen: make(map[string]time.Time),
	}
}

func (h *PublicHandler) shouldCountView(projectID string, r *http.Request) bool {
	if projectID == "" {
		return false
	}
	clientIP := strings.TrimSpace(r.Header.Get("X-Real-IP"))
	if clientIP == "" {
		if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
			clientIP = strings.TrimSpace(strings.Split(xff, ",")[0])
		}
	}
	if clientIP == "" {
		host, _, err := net.SplitHostPort(r.RemoteAddr)
		if err == nil {
			clientIP = host
		} else {
			clientIP = r.RemoteAddr
		}
	}
	if len(clientIP) > 64 {
		clientIP = clientIP[:64]
	}
	key := projectID + "|" + clientIP
	now := h.now()

	h.viewMu.Lock()
	defer h.viewMu.Unlock()
	if h.viewSeen == nil {
		h.viewSeen = make(map[string]time.Time)
	}
	if last, ok := h.viewSeen[key]; ok && now.Sub(last) < 5*time.Minute {
		return false
	}
	if len(h.viewSeen) >= 4096 {
		cutoff := now.Add(-5 * time.Minute)
		for k, ts := range h.viewSeen {
			if ts.Before(cutoff) {
				delete(h.viewSeen, k)
			}
		}
		if len(h.viewSeen) >= 8192 {
			// Hard cap under spoofed-IP flood: avoid unbounded map growth.
			return false
		}
	}
	h.viewSeen[key] = now
	return true
}

func (h *PublicHandler) now() time.Time {
	if h.nowFunc != nil {
		return h.nowFunc()
	}
	return time.Now()
}

type modelAttribution struct {
	ModelName string `json:"model_name"`
	Provider  string `json:"provider"`
	FilingNo  string `json:"filing_no"`
}

type publicProjectResponse struct {
	ID                string                 `json:"id"`
	OwnerID           string                 `json:"owner_id,omitempty"`
	OwnerNickname     string                 `json:"owner_nickname,omitempty"`
	Slug              string                 `json:"slug"`
	Title             string                 `json:"title"`
	Summary           string                 `json:"summary"`
	Category          string                 `json:"category"`
	Tags              []string               `json:"tags"`
	Visibility        string                 `json:"visibility"`
	AuditStatus       string                 `json:"audit_status"`
	IsVerified        bool                   `json:"is_verified"`
	CoverImageURL     string                 `json:"cover_image_url,omitempty"`
	DefaultNodeID     string                 `json:"default_node_id,omitempty"`
	DefaultArtifactID string                 `json:"default_artifact_id,omitempty"`
	ViewCount         int                    `json:"view_count"`
	ForkCount         int                    `json:"fork_count"`
	IsOwner           bool                   `json:"is_owner"`
	CreatedAt         time.Time              `json:"created_at"`
	UpdatedAt         time.Time              `json:"updated_at"`
	Nodes             []repo.ProjectNode     `json:"nodes"`
	ConversationNodes []repo.ProjectNode     `json:"conversation_nodes"`
	Artifacts         []repo.ProjectArtifact `json:"artifacts"`
	ModelFilings      []repo.ModelFiling     `json:"model_filings"`
	ModelAttributions []modelAttribution     `json:"model_attributions"`
	ForkedFrom        *repo.ForkedFromRef    `json:"forked_from,omitempty"`
}

// Explore handles GET /api/v1/public/explore.
func (h *PublicHandler) Explore(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	query := r.URL.Query()

	category := strings.TrimSpace(query.Get("category"))
	if category != "" {
		if _, ok := ucas.ValidCategories[category]; !ok {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID,
				"category must be html_app, doc_report or image_gallery")
			return
		}
	}

	page := parsePositiveQueryInt(query.Get("page"), 1)
	pageSize := parsePositiveQueryInt(query.Get("page_size"), repo.DefaultExplorePageSize)
	if pageSize > repo.MaxExplorePageSize {
		pageSize = repo.MaxExplorePageSize
	}

	tag := strings.TrimSpace(query.Get("tag"))
	tag = strings.TrimSpace(strings.TrimLeft(tag, "#"))

	filter := repo.ExploreFilter{
		Category: category,
		Model:    strings.TrimSpace(query.Get("model")),
		Query:    strings.TrimSpace(query.Get("q")),
		Tag:      tag,
		Sort:     strings.ToLower(strings.TrimSpace(query.Get("sort"))),
		Page:     page,
		PageSize: pageSize,
	}

	result, err := h.store.ListExplore(r.Context(), filter)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, result)
}

// ProjectDetail handles GET /api/v1/public/projects/{slug}.
func (h *PublicHandler) ProjectDetail(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	slug := strings.TrimSpace(r.PathValue("slug"))
	if !isValidSlug(slug) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	detail, err := h.store.GetProjectBySlug(r.Context(), slug)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if detail == nil {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	isOwner := h.isOwner(r, detail.OwnerID)
	switch detail.Visibility {
	case repo.VisibilityPublic, repo.VisibilityUnlisted:
		// Public and unlisted projects are directly viewable.
	case repo.VisibilityPrivate:
		if !isOwner {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
	default:
		if !isOwner {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
	}

	if detail.Visibility == repo.VisibilityPublic {
		if viewStore, ok := h.store.(viewIncrementStore); ok && h.shouldCountView(detail.ID, r) {
			if err := viewStore.IncrementProjectViews(r.Context(), detail.ID); err == nil {
				detail.ViewCount++
			}
		}
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, h.buildProjectResponse(detail, isOwner))
}

// Creator handles GET /api/v1/public/creators/{id}.
func (h *PublicHandler) Creator(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	creatorID := strings.TrimSpace(r.PathValue("id"))
	if !isUUID(creatorID) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	store, ok := h.store.(creatorPublicStore)
	if !ok {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	profile, err := store.GetPublicCreator(r.Context(), creatorID)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if profile == nil {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, profile)
}

func (h *PublicHandler) isOwner(r *http.Request, ownerID string) bool {
	if ownerID == "" || h.cfg.JWTSecret == "" {
		return false
	}
	cookie, err := r.Cookie(auth.CookieName)
	if err != nil || cookie.Value == "" {
		return false
	}
	claims, err := auth.Parse([]byte(h.cfg.JWTSecret), cookie.Value, h.now())
	if err != nil {
		return false
	}
	return claims.Sub == ownerID
}

func (h *PublicHandler) buildProjectResponse(detail *repo.ProjectDetail, isOwner bool) publicProjectResponse {
	nodes := detail.ConversationNodes
	if nodes == nil {
		nodes = []repo.ProjectNode{}
	}

	origin := strings.TrimRight(strings.TrimSpace(h.cfg.SandboxOrigin), "/")
	if origin == "" {
		origin = config.DefaultDevSandboxOrigin
	}
	directAllowed := detail.Visibility == repo.VisibilityPublic && detail.AuditStatus == "approved"

	artifacts := make([]repo.ProjectArtifact, 0, len(detail.Artifacts))
	for _, art := range detail.Artifacts {
		art.SandboxURL = h.artifactSandboxURL(origin, art.ID, directAllowed && art.SafetyChecked)
		artifacts = append(artifacts, art)
	}

	filings := detail.ModelFilings
	if filings == nil {
		filings = []repo.ModelFiling{}
	}
	attributions := make([]modelAttribution, 0, len(filings))
	for _, f := range filings {
		provider := f.Provider
		if provider == "" {
			provider = "已备案上游模型渠道"
		}
		filingNo := f.ModelFilingNo
		if filingNo == "" {
			filingNo = "由上游模型服务商依法合规提供"
		}
		attributions = append(attributions, modelAttribution{
			ModelName: f.ModelName,
			Provider:  provider,
			FilingNo:  filingNo,
		})
	}

	defaultArtifactID := ""
	for _, node := range nodes {
		if node.ID == detail.DefaultNodeID && node.ArtifactID != "" {
			defaultArtifactID = node.ArtifactID
			break
		}
	}
	if defaultArtifactID == "" && len(artifacts) > 0 {
		defaultArtifactID = artifacts[0].ID
	}

	tags := detail.Tags
	if tags == nil {
		tags = []string{}
	}

	return publicProjectResponse{
		ID:                detail.ID,
		OwnerID:           detail.OwnerID,
		OwnerNickname:     detail.OwnerNickname,
		Slug:              detail.Slug,
		Title:             detail.Title,
		Summary:           detail.Summary,
		Category:          detail.Category,
		Tags:              tags,
		Visibility:        detail.Visibility,
		AuditStatus:       detail.AuditStatus,
		IsVerified:        detail.IsVerified,
		CoverImageURL:     detail.CoverImageURL,
		DefaultNodeID:     detail.DefaultNodeID,
		DefaultArtifactID: defaultArtifactID,
		ViewCount:         detail.ViewCount,
		ForkCount:         detail.ForkCount,
		IsOwner:           isOwner,
		CreatedAt:         detail.CreatedAt,
		UpdatedAt:         detail.UpdatedAt,
		Nodes:             nodes,
		ConversationNodes: nodes,
		Artifacts:         artifacts,
		ModelFilings:      filings,
		ModelAttributions: attributions,
		ForkedFrom:        detail.ForkedFrom,
	}
}

func (h *PublicHandler) artifactSandboxURL(origin, artifactID string, direct bool) string {
	base := origin + "/render/" + url.PathEscape(artifactID)
	if direct {
		return base
	}
	token, exp := sandbox.SignArtifactToken(h.cfg.SandboxSecret, artifactID, sandboxTokenTTL)
	if token == "" {
		return base
	}
	return base + "?t=" + url.QueryEscape(token) + "&exp=" + strconv.FormatInt(exp, 10)
}

func writeStoreError(w http.ResponseWriter, reqID string, err error) {
	if errors.Is(err, repo.ErrNotFound) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}
	httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
}

func parsePositiveQueryInt(raw string, fallback int) int {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 {
		return fallback
	}
	return n
}

func isValidSlug(slug string) bool {
	if len(slug) == 0 || len(slug) > 128 {
		return false
	}
	for _, c := range slug {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') ||
			(c >= '0' && c <= '9') || c == '-' || c == '_' {
			continue
		}
		return false
	}
	return true
}
