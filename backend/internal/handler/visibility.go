// 模块职责：项目可见性切换（private / unlisted / public）的唯一服务端入口，
// 承担切 public 前的强制安全审查：二次 PII 高风险扫描 + 内容安全机审。
// 调用链路：cmd/api/main.go 路由 PATCH /api/v1/projects/{id}/visibility（requireAuth）
// → VisibilityHandler.Update → VisibilityStore（生产实现 poolVisibilityStore →
// internal/repo.GetProjectForOwner / GetProjectScanTexts / UpdateProjectVisibility），
// 机审经 redactor.Moderator 接口（可注入 mock，生产走内容安全 API）。
// 关键不变量 / 安全边界：
//   - 默认私有原则：新建/导入/Fork 的项目均为 private，只有本端点审查全部通过才允许翻转为 public。
//   - WHY 服务端重复审查：前端导入/编辑时虽已做过脱敏与预检，但客户端可被绕过（直接调 API），
//     且草稿可能在预检后被继续修改，故切 public 时必须以库内当前文本重新扫描+机审，绝不信任前端结论。
//   - fail-closed：机审 API 出错视同拒绝（ReasonModerationAPIError），宁可发布失败也不放行未审内容。
//   - 扫描结果只外泄类别名（highRiskCategories），绝不回传命中的原始敏感文本。
//   - 切回 private/unlisted 是收敛暴露面，无需审查直接落库。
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

// moderatorOrDefault 兜底返回 UnconfiguredModerator：未配置机审渠道时 CheckText 恒拒绝，
// 保证“漏配环境变量”不会退化成“免审发布”（fail-closed）。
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
	// 步骤 1：认证 + 项目 ID / 请求体 / 目标可见性枚举校验（体限长防滥用）。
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

	// 步骤 2：所有权校验——repo 按 id+owner_id 查询，非本人项目一律 404，禁止改他人可见性。
	if _, err := h.store.GetProjectForOwner(r.Context(), projectID, ownerID); err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	// 步骤 3：目标为 private/unlisted 时是缩小暴露面，跳过审查直接落库返回。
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

	// 步骤 4：二次 PII 扫描——取库内当前全部可展示文本重扫高风险密钥/凭据；
	// 命中则 400 + CodeHighRiskSecret，data 仅含类别列表，引导用户先脱敏再发布。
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

	// 步骤 5：内容安全机审——逐段送审，任一段被拒或 API 出错即整体拒绝（fail-closed），
	// 403 + CodeModerationRejected；空白段跳过以省调用成本。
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

	// 步骤 6：双重审查全部通过，才允许翻转为 public；repo 同步把 audit_status 置为 approved，
	// 响应回带 audit_status 供前端刷新发布状态。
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
// WHY 只回类别并排序：命中片段本身可能就是密钥原文，回传等于二次泄露；排序保证响应稳定可测。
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

// isUUID 是包内共用的 UUID 形状校验（8-4-4-4-12 十六进制）。
// WHY 在 handler 层预校验：非法 ID 直接 404，避免打到 PostgreSQL 触发 ::uuid 转换错误，
// 也统一了“格式非法”与“不存在”的对外表现。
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
