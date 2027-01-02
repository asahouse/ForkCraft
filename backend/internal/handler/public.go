// 模块职责：公开流量只读端点（探索页 / 项目详情页 / 创作者主页），游客与登录用户均可访问；
// 负责可见性门禁、浏览量去重计数、沙盒渲染 URL 组装与模型合规署名展示。
// 调用链路：cmd/api/main.go 路由 GET /api/v1/public/*（无 requireAuth）→ PublicHandler 各方法
// → PublicStore 接口（生产实现 poolPublicStore → internal/repo.ListExplore / GetProjectBySlug / GetPublicCreator / IncrementProjectViews）。
// 关键不变量 / 安全边界：
//   - 探索列表仅返回 visibility='public' 且 audit_status='approved' 的项目（repo 层 SQL 强制）；
//     详情页 public/unlisted 可直接看（unlisted 靠链接传播、不进探索页），private 仅 owner 可见，
//     无权访问统一返回 404 而非 403，避免泄露项目存在性。
//   - 身份判定是“可选认证”：仅解析 Cookie 中的 JWT 判断 isOwner，失败静默降级为游客，绝不返回 401。
//   - 浏览计数为单实例内存去重（项目+IP，5 分钟窗口），带硬容量上限防伪造 IP 洪泛耗尽内存。
//   - 产物渲染 URL 一律指向独立沙盒域名；仅 public+审核通过+安全检查通过的产物可免 token 直连，
//     其余（owner 预览场景）附带短时效签名 token。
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

// shouldCountView 判断本次访问是否计入浏览量：同一 项目+客户端IP 在 5 分钟窗口内只计一次。
// 纯内存实现（重启即清零），定位是尽力而为的防刷计数，不追求跨实例精确。
func (h *PublicHandler) shouldCountView(projectID string, r *http.Request) bool {
	if projectID == "" {
		return false
	}
	// 取 IP 的优先级：Nginx 覆写的 X-Real-IP > XFF 首跳 > TCP 对端地址。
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
	// WHY 截断到 64 字节：X-Real-IP / XFF 头可被客户端伪造为任意长字符串，
	// 不截断则单个 map key 就能占用大量内存，成为放大攻击面（合法 IP 最长 45 字节，IPv6 含端口也够用）。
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
	// WHY 两级容量防线：达到 4096 先惰性清理过期条目（无后台 GC goroutine）；
	// 若攻击者持续更换伪造 IP 使清理后仍 ≥8192，则直接放弃本次计数——
	// 宁可少计浏览量，也不允许 map 无界增长耗尽进程内存。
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

	// 步骤 1：校验并归一化查询参数——category 限定 UCAS 枚举；分页兜底默认值并封顶，
	// 防止超大 page_size 拖垮 DB；tag 容忍前端带 '#' 前缀。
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

	// 步骤 2：交给 repo 查询；public+approved 过滤在 SQL WHERE 中强制，本层无需重复校验。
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
	// 步骤 1：slug 格式预校验（长度/字符白名单），非法直接 404，不打 DB。
	slug := strings.TrimSpace(r.PathValue("slug"))
	if !isValidSlug(slug) {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	// 步骤 2：按 slug 加载完整详情。repo 层不做可见性过滤（见 GetProjectBySlug 注释），门禁必须在本层完成。
	detail, err := h.store.GetProjectBySlug(r.Context(), slug)
	if err != nil {
		writeStoreError(w, reqID, err)
		return
	}
	if detail == nil {
		httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
		return
	}

	// 步骤 3：可见性门禁。游客可看 public/unlisted；private 及未知状态仅 owner 可见。
	// WHY 统一 404：对无权者伪装成“不存在”，避免通过 403/404 差异枚举他人私有项目。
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

	// 步骤 4：仅 public 项目计浏览量（unlisted/private 不计，owner 预览不刷量）。
	// 计数失败静默忽略：浏览统计是尽力而为的旁路逻辑，绝不能阻断详情展示。
	if detail.Visibility == repo.VisibilityPublic {
		if viewStore, ok := h.store.(viewIncrementStore); ok && h.shouldCountView(detail.ID, r) {
			if err := viewStore.IncrementProjectViews(r.Context(), detail.ID); err == nil {
				detail.ViewCount++
			}
		}
	}

	// 步骤 5：组装响应（沙盒 URL、默认产物指针、模型合规署名等见 buildProjectResponse）。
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

// isOwner 可选认证：公开页不强制登录，任何缺失/过期/伪造的 Cookie 都按游客处理（返回 false），
// 而不是报错——认证失败只影响 isOwner 与私有可见性，不影响公开内容访问。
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

// buildProjectResponse 把 repo 详情裁剪/加工为公开响应：nil 切片统一为空数组（前端免判空），
// 并为每个产物生成沙盒渲染 URL。
func (h *PublicHandler) buildProjectResponse(detail *repo.ProjectDetail, isOwner bool) publicProjectResponse {
	nodes := detail.ConversationNodes
	if nodes == nil {
		nodes = []repo.ProjectNode{}
	}

	origin := strings.TrimRight(strings.TrimSpace(h.cfg.SandboxOrigin), "/")
	if origin == "" {
		origin = config.DefaultDevSandboxOrigin
	}
	// WHY 免 token 直连的三重门槛：项目 public + 平台审核 approved + 该产物 SafetyChecked。
	// 任一不满足（如 owner 预览未过审草稿）则改发签名 token，沙盒服务据此放行短时预览。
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
	// 合规署名兜底：历史数据可能缺 provider/备案号，用中性文案占位而非留空，
	// 保证公开展示页始终携带生成式内容的模型溯源信息。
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

	// 默认展示产物：优先取 default_node_id 指向节点的产物；指针失效/未设置时回退首个产物，
	// 保证详情页永远有可渲染内容。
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

// artifactSandboxURL 生成独立沙盒域名下的渲染地址（物理域名隔离，用户 HTML/JS 与主站不同源）。
// direct=false 时附带 HMAC 签名 token（TTL 见 sandboxTokenTTL），供沙盒服务校验预览权限。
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

// writeStoreError 是包内共用的存储错误映射：ErrNotFound→404，其余一律 500，
// 不把底层错误文本透给客户端，避免泄露 SQL/连接串等内部细节。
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
