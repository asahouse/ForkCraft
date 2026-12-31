package repo

import (
	"context"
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
// marks the project as approved by moderation.
func UpdateProjectVisibility(ctx context.Context, pool *db.Pool, projectID, visibility string) error {
	raw := pool.Raw()
	if raw == nil {
		return db.ErrNotConfigured
	}

	var (
		tag pgconn.CommandTag
		err error
	)
	if visibility == VisibilityPublic {
		tag, err = raw.Exec(ctx,
			`UPDATE projects
			 SET visibility = $1, audit_status = 'approved', updated_at = NOW()
			 WHERE id = $2::uuid`,
			visibility, projectID,
		)
	} else {
		tag, err = raw.Exec(ctx,
			`UPDATE projects
			 SET visibility = $1, updated_at = NOW()
			 WHERE id = $2::uuid`,
			visibility, projectID,
		)
	}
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
	Category       string    `json:"category"`
	Tags           []string  `json:"tags"`
	Visibility     string    `json:"visibility"`
	SourcePlatform string    `json:"source_platform"`
	NodeCount      int       `json:"node_count"`
	ArtifactCount  int       `json:"artifact_count"`
	UpdatedAt      time.Time `json:"updated_at"`
	CreatedAt      time.Time `json:"created_at"`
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
		SELECT p.id::text, p.slug, p.title, p.category, COALESCE(p.tags, '{}'), p.visibility,
		       COALESCE((SELECT n.model_name FROM conversation_nodes n WHERE n.project_id = p.id AND n.model_name IS NOT NULL AND n.model_name <> '' ORDER BY n.created_at DESC LIMIT 1), '手动导入') AS source_platform,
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
			&item.ID, &item.Slug, &item.Title, &item.Category, &item.Tags, &item.Visibility,
			&item.SourcePlatform, &item.NodeCount, &item.ArtifactCount, &item.UpdatedAt, &item.CreatedAt,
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

func UpdateProjectMeta(ctx context.Context, pool *db.Pool, projectID, ownerID, title, category string, tags *[]string) (*MyProjectItem, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}
	cleanTitle := strings.TrimSpace(title)
	if cleanTitle == "" || utf8.RuneCountInString(cleanTitle) > 200 {
		return nil, errors.New("title must be between 1 and 200 characters")
	}
	cleanCat := strings.TrimSpace(category)
	if cleanCat != "" && cleanCat != "html_app" && cleanCat != "doc_report" && cleanCat != "image_gallery" {
		return nil, errors.New("invalid category")
	}

	setParts := []string{"title = $1", "updated_at = NOW()"}
	args := make([]any, 0, 5)
	args = append(args, cleanTitle)
	if cleanCat != "" {
		args = append(args, cleanCat)
		setParts = append(setParts, "category = $"+itoa(len(args)))
	}
	if tags != nil {
		args = append(args, NormalizeTags(*tags))
		setParts = append(setParts, "tags = $"+itoa(len(args)))
	}
	args = append(args, projectID, ownerID)
	idPlaceholder := "$" + itoa(len(args)-1)
	ownerPlaceholder := "$" + itoa(len(args))

	query := `UPDATE projects
		 SET ` + strings.Join(setParts, ", ") + `
		 WHERE id = ` + idPlaceholder + `::uuid AND owner_id = ` + ownerPlaceholder + `::uuid
		 RETURNING id::text, slug, title, category, COALESCE(tags, '{}'), visibility,
		           COALESCE((SELECT n.model_name FROM conversation_nodes n WHERE n.project_id = projects.id AND n.model_name IS NOT NULL AND n.model_name <> '' ORDER BY n.created_at DESC LIMIT 1), '手动导入'),
		           COALESCE((SELECT COUNT(*) FROM conversation_nodes n WHERE n.project_id = projects.id), 0),
		           COALESCE((SELECT COUNT(*) FROM artifacts a WHERE a.project_id = projects.id), 0),
		           updated_at, created_at`

	var item MyProjectItem
	err := raw.QueryRow(ctx, query, args...).Scan(
		&item.ID, &item.Slug, &item.Title, &item.Category, &item.Tags, &item.Visibility,
		&item.SourcePlatform, &item.NodeCount, &item.ArtifactCount, &item.UpdatedAt, &item.CreatedAt,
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
