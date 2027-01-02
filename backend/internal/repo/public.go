// 模块职责：公开侧只读查询（探索列表 / 创作者主页 / 项目详情）与浏览量原子自增。
// 调用链路：handler/public.go（GET /api/v1/public/*）→ 本文件 → PostgreSQL
//
//	projects / conversation_nodes / artifacts / users（仅 SELECT + view_count UPDATE）。
//
// 关键不变量 / 安全边界：
//   - 公开列表恒定过滤 visibility='public' AND audit_status='approved'（机审通过
//     才可见）；GetProjectBySlug 本身不判可见性，由 handler 把关（私有仅 owner）。
//   - 用户表只取 nickname 等公开字段，绝不 SELECT email / password_hash。
//   - artifacts.safety_checked 翻 TRUE 只发生在发布事务内（projects.go）：内容
//     定稿与其审计标记必须同事务提交，杜绝"已公开但产物未过审"的中间态。
//   - 浏览去重在 handler.shouldCountView（进程内 map：同项目同 IP 5 分钟窗口，
//     IP 截断 64 字节、容量软清 + 硬上限防伪造 IP 洪泛撑爆内存）；本文件只负责
//     原子 +1，且 WHERE 限定 public，私有项目不计数。
package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/db"
)

const (
	DefaultExplorePageSize = 12
	MaxExplorePageSize     = 48
	maxExcerptRunes        = 160
)

// ExploreFilter holds validated query filters for GET /api/v1/public/explore.
type ExploreFilter struct {
	Category string
	Model    string
	Query    string
	Tag      string
	Sort     string
	Page     int
	PageSize int
}

// ExploreItem is the public card payload for the explore listing.
type ExploreItem struct {
	ID             string   `json:"id"`
	Slug           string   `json:"slug"`
	Title          string   `json:"title"`
	Summary        string   `json:"summary"`
	Category       string   `json:"category"`
	Tags           []string `json:"tags"`
	CoverImageURL  string   `json:"cover_image_url,omitempty"`
	IsVerified     bool     `json:"is_verified"`
	ViewCount      int      `json:"view_count"`
	ForkCount      int      `json:"fork_count"`
	PrimaryModel   string   `json:"primary_model"`
	PrimaryCostCNY float64  `json:"primary_cost_cny"`
	HasHTML        bool     `json:"has_html"`
	HasDoc         bool     `json:"has_doc"`
	HasCompare     bool     `json:"has_compare"`
	Excerpt        string   `json:"excerpt"`
	Models         []string `json:"models,omitempty"`
	AuthorName     string   `json:"author_name,omitempty"`
	AuthorID       string   `json:"author_id,omitempty"`
}

// ExploreResult is the paginated explore payload.
type ExploreResult struct {
	Items          []ExploreItem  `json:"items"`
	Total          int            `json:"total"`
	Page           int            `json:"page"`
	PageSize       int            `json:"page_size"`
	CategoryCounts map[string]int `json:"category_counts"`
}

// CreatorProfile is the public creator profile payload for GET /api/v1/public/creators/{id}.
type CreatorProfile struct {
	ID                 string        `json:"id"`
	Nickname           string        `json:"nickname"`
	CreatedAt          time.Time     `json:"created_at"`
	PublicProjectCount int           `json:"public_project_count"`
	TotalViews         int           `json:"total_views"`
	TotalForks         int           `json:"total_forks"`
	Items              []ExploreItem `json:"items"`
}

// ForkedFromRef points to the public/own parent project a fork was created from.
type ForkedFromRef struct {
	Slug  string `json:"slug"`
	Title string `json:"title"`
}

// ProjectDetail returns everything needed by the public project SSR page.
type ProjectDetail struct {
	ID                string            `json:"id"`
	OwnerID           string            `json:"owner_id"`
	OwnerNickname     string            `json:"owner_nickname,omitempty"`
	Slug              string            `json:"slug"`
	Title             string            `json:"title"`
	Summary           string            `json:"summary"`
	Category          string            `json:"category"`
	Tags              []string          `json:"tags"`
	Visibility        string            `json:"visibility"`
	AuditStatus       string            `json:"audit_status"`
	IsVerified        bool              `json:"is_verified"`
	CoverImageURL     string            `json:"cover_image_url,omitempty"`
	DefaultNodeID     string            `json:"default_node_id,omitempty"`
	ViewCount         int               `json:"view_count"`
	ForkCount         int               `json:"fork_count"`
	CreatedAt         time.Time         `json:"created_at"`
	UpdatedAt         time.Time         `json:"updated_at"`
	ConversationNodes []ProjectNode     `json:"conversation_nodes"`
	Artifacts         []ProjectArtifact `json:"artifacts"`
	ModelFilings      []ModelFiling     `json:"model_filings"`
	ForkedFrom        *ForkedFromRef    `json:"forked_from,omitempty"`
}

