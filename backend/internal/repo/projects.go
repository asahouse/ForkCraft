package repo

import (
	"context"
	"errors"
	"strings"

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
