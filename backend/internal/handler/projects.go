// 模块职责：“我的项目”管理端点——列表+统计、元信息部分更新、Fork（可指定节点分叉）、
// 草稿一键重脱敏、删除。全部要求登录。
// 调用链路：cmd/api/main.go 路由 /api/v1/projects*（均经 requireAuth 中间件注入用户身份）
// → ProjectsHandler 各方法 → internal/repo（ListProjectsByOwner / UpdateProjectMeta /
// ForkProjectFromNode / RedactProjectForOwner / DeleteProjectForOwner）。
// 关键不变量 / 安全边界：
//   - ownerID 一律取自 auth.UserIDFromContext（认证中间件写入），绝不信任 path/query/body 中的用户标识；
//     repo 层 SQL 再带 owner_id 条件双重兜底，天然防水平越权。“不存在”与“非本人”统一 404，不泄露存在性。
//   - 部分更新语义：updateProjectRequest 的指针字段（tags/summary/default_node_id）为 nil 表示
//     “本次未提交、保持原值”；非 nil（含空串/空数组）表示显式设置或清空。title/category 为值类型，空串=不修改。
//   - 所有请求体经 http.MaxBytesReader 限长，防超大 JSON 耗尽内存。
//   - Fork 出的新项目由 repo 层强制 visibility='private'、audit_status='pending'（默认私有原则）。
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
	Title         string    `json:"title"`
	Category      string    `json:"category"`
	Tags          *[]string `json:"tags"`
	Summary       *string   `json:"summary"`
	DefaultNodeID *string   `json:"default_node_id"`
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
	// 步骤 1：从认证上下文取 ownerID（requireAuth 已保证存在，此处防御性兜底）。
	ownerID, ok := auth.UserIDFromContext(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, httpx.CodeUnauthorized, reqID)
		return
	}

	// 步骤 2：可见性过滤参数校验；"all" 归一化为空串表示不过滤。
	vis := strings.TrimSpace(r.URL.Query().Get("visibility"))
	if vis == "all" {
		vis = ""
	}
	if vis != "" && vis != repo.VisibilityPrivate && vis != repo.VisibilityUnlisted && vis != repo.VisibilityPublic {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid visibility filter")
		return
	}

	// 步骤 3：查本人项目列表 + 聚合统计（公开数/总浏览/总 Fork），一次响应给足工作台首页数据。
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
// 部分更新（PATCH）语义见文件头：指针字段 nil=不动、非 nil=设置/清空。
func (h *ProjectsHandler) Update(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	// 步骤 1：认证 + 项目 ID 格式校验（非 UUID 直接 404，避免无谓 DB 往返）。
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

	// 步骤 2：限长读取并解码 JSON；字段缺省时指针保持 nil，即“未提交”。
	r.Body = http.MaxBytesReader(w, r.Body, maxProjectUpdateBodyBytes)
	var req updateProjectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid JSON body")
		return
	}

	// 步骤 3：归一化 default_node_id 指针——非 nil 时 trim；空串合法（repo 会置 NULL 清除默认节点），
	// 非空必须是 UUID。节点是否属于本项目由 repo 层事务内校验，防止把他人节点设为默认展示。
	if req.DefaultNodeID != nil {
		trimmed := strings.TrimSpace(*req.DefaultNodeID)
		if trimmed != "" && !isUUID(trimmed) {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "invalid default_node_id")
			return
		}
		req.DefaultNodeID = &trimmed
	}

	// 步骤 4：repo 按 owner_id 条件动态拼 SET 子句落库。错误分流：
	// ErrNotFound（不存在或非本人）→404；ErrInvalidInput（输入校验）→400 并携带可读原因；
	// 其余基础设施错误（DB 未配置/故障）→500，绝不把驱动错误文本当 400 回显。
	item, err := repo.UpdateProjectMeta(r.Context(), h.pool, projectID, ownerID, req.Title, req.Category, req.Tags, req.Summary, req.DefaultNodeID)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			httpx.WriteError(w, http.StatusNotFound, httpx.CodeNotFound, reqID)
			return
		}
		if errors.Is(err, repo.ErrInvalidInput) {
			httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, err.Error())
			return
		}
		writeStoreError(w, reqID, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reqID, item)
}

// Fork handles POST /api/v1/projects/{id}/fork.
func (h *ProjectsHandler) Fork(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	// 步骤 1：认证 + 源项目 ID 校验。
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

	// 步骤 2：解析可选 from_node_id——空体=整项目 Fork；指定节点=只复制该节点的祖先链路（按节点分叉）。
	fromNodeID, ok := parseForkFromNodeID(w, r, reqID)
	if !ok {
		return
	}

	// 步骤 3：repo 单事务完成复制。源项目须 public 或本人所有；from_node_id 须属于源项目；
	// 新项目强制 private+pending（默认私有原则），返回新项目 ID 与 slug 供前端跳转。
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
// WHY 容忍 io.EOF：部分客户端 POST 带 Content-Length: 0 或空流，语义等同整项目 Fork，不应报错。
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
// 用途：脱敏规则升级后，owner 可对旧草稿重跑脱敏。repo 在事务内 FOR UPDATE 锁项目行，
// 重写标题/摘要/节点文本；响应只含命中总数与分类计数，绝不回传原文或命中的敏感片段。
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
// repo 按 id+owner_id 条件删除；RowsAffected=0（不存在或非本人）返回 404，重复删除亦得 404。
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