type ProjectNode struct {
	ID            string          `json:"id"`
	ParentID      string          `json:"parent_id,omitempty"`
	BranchLabel   string          `json:"branch_label"`
	Role          string          `json:"role"`
	Content       string          `json:"content"`
	Reasoning     string          `json:"reasoning,omitempty"`
	ModelProvider string          `json:"model_provider,omitempty"`
	ModelName     string          `json:"model_name,omitempty"`
	ModelFilingNo string          `json:"model_filing_no,omitempty"`
	TokenIn       int             `json:"token_in"`
	TokenOut      int             `json:"token_out"`
	CostCredits   int             `json:"cost_credits"`
	EstCostCNY    float64         `json:"est_cost_cny"`
	TTFTMs        int             `json:"ttft_ms,omitempty"`
	LatencyMs     int             `json:"latency_ms,omitempty"`
	EvalScores    json.RawMessage `json:"eval_scores,omitempty"`
	ArtifactID    string          `json:"artifact_id,omitempty"`
	CreatedAt     time.Time       `json:"created_at"`
}

type ProjectArtifact struct {
	ID            string          `json:"id"`
	ArtifactType  string          `json:"artifact_type"`
	Title         string          `json:"title,omitempty"`
	SourceCode    string          `json:"source_code,omitempty"`
	OSSURL        string          `json:"oss_url,omitempty"`
	Meta          json.RawMessage `json:"meta,omitempty"`
	SafetyChecked bool            `json:"safety_checked"`
	CreatedAt     time.Time       `json:"created_at"`
	SandboxURL    string          `json:"sandbox_url,omitempty"`
}

type ModelFiling struct {
	ModelName     string `json:"model_name"`
	ModelFilingNo string `json:"model_filing_no"`
	Provider      string `json:"-"`
}

func normalizeExplorePagination(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = DefaultExplorePageSize
	}
	if pageSize > MaxExplorePageSize {
		pageSize = MaxExplorePageSize
	}
	return page, pageSize
}

// buildExploreWhere is shared by the COUNT(*) query and the paginated data query
// so the total and page items always match the same visibility, audit and filter conditions.
// 两条基础过滤（public + approved）硬编码在切片首位，用户过滤只能追加收紧，
// 不存在绕过审核状态列出私有/待审项目的参数组合；全部走 $n 占位符，无 SQL 拼接注入面。
func buildExploreWhere(filter ExploreFilter) (string, []any) {
	where := []string{"p.visibility = 'public'", "p.audit_status = 'approved'"}
	args := make([]any, 0, 4)

	if category := strings.TrimSpace(filter.Category); category != "" {
		args = append(args, category)
		where = append(where, "p.category = $"+itoa(len(args)))
	}
	if q := strings.TrimSpace(filter.Query); q != "" {
		args = append(args, likePattern(q))
		placeholder := "$" + itoa(len(args))
		where = append(where, "(p.title ILIKE "+placeholder+" OR COALESCE(p.summary, '') ILIKE "+placeholder+")")
	}
	if model := strings.TrimSpace(filter.Model); model != "" {
		args = append(args, likePattern(model))
		placeholder := "$" + itoa(len(args))
		where = append(where, "EXISTS (SELECT 1 FROM conversation_nodes mn WHERE mn.project_id = p.id AND mn.model_name ILIKE "+placeholder+")")
	}
	if tag := normalizeTagFilter(filter.Tag); tag != "" {
		args = append(args, tag)
		placeholder := "$" + itoa(len(args))
		where = append(where, placeholder+" = ANY(p.tags)")
	}

	return strings.Join(where, " AND "), args
}

func normalizeTagFilter(raw string) string {
	tag := strings.TrimSpace(raw)
	tag = strings.TrimSpace(strings.TrimLeft(tag, "#"))
	return tag
}

