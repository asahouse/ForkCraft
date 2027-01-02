package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/db"
)

// ToggleFavorite adds or removes a favorite for userID on an accessible project
// and returns the resulting state plus the project's total favorite count.
func ToggleFavorite(ctx context.Context, pool *db.Pool, userID, projectID string) (bool, int, error) {
	raw := pool.Raw()
	if raw == nil {
		return false, 0, db.ErrNotConfigured
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return false, 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1::uuid AND (visibility = 'public' OR owner_id = $2::uuid))`,
		projectID, userID,
	).Scan(&exists)
	if err != nil {
		if isInvalidUUIDError(err) {
			return false, 0, ErrNotFound
		}
		return false, 0, err
	}
	if !exists {
		return false, 0, ErrNotFound
	}

	tag, err := tx.Exec(ctx,
		`DELETE FROM project_favorites WHERE user_id = $1::uuid AND project_id = $2::uuid`,
		userID, projectID,
	)
	if err != nil {
		if isInvalidUUIDError(err) {
			return false, 0, ErrNotFound
		}
		return false, 0, err
	}

	favorited := false
	if tag.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx,
			`INSERT INTO project_favorites (user_id, project_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`,
			userID, projectID,
		); err != nil {
			if isInvalidUUIDError(err) {
				return false, 0, ErrNotFound
			}
			return false, 0, err
		}
		favorited = true
	}

	var count int
	if err := tx.QueryRow(ctx,
		`SELECT COUNT(*) FROM project_favorites WHERE project_id = $1::uuid`,
		projectID,
	).Scan(&count); err != nil {
		return false, 0, err
	}

	if err := tx.Commit(ctx); err != nil {
		return false, 0, err
	}
	return favorited, count, nil
}

// GetFavoriteStatus returns the project's total favorite count and, when
// userID is non-empty, whether that user has favorited it.
func GetFavoriteStatus(ctx context.Context, pool *db.Pool, userID, projectID string) (bool, int, error) {
	raw := pool.Raw()
	if raw == nil {
		return false, 0, db.ErrNotConfigured
	}

	var exists bool
	err := raw.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1::uuid)`,
		projectID,
	).Scan(&exists)
	if err != nil {
		if isInvalidUUIDError(err) {
			return false, 0, ErrNotFound
		}
		return false, 0, err
	}
	if !exists {
		return false, 0, ErrNotFound
	}

	var count int
	if err := raw.QueryRow(ctx,
		`SELECT COUNT(*) FROM project_favorites WHERE project_id = $1::uuid`,
		projectID,
	).Scan(&count); err != nil {
		return false, 0, err
	}

	favorited := false
	if userID != "" {
		err := raw.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM project_favorites WHERE user_id = $1::uuid AND project_id = $2::uuid)`,
			userID, projectID,
		).Scan(&favorited)
		if err != nil {
			if isInvalidUUIDError(err) {
				return false, 0, ErrNotFound
			}
			return false, 0, err
		}
	}

	return favorited, count, nil
}

// ListUserFavorites returns the user's favorited projects that are still
// accessible to them (public or owned), newest favorite first.
func ListUserFavorites(ctx context.Context, pool *db.Pool, userID string) ([]ExploreItem, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}

	rows, err := raw.Query(ctx,
		exploreItemSQL+`
		JOIN project_favorites f ON f.project_id = p.id
		WHERE f.user_id = $1::uuid
		  AND (p.visibility = 'public' OR p.owner_id = $1::uuid)
		ORDER BY f.created_at DESC, p.id DESC`,
		userID,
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
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return items, nil
}
