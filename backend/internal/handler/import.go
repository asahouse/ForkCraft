// 模块职责：UCAS v1.0 文档导入 HTTP 入口——校验数据契约与脱敏确认标志，
// 委托 repo.ImportProject 在单事务内原子落库整棵对话树。
// 调用链路：POST /api/v1/import/ucas → ImportHandler.Import
//
//	→ ucas.Validate（字段级校验，错误列表回显）
//	→ repo.ImportProject（单事务：项目 + 拓扑排序节点树 + 产物，任一失败整体回滚）。
//
// 关键不变量 / 安全边界：
//   - 默认私有铁律：新项目 visibility 由 repo 层 SQL 硬编码 'private'、audit_status
//     'pending'，不信任客户端声明。
//   - 脱敏在客户端（插件/前端）上传前完成，redaction_confirmed=true 是用户确认；
//     私有草稿容忍残留敏感信息，切换 public 时才执行服务端二次 PII 扫描 + 内容
//     机审的硬门槛（40002，见 VisibilityHandler）。
//   - 20MB 体上限防大包打爆内存；校验失败返回字段级错误定位问题节点。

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
	// 步骤 1：鉴权 + 20MB 限额解码 UCAS 文档。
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

	// 步骤 2：UCAS v1.0 字段级校验（schema_version/节点图/角色等）；
	// redaction_confirmed 必须为 true，即客户端已执行脱敏并由用户确认。
	if fieldErrs := ucas.Validate(&doc); len(fieldErrs) > 0 {
		httpx.WriteErrorWithData(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "ucas validation failed", importValidationData{Errors: fieldErrs})
		return
	}
	if !doc.RedactionConfirmed {
		httpx.WriteErrorWithMessage(w, http.StatusBadRequest, httpx.CodeBadRequest, reqID, "redaction_confirmed must be true")
		return
	}

	// 步骤 3：单事务原子落库（项目+节点树+产物，任一步失败整体回滚，
	// 不留半成品）；visibility 由服务端强制 private + pending。
	projectID, slug, err := repo.ImportProject(r.Context(), h.pool, ownerID, &doc)
	if err != nil {
		httpx.WriteError(w, http.StatusInternalServerError, httpx.CodeInternal, reqID)
		return
	}

	httpx.WriteJSON(w, http.StatusOK, reqID, importResponse{ProjectID: projectID, Slug: slug})
}