// exploreOrderSQL always ends with p.id DESC so pagination is deterministic when
// sort keys (view_count, fork_count, created_at) tie across rows.
// 尾键唯一（id DESC）保证并列行的全序稳定，否则 LIMIT/OFFSET 翻页会重复或丢行。
func exploreOrderSQL(sortKey string) string {
	switch strings.ToLower(strings.TrimSpace(sortKey)) {
	case "hot":
		return "p.view_count DESC, p.is_verified DESC, p.created_at DESC, p.id DESC"
	case "forks":
		return "p.fork_count DESC, p.created_at DESC, p.id DESC"
	case "new":
		return "p.created_at DESC, p.id DESC"
	default:
		return "p.is_verified DESC, p.view_count DESC, p.created_at DESC, p.id DESC"
	}
}

// exploreItemSQL selects the ExploreItem columns plus joins shared by the explore
// listing and the public creator profile; callers append WHERE / ORDER BY clauses.
// 卡片投影一次取齐：两个 LATERAL 子查询分别取"首个带模型的 assistant 节点"
// （主模型 + 估算成本）与"首条 user 消息"（摘要兜底）；EXISTS / COUNT DISTINCT
// 派生 has_html / has_doc / has_compare 徽标，避免 N+1 往返。
const exploreItemSQL = `SELECT p.id::text, p.slug, p.title, COALESCE(p.summary, ''), p.category,
	       COALESCE(p.tags, '{}'),
	       COALESCE(p.cover_image_url, ''), p.is_verified, p.view_count, p.fork_count,
	       COALESCE(pn.model_name, ''), COALESCE(pn.est_cost_cny, 0)::float8,
	       EXISTS (SELECT 1 FROM artifacts a WHERE a.project_id = p.id AND a.artifact_type = 'html'),
	       (p.category = 'doc_report' OR EXISTS (
	           SELECT 1 FROM artifacts a2
	           WHERE a2.project_id = p.id AND a2.artifact_type IN ('markdown', 'mermaid')
	       )),
	       (SELECT COUNT(DISTINCT n3.model_name)
	          FROM conversation_nodes n3
	         WHERE n3.project_id = p.id
	           AND n3.model_name IS NOT NULL
	           AND n3.model_name <> '') >= 2,
	       COALESCE(NULLIF(un.content, ''), COALESCE(p.summary, '')),
	       COALESCE((
	           SELECT array_agg(DISTINCT n4.model_name)
	             FROM conversation_nodes n4
	            WHERE n4.project_id = p.id
	              AND n4.model_name IS NOT NULL
	              AND n4.model_name <> ''
	       ), '{}'::text[]),
	       COALESCE(u.nickname, ''),
	       COALESCE(p.owner_id::text, '')
	FROM projects p
	LEFT JOIN users u ON u.id = p.owner_id
	LEFT JOIN LATERAL (
	    SELECT n.model_name, n.est_cost_cny
	      FROM conversation_nodes n
	     WHERE n.project_id = p.id
	       AND n.role = 'assistant'
	       AND n.model_name IS NOT NULL
	       AND n.model_name <> ''
	     ORDER BY n.created_at ASC, n.id ASC
	     LIMIT 1
	) pn ON TRUE
	LEFT JOIN LATERAL (
	    SELECT n2.content
	      FROM conversation_nodes n2
	     WHERE n2.project_id = p.id
	       AND n2.role = 'user'
	     ORDER BY n2.created_at ASC, n2.id ASC
	     LIMIT 1
	) un ON TRUE`

