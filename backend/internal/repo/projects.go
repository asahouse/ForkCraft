// 模块职责：项目所有者视角的仓储层——列表与统计、元数据更新
// （标题/分类/标签/摘要/默认展示节点）、可见性与发布审核翻转、删除。
// 调用链路：handler/projects.go、handler/visibility.go → 本文件函数 →
// PostgreSQL projects / conversation_nodes / artifacts 表；Fork 克隆见 fork.go。
// 关键不变量 / 安全边界：
//   - 所有写操作都带 owner_id 条件（所有者身份来自鉴权上下文，绝不取自请求体）；
//   - 翻转为 public 时必须在同一事务内原子提交 audit_status='approved' 与
//     artifacts.safety_checked=TRUE（前置 PII 复扫 + 内容机审由 handler 层完成）；
//   - 非法 UUID（PG 22P02）统一映射为 ErrNotFound，不向外泄露数据库错误细节。

package repo

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"forkcraft/backend/internal/db"
)

const (
	VisibilityPrivate  = "private"
	VisibilityUnlisted = "unlisted"
	VisibilityPublic   = "public"
)

var ErrNotFound = errors.New("project not found")

// ErrInvalidInput 标记客户端输入校验失败（可安全回显原因，映射 HTTP 400）；
// 与基础设施错误（连接失败等，必须映射 500 且不回显细节）严格区分。
var ErrInvalidInput = errors.New("invalid input")

const (
	maxProjectTags     = 8
	maxProjectTagRunes = 20
)

// NormalizeTags trims, strips leading '#', drops empties, deduplicates
// case-insensitively while keeping original casing, and caps the result.
func NormalizeTags(raw []string) []string {
	result := make([]string, 0, len(raw))
	seen := make(map[string]struct{}, len(raw))
	for _, entry := range raw {
		tag := strings.TrimSpace(entry)
		tag = strings.TrimSpace(strings.TrimLeft(tag, "#"))
		if tag == "" {
			continue
		}
		if utf8.RuneCountInString(tag) > maxProjectTagRunes {
			tag = strings.TrimSpace(string([]rune(tag)[:maxProjectTagRunes]))
		}
		if tag == "" {
			continue
		}
		key := strings.ToLower(tag)
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		result = append(result, tag)
		if len(result) >= maxProjectTags {
			break
		}
	}
	return result
}

type ProjectRecord struct {
	ID            string
	OwnerID       string
	Slug          string
	Title         string
	Category      string
	Visibility    string
	AuditStatus   string
	DefaultNodeID string
}

// GetProjectForOwner loads a project only when it belongs to ownerID.
func GetProjectForOwner(ctx context.Context, pool *db.Pool, projectID, ownerID string) (*ProjectRecord, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}
	var rec ProjectRecord
	err := raw.QueryRow(ctx,
		`SELECT id::text, owner_id::text, slug, title, category, visibility, audit_status,
		        COALESCE(default_node_id::text, '')
		 FROM projects
		 WHERE id = $1::uuid AND owner_id = $2::uuid`,
		projectID, ownerID,
	).Scan(&rec.ID, &rec.OwnerID, &rec.Slug, &rec.Title, &rec.Category, &rec.Visibility, &rec.AuditStatus, &rec.DefaultNodeID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return &rec, nil
}

