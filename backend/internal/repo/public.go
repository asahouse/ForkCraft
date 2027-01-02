package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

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
	       COALESCE(u.nickname, '')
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
			&excerptRaw, &item.Models, &item.AuthorName,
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
		if errors.Is(err, pgx.ErrNoRows) || isInvalidUUIDError(err) {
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
		if isInvalidUUIDError(err) {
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
			&excerptRaw, &item.Models, &item.AuthorName,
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

func isInvalidUUIDError(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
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

func likePattern(raw string) string {
	replacer := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + replacer.Replace(raw) + "%"
}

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