// ListExplore returns only approved public projects, ordered by the requested sort.
// 只读流程：COUNT 与分页数据复用同一 WHERE（总数与页内容口径一致），
// 无需事务；类别计数同样限定 public+approved，与列表口径对齐。
func ListExplore(ctx context.Context, pool *db.Pool, filter ExploreFilter) (*ExploreResult, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	page, pageSize := normalizeExplorePagination(filter.Page, filter.PageSize)
	whereSQL, args := buildExploreWhere(filter)
	orderSQL := exploreOrderSQL(filter.Sort)

	var total int
	if err := raw.QueryRow(ctx,
		`SELECT COUNT(*) FROM projects p WHERE `+whereSQL, args...,
	).Scan(&total); err != nil {
		return nil, err
	}

	limitPlaceholder := "$" + itoa(len(args)+1)
	offsetPlaceholder := "$" + itoa(len(args)+2)
	listArgs := append(append([]any{}, args...), pageSize, (page-1)*pageSize)

	listSQL := exploreItemSQL + `
	WHERE ` + whereSQL + `
	ORDER BY ` + orderSQL + `
	LIMIT ` + limitPlaceholder + ` OFFSET ` + offsetPlaceholder

	rows, err := raw.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]ExploreItem, 0, pageSize)
	for rows.Next() {
		var (
			item       ExploreItem
			excerptRaw string
		)
		if err := rows.Scan(
			&item.ID, &item.Slug, &item.Title, &item.Summary, &item.Category, &item.Tags,
			&item.CoverImageURL, &item.IsVerified, &item.ViewCount, &item.ForkCount,
			&item.PrimaryModel, &item.PrimaryCostCNY,
			&item.HasHTML, &item.HasDoc, &item.HasCompare,
			&excerptRaw, &item.Models, &item.AuthorName, &item.AuthorID,
		); err != nil {
			return nil, err
		}
		item.Excerpt = buildExcerpt(excerptRaw)
		if item.Models == nil {
			item.Models = []string{}
		}
		if item.Tags == nil {
			item.Tags = []string{}
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	counts, err := loadExploreCategoryCounts(ctx, raw)
	if err != nil {
		return nil, err
	}

	return &ExploreResult{
		Items:          items,
		Total:          total,
		Page:           page,
		PageSize:       pageSize,
		CategoryCounts: counts,
	}, nil
}

// GetPublicCreator loads a creator's public profile and their approved public projects.
// The user query never selects email or password_hash.
func GetPublicCreator(ctx context.Context, pool *db.Pool, creatorID string) (*CreatorProfile, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	var profile CreatorProfile
	err := raw.QueryRow(ctx,
		`SELECT id::text, nickname, created_at FROM users WHERE id = $1::uuid`,
		creatorID,
	).Scan(&profile.ID, &profile.Nickname, &profile.CreatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}

	rows, err := raw.Query(ctx,
		exploreItemSQL+`
		WHERE p.owner_id = $1::uuid
		  AND p.visibility = 'public'
		  AND p.audit_status = 'approved'
		ORDER BY p.updated_at DESC, p.id DESC`,
		creatorID,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer rows.Close()

	items := make([]ExploreItem, 0, 12)
	for rows.Next() {
		var (
			item       ExploreItem
			excerptRaw string
		)
		if err := rows.Scan(
			&item.ID, &item.Slug, &item.Title, &item.Summary, &item.Category, &item.Tags,
			&item.CoverImageURL, &item.IsVerified, &item.ViewCount, &item.ForkCount,
			&item.PrimaryModel, &item.PrimaryCostCNY,
			&item.HasHTML, &item.HasDoc, &item.HasCompare,
			&excerptRaw, &item.Models, &item.AuthorName, &item.AuthorID,
		); err != nil {
			return nil, err
		}
		item.Excerpt = buildExcerpt(excerptRaw)
		if item.Models == nil {
			item.Models = []string{}
		}
		if item.Tags == nil {
			item.Tags = []string{}
		}
		profile.PublicProjectCount++
		profile.TotalViews += item.ViewCount
		profile.TotalForks += item.ForkCount
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	profile.Items = items

	return &profile, nil
}

func loadExploreCategoryCounts(ctx context.Context, q queryer) (map[string]int, error) {
	rows, err := q.Query(ctx,
		`SELECT category, COUNT(*) FROM projects
		 WHERE visibility = 'public' AND audit_status = 'approved'
		 GROUP BY category`,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	found := make(map[string]int, 4)
	for rows.Next() {
		var (
			category string
			count    int
		)
		if err := rows.Scan(&category, &count); err != nil {
			return nil, err
		}
		found[category] = count
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return buildCategoryCounts(found), nil
}

// buildCategoryCounts 固定四个类别桶：未知/脏类别只计入 all 不单列，
// 保证前端 tab 集合稳定，不被数据库中的异常 category 值撑爆。
func buildCategoryCounts(found map[string]int) map[string]int {
	counts := map[string]int{
		"all":           0,
		"html_app":      0,
		"doc_report":    0,
		"image_gallery": 0,
	}
	total := 0
	for category, count := range found {
		if count <= 0 {
			continue
		}
		total += count
		if _, known := counts[category]; known && category != "all" {
			counts[category] = count
		}
	}
	counts["all"] = total
	return counts
}

// GetProjectBySlug loads project detail, ordered conversation nodes, artifacts
// and deduplicated model filing records. Visibility enforcement is the caller's job.
// 定位兼容 slug 与 UUID 两种形式（WHERE p.slug = $1 OR p.id::text = $1）；
// 本函数对私有项目同样返回数据，handler 必须先校验 owner/公开态再输出。
func GetProjectBySlug(ctx context.Context, pool *db.Pool, slug string) (*ProjectDetail, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	var detail ProjectDetail
	var forkedFromID string
	err := raw.QueryRow(ctx,
		`SELECT p.id::text, p.owner_id::text, COALESCE(u.nickname, ''), p.slug, p.title, COALESCE(p.summary, ''), p.category,
		        COALESCE(p.tags, '{}'),
		        p.visibility, p.audit_status, p.is_verified, COALESCE(p.cover_image_url, ''),
		        COALESCE(p.default_node_id::text, ''), p.view_count, p.fork_count,
		        p.created_at, p.updated_at, COALESCE(p.forked_from_id::text, '')
		 FROM projects p
		 LEFT JOIN users u ON u.id = p.owner_id
		 WHERE p.slug = $1 OR p.id::text = $1`,
		slug,
	).Scan(
		&detail.ID, &detail.OwnerID, &detail.OwnerNickname, &detail.Slug, &detail.Title, &detail.Summary, &detail.Category,
		&detail.Tags,
		&detail.Visibility, &detail.AuditStatus, &detail.IsVerified, &detail.CoverImageURL,
		&detail.DefaultNodeID, &detail.ViewCount, &detail.ForkCount,
		&detail.CreatedAt, &detail.UpdatedAt, &forkedFromID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if detail.Tags == nil {
		detail.Tags = []string{}
	}

	// fork 血缘（forked_from_id）只在父项目公开、或父项目同属当前 owner 时
	// 才返回标题/slug，防止借血缘引用泄露他人私有项目的存在与标题；
	// 父项目不可见时静默省略（ErrNoRows），不阻断详情页。
	if forkedFromID != "" {
		var parent ForkedFromRef
		err := raw.QueryRow(ctx,
			`SELECT slug, title FROM projects
			 WHERE id = $1::uuid AND (visibility = 'public' OR owner_id = NULLIF($2, '')::uuid)`,
			forkedFromID, detail.OwnerID,
		).Scan(&parent.Slug, &parent.Title)
		if err == nil {
			detail.ForkedFrom = &parent
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}

	nodes, err := getProjectNodes(ctx, raw, detail.ID)
	if err != nil {
		return nil, err
	}
	detail.ConversationNodes = nodes

	artifacts, err := getProjectArtifacts(ctx, raw, detail.ID)
	if err != nil {
		return nil, err
	}
	detail.Artifacts = artifacts

	filings, err := getProjectModelFilings(ctx, raw, detail.ID)
	if err != nil {
		return nil, err
	}
	detail.ModelFilings = filings

	return &detail, nil
}

type queryer interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}

// getProjectNodes 按 created_at ASC, id ASC 输出稳定时序（同秒创建以 id 破平局）。
// eval_scores 以 text 取出后做 json.Valid 校验：坏 JSON 直接丢弃该字段，
// 而不是让 json.RawMessage 在响应序列化时炸掉整页。
func getProjectNodes(ctx context.Context, q queryer, projectID string) ([]ProjectNode, error) {
	rows, err := q.Query(ctx,
		`SELECT id::text, COALESCE(parent_id::text, ''), branch_label, role, content,
		        COALESCE(reasoning, ''), COALESCE(model_provider, ''), COALESCE(model_name, ''),
		        COALESCE(model_filing_no, ''), COALESCE(token_in, 0), COALESCE(token_out, 0),
		        COALESCE(cost_credits, 0), COALESCE(est_cost_cny, 0)::float8,
		        COALESCE(ttft_ms, 0), COALESCE(latency_ms, 0),
		        COALESCE(eval_scores::text, ''), COALESCE(artifact_id::text, ''), created_at
		 FROM conversation_nodes
		 WHERE project_id = $1::uuid
		 ORDER BY created_at ASC, id ASC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	nodes := make([]ProjectNode, 0, 16)
	for rows.Next() {
		var (
			node     ProjectNode
			evalText string
		)
		if err := rows.Scan(
			&node.ID, &node.ParentID, &node.BranchLabel, &node.Role, &node.Content,
			&node.Reasoning, &node.ModelProvider, &node.ModelName, &node.ModelFilingNo,
			&node.TokenIn, &node.TokenOut, &node.CostCredits, &node.EstCostCNY,
			&node.TTFTMs, &node.LatencyMs, &evalText, &node.ArtifactID, &node.CreatedAt,
		); err != nil {
			return nil, err
		}
		if strings.TrimSpace(evalText) != "" && json.Valid([]byte(evalText)) {
			node.EvalScores = json.RawMessage(evalText)
		}
		nodes = append(nodes, node)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return nodes, nil
}

// getProjectArtifacts 同 getProjectNodes：meta 经 json.Valid 过滤后才作为
// RawMessage 输出；safety_checked 原样透出，供前端/handler 决定渲染策略。
func getProjectArtifacts(ctx context.Context, q queryer, projectID string) ([]ProjectArtifact, error) {
	rows, err := q.Query(ctx,
		`SELECT id::text, artifact_type, COALESCE(title, ''), COALESCE(source_code, ''),
		        COALESCE(oss_url, ''), COALESCE(meta::text, ''), safety_checked, created_at
		 FROM artifacts
		 WHERE project_id = $1::uuid
		 ORDER BY created_at ASC, id ASC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	artifacts := make([]ProjectArtifact, 0, 8)
	for rows.Next() {
		var (
			art      ProjectArtifact
			metaText string
		)
		if err := rows.Scan(
			&art.ID, &art.ArtifactType, &art.Title, &art.SourceCode,
			&art.OSSURL, &metaText, &art.SafetyChecked, &art.CreatedAt,
		); err != nil {
			return nil, err
		}
		if strings.TrimSpace(metaText) != "" && json.Valid([]byte(metaText)) {
			art.Meta = json.RawMessage(metaText)
		}
		artifacts = append(artifacts, art)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return artifacts, nil
}

// getProjectModelFilings 按 (model_name, filing_no) GROUP BY 去重，
// 供详情页展示模型备案信息（合规要求）；Provider 取 MIN 仅为确定性取值，
// 且 json:"-" 不对外输出。
func getProjectModelFilings(ctx context.Context, q queryer, projectID string) ([]ModelFiling, error) {
	rows, err := q.Query(ctx,
		`SELECT model_name, COALESCE(model_filing_no, ''), COALESCE(MIN(COALESCE(model_provider, '')), '')
		 FROM conversation_nodes
		 WHERE project_id = $1::uuid
		   AND model_name IS NOT NULL
		   AND model_name <> ''
		 GROUP BY model_name, COALESCE(model_filing_no, '')
		 ORDER BY model_name ASC, COALESCE(model_filing_no, '') ASC`,
		projectID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	filings := make([]ModelFiling, 0, 4)
	for rows.Next() {
		var f ModelFiling
		if err := rows.Scan(&f.ModelName, &f.ModelFilingNo, &f.Provider); err != nil {
			return nil, err
		}
		filings = append(filings, f)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return filings, nil
}

func buildExcerpt(raw string) string {
	cleaned := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
	if cleaned == "" {
		return ""
	}
	runes := []rune(cleaned)
	if len(runes) <= maxExcerptRunes {
		return cleaned
	}
	return string(runes[:maxExcerptRunes]) + "…"
}

// IncrementProjectViews increments a public project's view counter by 1.
// 单条 UPDATE 原子自增（无"读-改-写"竞态）；WHERE 限定 visibility='public'，
// 私有项目即使被直接调用也不计数。防刷去重由 handler.shouldCountView 在调用前完成。
func IncrementProjectViews(ctx context.Context, pool *db.Pool, projectID string) error {
	raw := pool.Raw()
	if raw == nil {
		return db.ErrNotConfigured
	}
	_, err := raw.Exec(ctx,
		`UPDATE projects
		 SET view_count = view_count + 1
		 WHERE id = $1::uuid AND visibility = 'public'`,
		projectID,
	)
	return err
}

// likePattern 转义 \ % _ 三个 LIKE 元字符，用户输入只作字面子串匹配，
// 防止 "%" 之类输入变成全匹配通配符（结果失真 + 全表扫描）。
func likePattern(raw string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(raw) + "%"
}

// itoa 仅用于拼接 $n 占位符序号（内部整数，非用户输入），避免引入 strconv 依赖。
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