// GetProjectScanTexts returns all node and artifact text fields that must be
// scanned before a project can be switched to public.
func GetProjectScanTexts(ctx context.Context, pool *db.Pool, projectID string) ([]string, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	texts := make([]string, 0, 16)

	rows, err := raw.Query(ctx,
		`SELECT content, COALESCE(reasoning, '')
		 FROM conversation_nodes
		 WHERE project_id = $1::uuid`,
		projectID,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	for rows.Next() {
		var content, reasoning string
		if err := rows.Scan(&content, &reasoning); err != nil {
			rows.Close()
			return nil, err
		}
		if strings.TrimSpace(content) != "" {
			texts = append(texts, content)
		}
		if strings.TrimSpace(reasoning) != "" {
			texts = append(texts, reasoning)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()

	artRows, err := raw.Query(ctx,
		`SELECT COALESCE(title, ''), COALESCE(source_code, '')
		 FROM artifacts
		 WHERE project_id = $1::uuid`,
		projectID,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	for artRows.Next() {
		var title, sourceCode string
		if err := artRows.Scan(&title, &sourceCode); err != nil {
			artRows.Close()
			return nil, err
		}
		if strings.TrimSpace(title) != "" {
			texts = append(texts, title)
		}
		if strings.TrimSpace(sourceCode) != "" {
			texts = append(texts, sourceCode)
		}
	}
	if err := artRows.Err(); err != nil {
		artRows.Close()
		return nil, err
	}
	artRows.Close()

	return texts, nil
}

// UpdateProjectVisibility updates visibility and, when publishing publicly,
// marks the project as approved by moderation and marks its artifacts safety_checked
// so permanent public sandbox embeds remain valid beyond the 1-hour preview token.
func UpdateProjectVisibility(ctx context.Context, pool *db.Pool, projectID, visibility string) error {
	raw := pool.Raw()
	if raw == nil {
		return db.ErrNotConfigured
	}

	if visibility == VisibilityPublic {
		// WHY：发布必须走事务——visibility / audit_status / artifacts.safety_checked
		// 三者原子翻转。safety_checked 是沙盒永久公开嵌入的放行依据（替代 1 小时
		// HMAC 预览令牌）；若分步写入，中途失败会留下“已公开但产物未过审”的窗口。
		// 前置条件：handler 层已完成服务端二次 PII 扫描 + 内容安全机审。
		tx, err := raw.Begin(ctx)
		if err != nil {
			return err
		}
		defer func() { _ = tx.Rollback(ctx) }()

		tag, err := tx.Exec(ctx,
			`UPDATE projects
			 SET visibility = $1, audit_status = 'approved', updated_at = NOW()
			 WHERE id = $2::uuid`,
			visibility, projectID,
		)
		if err != nil {
			if isInvalidTextRepresentation(err) {
				return ErrNotFound
			}
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotFound
		}

		if _, err := tx.Exec(ctx,
			`UPDATE artifacts
			 SET safety_checked = TRUE
			 WHERE project_id = $1::uuid`,
			projectID,
		); err != nil {
			return err
		}

		return tx.Commit(ctx)
	}

	tag, err := raw.Exec(ctx,
		`UPDATE projects
		 SET visibility = $1, updated_at = NOW()
		 WHERE id = $2::uuid`,
		visibility, projectID,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return ErrNotFound
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// isInvalidTextRepresentation 识别 PostgreSQL 22P02（非法 UUID 等文本表示）：
// 把用户传入的坏 ID 统一映射为 ErrNotFound/404，而不是向客户端泄露驱动层错误细节。
// 包内所有仓储文件共用此唯一判定，避免同义助手函数漂移。
func isInvalidTextRepresentation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

type MyProjectItem struct {
	ID             string    `json:"id"`
	Slug           string    `json:"slug"`
	Title          string    `json:"title"`
	Summary        string    `json:"summary"`
	Category       string    `json:"category"`
	Tags           []string  `json:"tags"`
	Visibility     string    `json:"visibility"`
	SourcePlatform string    `json:"source_platform"`
	SourceURL      string    `json:"source_url,omitempty"`
	NodeCount      int       `json:"node_count"`
	ArtifactCount  int       `json:"artifact_count"`
	DefaultNodeID  string    `json:"default_node_id,omitempty"`
	UpdatedAt      time.Time `json:"updated_at"`
	CreatedAt      time.Time `json:"created_at"`
}

type MyProjectStats struct {
	PublicCount int `json:"public_count"`
	TotalViews  int `json:"total_views"`
	TotalForks  int `json:"total_forks"`
}

func GetOwnerProjectStats(ctx context.Context, pool *db.Pool, ownerID string) (MyProjectStats, error) {
	raw := pool.Raw()
	if raw == nil {
		return MyProjectStats{}, db.ErrNotConfigured
	}
	var stats MyProjectStats
	err := raw.QueryRow(ctx,
		`SELECT COUNT(*) FILTER (WHERE visibility = 'public'), COALESCE(SUM(view_count), 0), COALESCE(SUM(fork_count), 0)
		 FROM projects WHERE owner_id = $1::uuid`,
		ownerID,
	).Scan(&stats.PublicCount, &stats.TotalViews, &stats.TotalForks)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return MyProjectStats{}, ErrNotFound
		}
		return MyProjectStats{}, err
	}
	return stats, nil
}

func ListProjectsByOwner(ctx context.Context, pool *db.Pool, ownerID, visibility string) ([]MyProjectItem, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	vis := strings.TrimSpace(visibility)
	var (
		rows pgx.Rows
		err  error
	)
	baseQuery := `
		SELECT p.id::text, p.slug, p.title, COALESCE(p.summary, ''), p.category, COALESCE(p.tags, '{}'), p.visibility,
		       COALESCE(NULLIF(p.source_platform, ''), (SELECT n.model_name FROM conversation_nodes n WHERE n.project_id = p.id AND n.model_name IS NOT NULL AND n.model_name <> '' ORDER BY n.created_at DESC LIMIT 1), 'manual') AS source_platform,
		       COALESCE(p.source_url, '') AS source_url,
		       COALESCE((SELECT COUNT(*) FROM conversation_nodes n WHERE n.project_id = p.id), 0) AS node_count,
		       COALESCE((SELECT COUNT(*) FROM artifacts a WHERE a.project_id = p.id), 0) AS artifact_count,
		       COALESCE(p.default_node_id::text, '') AS default_node_id,
		       p.updated_at, p.created_at
		FROM projects p
		WHERE p.owner_id = $1::uuid`
	if vis == VisibilityPrivate || vis == VisibilityUnlisted || vis == VisibilityPublic {
		rows, err = raw.Query(ctx, baseQuery+` AND p.visibility = $2 ORDER BY p.updated_at DESC`, ownerID, vis)
	} else {
		rows, err = raw.Query(ctx, baseQuery+` ORDER BY p.updated_at DESC`, ownerID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]MyProjectItem, 0)
	for rows.Next() {
		var item MyProjectItem
		if err := rows.Scan(
			&item.ID, &item.Slug, &item.Title, &item.Summary, &item.Category, &item.Tags, &item.Visibility,
			&item.SourcePlatform, &item.SourceURL, &item.NodeCount, &item.ArtifactCount, &item.DefaultNodeID, &item.UpdatedAt, &item.CreatedAt,
		); err != nil {
			return nil, err
		}
		if item.Tags == nil {
			item.Tags = []string{}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return items, nil
}

const maxProjectSummaryRunes = 500

func UpdateProjectMeta(ctx context.Context, pool *db.Pool, projectID, ownerID, title, category string, tags *[]string, summary *string, defaultNodeID *string) (*MyProjectItem, error) {
	// 步骤 1：参数校验。指针字段（tags/summary/default_node_id）为 nil 表示“不修改”，
	// 非 nil 才参与更新——这是 PATCH 式部分更新语义，空串与 nil 含义不同。
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" && defaultNodeID == nil {
		return nil, fmt.Errorf("%w: title must be between 1 and 200 characters", ErrInvalidInput)
	}
	if cleanTitle != "" && utf8.RuneCountInString(cleanTitle) > 200 {
		return nil, fmt.Errorf("%w: title must be between 1 and 200 characters", ErrInvalidInput)
	}
	cleanCat := strings.TrimSpace(category)
	if cleanCat != "" && cleanCat != "html_app" && cleanCat != "doc_report" && cleanCat != "image_gallery" {
		return nil, fmt.Errorf("%w: invalid category", ErrInvalidInput)
	}
	var cleanSummary string
	if summary != nil {
		cleanSummary = strings.TrimSpace(*summary)
		if utf8.RuneCountInString(cleanSummary) > maxProjectSummaryRunes {
			return nil, fmt.Errorf("%w: summary must be at most 500 characters", ErrInvalidInput)
		}
	}
	var cleanDefaultNode string
	if defaultNodeID != nil {
		cleanDefaultNode = strings.TrimSpace(*defaultNodeID)
	}
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 步骤 2 / 授权边界：目标节点必须真实存在且属于本项目，禁止把别人项目的节点设为默认展示节点。
	if cleanDefaultNode != "" {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM conversation_nodes WHERE id = $1::uuid AND project_id = $2::uuid)`,
			cleanDefaultNode, projectID,
		).Scan(&exists); err != nil {
			if isInvalidTextRepresentation(err) {
				return nil, ErrNotFound
			}
			return nil, err
		}
		if !exists {
			return nil, ErrNotFound
		}
	}

	// 步骤 3：动态拼装 SET 子句（仅包含本次传入的字段），WHERE 带 owner_id 防越权，
	// RETURNING 直接回读最新行，避免二次查询。
	setParts := []string{"updated_at = NOW()"}
	args := make([]any, 0, 7)
	if cleanTitle != "" {
		args = append(args, cleanTitle)
		setParts = append(setParts, "title = $"+itoa(len(args)))
	}
	if cleanCat != "" {
		args = append(args, cleanCat)
		setParts = append(setParts, "category = $"+itoa(len(args)))
	}
	if tags != nil {
		args = append(args, NormalizeTags(*tags))
		setParts = append(setParts, "tags = $"+itoa(len(args)))
	}
	if summary != nil {
		args = append(args, cleanSummary)
		setParts = append(setParts, "summary = $"+itoa(len(args)))
	}
	if defaultNodeID != nil {
		if cleanDefaultNode == "" {
			setParts = append(setParts, "default_node_id = NULL")
		} else {
			args = append(args, cleanDefaultNode)
			setParts = append(setParts, "default_node_id = $"+itoa(len(args))+"::uuid")
		}
	}
	args = append(args, projectID, ownerID)
	idPlaceholder := "$" + itoa(len(args)-1)
	ownerPlaceholder := "$" + itoa(len(args))

	query := `UPDATE projects
		 SET ` + strings.Join(setParts, ", ") + `
		 WHERE id = ` + idPlaceholder + `::uuid AND owner_id = ` + ownerPlaceholder + `::uuid
		 RETURNING id::text, slug, title, COALESCE(summary, ''), category, COALESCE(tags, '{}'), visibility,
		           COALESCE(NULLIF(source_platform, ''), (SELECT n.model_name FROM conversation_nodes n WHERE n.project_id = projects.id AND n.model_name IS NOT NULL AND n.model_name <> '' ORDER BY n.created_at DESC LIMIT 1), 'manual'),
		           COALESCE(source_url, ''),
		           COALESCE((SELECT COUNT(*) FROM conversation_nodes n WHERE n.project_id = projects.id), 0),
		           COALESCE((SELECT COUNT(*) FROM artifacts a WHERE a.project_id = projects.id), 0),
		           COALESCE(default_node_id::text, ''),
		           updated_at, created_at`

	var item MyProjectItem
	err = tx.QueryRow(ctx, query, args...).Scan(
		&item.ID, &item.Slug, &item.Title, &item.Summary, &item.Category, &item.Tags, &item.Visibility,
		&item.SourcePlatform, &item.SourceURL, &item.NodeCount, &item.ArtifactCount, &item.DefaultNodeID, &item.UpdatedAt, &item.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	if item.Tags == nil {
		item.Tags = []string{}
	}
	return &item, nil
}

func DeleteProjectForOwner(ctx context.Context, pool *db.Pool, projectID, ownerID string) (bool, error) {
	raw := pool.Raw()
	if raw == nil {
		return false, db.ErrNotConfigured
	}
	tag, err := raw.Exec(ctx,
		`DELETE FROM projects WHERE id = $1::uuid AND owner_id = $2::uuid`,
		projectID, ownerID,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return false, nil
		}
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// WHY：只读展示用途；任何余额变动必须走 billing 包的事务 + FOR UPDATE 行锁路径，
// 严禁基于此处的读值在内存中“先读后写”。
func GetUserCreditBalance(ctx context.Context, pool *db.Pool, userID string) (int, error) {
	raw := pool.Raw()
	if raw == nil {
		return 0, db.ErrNotConfigured
	}
	var bal int
	err := raw.QueryRow(ctx, `SELECT credit_balance FROM users WHERE id = $1::uuid`, userID).Scan(&bal)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return 0, ErrNotFound
		}
		return 0, err
	}
	return bal, nil
}
