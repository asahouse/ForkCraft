package repo

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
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
			&item.SourcePlatform, &item.SourceURL, &item.NodeCount, &item.ArtifactCount, &item.UpdatedAt, &item.CreatedAt,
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

func UpdateProjectMeta(ctx context.Context, pool *db.Pool, projectID, ownerID, title, category string, tags *[]string, summary *string) (*MyProjectItem, error) {
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" || utf8.RuneCountInString(cleanTitle) > 200 {
		return nil, errors.New("title must be between 1 and 200 characters")
	}
	cleanCat := strings.TrimSpace(category)
	if cleanCat != "" && cleanCat != "html_app" && cleanCat != "doc_report" && cleanCat != "image_gallery" {
		return nil, errors.New("invalid category")
	}
	var cleanSummary string
	if summary != nil {
		cleanSummary = strings.TrimSpace(*summary)
		if utf8.RuneCountInString(cleanSummary) > maxProjectSummaryRunes {
			return nil, errors.New("summary must be at most 500 characters")
		}
	}
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	setParts := []string{"title = $1", "updated_at = NOW()"}
	args := make([]any, 0, 6)
	args = append(args, cleanTitle)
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
		           updated_at, created_at`

	var item MyProjectItem
	err := raw.QueryRow(ctx, query, args...).Scan(
		&item.ID, &item.Slug, &item.Title, &item.Summary, &item.Category, &item.Tags, &item.Visibility,
		&item.SourcePlatform, &item.SourceURL, &item.NodeCount, &item.ArtifactCount, &item.UpdatedAt, &item.CreatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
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

const forkTitleSuffix = "（复刻）"

type forkArtifact struct {
	oldID         string
	artifactType  string
	title         string
	sourceCode    string
	ossURL        string
	meta          string
	safetyChecked bool
	createdAt     time.Time
}

type forkNode struct {
	oldID         string
	oldParentID   string
	branchLabel   string
	role          string
	content       string
	reasoning     string
	modelProvider string
	modelName     string
	modelFilingNo string
	tokenIn       int
	tokenOut      int
	costCredits   int
	estCostCNY    string
	ttftMS        int
	latencyMS     int
	evalScores    string
	artifactID    string
	createdAt     time.Time
}

// ForkProject deep-copies a public project (or one owned by newOwnerID) into a
// new private, pending-audit project inside a single transaction.
func ForkProject(ctx context.Context, pool *db.Pool, sourceProjectID, newOwnerID string) (projectID, slug string, err error) {
	return ForkProjectFromNode(ctx, pool, sourceProjectID, newOwnerID, "")
}

// ancestorPathNodes returns only the nodes on the path [root ... fromNodeID],
// ordered root-first. Parent chains are walked with a cycle guard; a missing
// target yields nil.
func ancestorPathNodes(nodes []forkNode, fromNodeID string) []forkNode {
	byID := make(map[string]int, len(nodes))
	for i, n := range nodes {
		byID[n.oldID] = i
	}
	start, ok := byID[fromNodeID]
	if !ok {
		return nil
	}
	path := make([]forkNode, 0, 8)
	seen := make(map[int]struct{}, 8)
	for idx := start; ; {
		if _, dup := seen[idx]; dup {
			break
		}
		seen[idx] = struct{}{}
		n := nodes[idx]
		path = append(path, n)
		if n.oldParentID == "" || n.oldParentID == n.oldID {
			break
		}
		pi, ok := byID[n.oldParentID]
		if !ok {
			break
		}
		idx = pi
	}
	for i, j := 0, len(path)-1; i < j; i, j = i+1, j-1 {
		path[i], path[j] = path[j], path[i]
	}
	return path
}

// ForkProjectFromNode clones a project. When fromNodeID is empty the entire
// project is deep-copied; otherwise only the ancestor path [root ... fromNodeID]
// and the artifacts referenced by those nodes are cloned, and the new project's
// default_node_id points at the cloned fromNodeID.
func ForkProjectFromNode(ctx context.Context, pool *db.Pool, sourceProjectID, newOwnerID, fromNodeID string) (projectID, slug string, err error) {
	raw := pool.Raw()
	if raw == nil {
		return "", "", db.ErrNotConfigured
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var (
		srcTitle       string
		srcSummary     string
		srcCategory    string
		srcTags        []string
		srcDefaultNode string
		srcPlatform    string
		srcURL         string
	)
	err = tx.QueryRow(ctx,
		`SELECT title, COALESCE(summary, ''), category, COALESCE(tags, '{}'),
		        COALESCE(default_node_id::text, ''),
		        COALESCE(NULLIF(source_platform, ''), 'manual'), COALESCE(source_url, '')
		 FROM projects
		 WHERE id = $1::uuid AND (visibility = 'public' OR owner_id = $2::uuid)`,
		sourceProjectID, newOwnerID,
	).Scan(&srcTitle, &srcSummary, &srcCategory, &srcTags, &srcDefaultNode, &srcPlatform, &srcURL)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return "", "", ErrNotFound
		}
		return "", "", err
	}
	if srcTags == nil {
		srcTags = []string{}
	}

	if fromNodeID != "" {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM conversation_nodes WHERE id = $1::uuid AND project_id = $2::uuid)`,
			fromNodeID, sourceProjectID,
		).Scan(&exists); err != nil {
			if isInvalidTextRepresentation(err) {
				return "", "", ErrNotFound
			}
			return "", "", err
		}
		if !exists {
			return "", "", ErrNotFound
		}
	}

	title := strings.TrimSpace(srcTitle)
	if !strings.HasSuffix(title, forkTitleSuffix) {
		title = truncateRunes(title, 200-utf8.RuneCountInString(forkTitleSuffix)) + forkTitleSuffix
	}

	newSlug, err := allocateForkSlug(ctx, tx, title)
	if err != nil {
		return "", "", err
	}

	var newProjectID string
	err = tx.QueryRow(ctx,
		`INSERT INTO projects (owner_id, forked_from_id, slug, title, summary, category, tags, visibility, audit_status, source_platform, source_url)
		 VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, 'private', 'pending', $8, $9)
		 RETURNING id::text`,
		newOwnerID, sourceProjectID, newSlug, title, srcSummary, srcCategory, srcTags,
		sanitizeSourcePlatform(srcPlatform), sanitizeSourceURL(srcURL),
	).Scan(&newProjectID)
	if err != nil {
		return "", "", err
	}

	nodeRows, err := tx.Query(ctx,
		`SELECT id::text, COALESCE(parent_id::text, ''), COALESCE(branch_label, 'main'), role, content,
		        COALESCE(reasoning, ''), COALESCE(model_provider, ''), COALESCE(model_name, ''),
		        COALESCE(model_filing_no, ''), COALESCE(token_in, 0), COALESCE(token_out, 0),
		        COALESCE(cost_credits, 0), COALESCE(est_cost_cny, 0)::text,
		        COALESCE(ttft_ms, 0), COALESCE(latency_ms, 0), COALESCE(eval_scores::text, ''),
		        COALESCE(artifact_id::text, ''), created_at
		 FROM conversation_nodes
		 WHERE project_id = $1::uuid
		 ORDER BY created_at ASC, id ASC`,
		sourceProjectID,
	)
	if err != nil {
		return "", "", err
	}
	nodes := make([]forkNode, 0, 16)
	for nodeRows.Next() {
		var n forkNode
		if err := nodeRows.Scan(
			&n.oldID, &n.oldParentID, &n.branchLabel, &n.role, &n.content,
			&n.reasoning, &n.modelProvider, &n.modelName, &n.modelFilingNo,
			&n.tokenIn, &n.tokenOut, &n.costCredits, &n.estCostCNY,
			&n.ttftMS, &n.latencyMS, &n.evalScores, &n.artifactID, &n.createdAt,
		); err != nil {
			nodeRows.Close()
			return "", "", err
		}
		nodes = append(nodes, n)
	}
	if err := nodeRows.Err(); err != nil {
		nodeRows.Close()
		return "", "", err
	}
	nodeRows.Close()

	if fromNodeID != "" {
		nodes = ancestorPathNodes(nodes, fromNodeID)
		if len(nodes) == 0 {
			return "", "", ErrNotFound
		}
	}

	byOldID := make(map[string]int, len(nodes))
	for i, n := range nodes {
		byOldID[n.oldID] = i
	}
	children := make([][]int, len(nodes))
	roots := make([]int, 0)
	for i, n := range nodes {
		if n.oldParentID == "" || n.oldParentID == n.oldID {
			roots = append(roots, i)
			continue
		}
		pi, ok := byOldID[n.oldParentID]
		if !ok {
			// Orphan whose parent is missing: treat as a root.
			roots = append(roots, i)
			continue
		}
		children[pi] = append(children[pi], i)
	}
	order := make([]int, 0, len(nodes))
	visited := make([]bool, len(nodes))
	queue := append([]int{}, roots...)
	for head := 0; head < len(queue); head++ {
		i := queue[head]
		if visited[i] {
			continue
		}
		visited[i] = true
		order = append(order, i)
		queue = append(queue, children[i]...)
	}
	// Remaining nodes (cycles) fall back to orphan roots so the clone never fails.
	for i := range nodes {
		if !visited[i] {
			visited[i] = true
			order = append(order, i)
		}
	}

	referencedArtifacts := make(map[string]struct{}, len(nodes))
	for _, n := range nodes {
		if n.artifactID != "" {
			referencedArtifacts[n.artifactID] = struct{}{}
		}
	}

	artRows, err := tx.Query(ctx,
		`SELECT id::text, artifact_type, COALESCE(title, ''), COALESCE(source_code, ''),
		        COALESCE(oss_url, ''), COALESCE(meta::text, ''), safety_checked, created_at
		 FROM artifacts
		 WHERE project_id = $1::uuid
		 ORDER BY created_at ASC, id ASC`,
		sourceProjectID,
	)
	if err != nil {
		return "", "", err
	}
	artifacts := make([]forkArtifact, 0, 8)
	for artRows.Next() {
		var a forkArtifact
		if err := artRows.Scan(
			&a.oldID, &a.artifactType, &a.title, &a.sourceCode,
			&a.ossURL, &a.meta, &a.safetyChecked, &a.createdAt,
		); err != nil {
			artRows.Close()
			return "", "", err
		}
		if fromNodeID != "" {
			if _, ok := referencedArtifacts[a.oldID]; !ok {
				continue
			}
		}
		artifacts = append(artifacts, a)
	}
	if err := artRows.Err(); err != nil {
		artRows.Close()
		return "", "", err
	}
	artRows.Close()

	artifactIDs := make(map[string]string, len(artifacts))
	for _, a := range artifacts {
		var titleParam, ossParam, metaParam any
		if t := truncateRunes(strings.TrimSpace(a.title), 200); t != "" {
			titleParam = t
		}
		if strings.TrimSpace(a.ossURL) != "" {
			ossParam = a.ossURL
		}
		if a.meta != "" && json.Valid([]byte(a.meta)) {
			metaParam = a.meta
		}
		var newArtID string
		err := tx.QueryRow(ctx,
			`INSERT INTO artifacts (project_id, artifact_type, title, source_code, oss_url, meta, safety_checked, created_at)
			 VALUES ($1::uuid, $2, $3, $4, $5, $6::jsonb, $7, $8)
			 RETURNING id::text`,
			newProjectID, a.artifactType, titleParam, a.sourceCode, ossParam, metaParam, a.safetyChecked, a.createdAt,
		).Scan(&newArtID)
		if err != nil {
			return "", "", err
		}
		artifactIDs[a.oldID] = newArtID
	}

	nodeIDs := make(map[string]string, len(nodes))
	for _, idx := range order {
		n := nodes[idx]
		var parentParam any
		if n.oldParentID != "" {
			if mapped, ok := nodeIDs[n.oldParentID]; ok {
				parentParam = mapped
			}
		}
		var artifactParam any
		if n.artifactID != "" {
			if mapped, ok := artifactIDs[n.artifactID]; ok {
				artifactParam = mapped
			}
		}
		var evalParam any
		if n.evalScores != "" && json.Valid([]byte(n.evalScores)) {
			evalParam = n.evalScores
		}
		branch := truncateRunes(strings.TrimSpace(n.branchLabel), 64)
		if branch == "" {
			branch = "main"
		}
		var newNodeID string
		err := tx.QueryRow(ctx,
			`INSERT INTO conversation_nodes
			 (project_id, parent_id, branch_label, role, content, reasoning,
			  model_provider, model_name, model_filing_no,
			  token_in, token_out, cost_credits, est_cost_cny, ttft_ms, latency_ms,
			  eval_scores, artifact_id, created_at)
			 VALUES ($1::uuid, $2::uuid, $3, $4, $5, $6, $7, $8, $9,
			         $10, $11, $12, $13::numeric, $14, $15, $16::jsonb, $17::uuid, $18)
			 RETURNING id::text`,
			newProjectID, parentParam, branch, n.role, n.content,
			nullableString(n.reasoning), nullableString(n.modelProvider),
			nullableString(n.modelName), nullableString(n.modelFilingNo),
			n.tokenIn, n.tokenOut, n.costCredits, n.estCostCNY,
			nullableInt(int64(n.ttftMS)), nullableInt(int64(n.latencyMS)),
			evalParam, artifactParam, n.createdAt,
		).Scan(&newNodeID)
		if err != nil {
			return "", "", err
		}
		nodeIDs[n.oldID] = newNodeID
	}

	defaultSource := srcDefaultNode
	if fromNodeID != "" {
		defaultSource = fromNodeID
	}
	if defaultSource != "" {
		if newDefault, ok := nodeIDs[defaultSource]; ok {
			if _, err := tx.Exec(ctx,
				`UPDATE projects SET default_node_id = $1::uuid, updated_at = NOW() WHERE id = $2::uuid`,
				newDefault, newProjectID,
			); err != nil {
				return "", "", err
			}
		}
	}

	if _, err := tx.Exec(ctx,
		`UPDATE projects SET fork_count = fork_count + 1 WHERE id = $1::uuid`,
		sourceProjectID,
	); err != nil {
		return "", "", err
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return newProjectID, newSlug, nil
}

func allocateForkSlug(ctx context.Context, tx pgx.Tx, title string) (string, error) {
	base := slugBase(title)
	if base == "" {
		base = defaultSlugBase
	}
	for attempt := 0; attempt < 5; attempt++ {
		slug := base + "-fork-" + randomForkHex()
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE slug = $1)`, slug).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
	}
	return "", errors.New("failed to allocate unique slug")
}

func randomForkHex() string {
	buf := make([]byte, 3)
	if _, err := rand.Read(buf); err != nil {
		seed := uint64(time.Now().UnixNano())
		for i := range buf {
			seed = seed*6364136223846793005 + 1442695040888963407
			buf[i] = byte(seed >> 33)
		}
	}
	return hex.EncodeToString(buf)
}
