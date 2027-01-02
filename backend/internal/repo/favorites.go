// 模块职责：项目收藏的状态翻转（toggle：已收藏则取消、未收藏则新增，非幂等置位）、
// 状态查询与个人收藏列表。
// 调用链路：handler/favorites.go（收藏接口 / 我的收藏）→ 本文件 → PostgreSQL
//
//	project_favorites / projects（列表复用 public.go 的 exploreItemSQL 卡片投影）。
//
// 关键不变量 / 安全边界：
//   - project_favorites 复合主键 (user_id, project_id) 保证一人一项目至多一条；
//     INSERT ... ON CONFLICT DO NOTHING 吸收并发重复插入，天然幂等。
//   - 切换仅允许 public 或本人项目；状态查询允许 public/unlisted 或本人项目，
//     列表只返回 public 或本人项目——他人私有项目一律 ErrNotFound，
//     防止借收藏接口探测/枚举他人私有项目。
//   - 非法 UUID（SQLSTATE 22P02）统一映射 ErrNotFound，不暴露驱动错误细节。
package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/db"
)

// ToggleFavorite adds or removes a favorite for userID on an accessible project
// and returns the resulting state plus the project's total favorite count.
// 用"先 DELETE 看影响行数"作为当前状态判据，删/插/计数在同一事务内原子完成，
// 双击并发下最多产生一条记录（复合主键 + ON CONFLICT 兜底）。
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

	// 步骤 1：校验项目存在且对当前用户可见（public 或本人所有），
	// 不可见与不存在同样返回 ErrNotFound，不泄露私有项目存在性。
	var exists bool
	err = tx.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM projects WHERE id = $1::uuid AND (visibility = 'public' OR owner_id = $2::uuid))`,
		projectID, userID,
	).Scan(&exists)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return false, 0, ErrNotFound
		}
		return false, 0, err
	}
	if !exists {
		return false, 0, ErrNotFound
	}

	// 步骤 2：先 DELETE 探测现状——删到行说明原本已收藏，本次操作即"取消收藏"，
	// 省去一次单独的 SELECT，且与后续插入同事务。
	tag, err := tx.Exec(ctx,
		`DELETE FROM project_favorites WHERE user_id = $1::uuid AND project_id = $2::uuid`,
		userID, projectID,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return false, 0, ErrNotFound
		}
		return false, 0, err
	}

	// 步骤 3：没删到行说明原本未收藏，本次为"加入收藏"；
	// ON CONFLICT DO NOTHING 依赖复合主键 (user_id, project_id)，
	// 并发重复请求不会报错也不会产生重复行（幂等）。
	favorited := false
	if tag.RowsAffected() == 0 {
		if _, err := tx.Exec(ctx,
			`INSERT INTO project_favorites (user_id, project_id) VALUES ($1::uuid, $2::uuid) ON CONFLICT DO NOTHING`,
			userID, projectID,
		); err != nil {
			if isInvalidTextRepresentation(err) {
				return false, 0, ErrNotFound
			}
			return false, 0, err
		}
		favorited = true
	}

	// 步骤 4：同事务内 COUNT，返回的总数与本次切换后的状态对应，
	// 前端无需再发一次状态查询。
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
// 只读无需事务；userID 为空表示匿名访问，仅返回总数。存在性校验同时强制
// 可见性（public/unlisted 或本人所有），与详情页口径一致——他人私有项目
// 与不存在同样返回 ErrNotFound，杜绝借收藏计数探测私有项目 UUID 的存在性。
func GetFavoriteStatus(ctx context.Context, pool *db.Pool, userID, projectID string) (bool, int, error) {
	raw := pool.Raw()
	if raw == nil {
		return false, 0, db.ErrNotConfigured
	}

	visible, err := favoriteProjectVisible(ctx, raw, userID, projectID)
	if err != nil {
		return false, 0, err
	}
	if !visible {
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
			if isInvalidTextRepresentation(err) {
				return false, 0, ErrNotFound
			}
			return false, 0, err
		}
	}

	return favorited, count, nil
}

// rowQueryer 收窄 QueryRow 依赖，便于对可见性守卫 SQL 做单元测试。
type rowQueryer interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// favoriteProjectVisible 校验项目存在且对 userID 可见（public/unlisted 或本人所有）。
// userID 为空（匿名）时经 NULLIF 归一为 NULL，owner 分支恒不命中，只放行公开态；
// 非法 UUID（22P02）统一映射 ErrNotFound，不暴露驱动错误细节。
func favoriteProjectVisible(ctx context.Context, q rowQueryer, userID, projectID string) (bool, error) {
	var visible bool
	err := q.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM projects
		 WHERE id = $1::uuid
		   AND (visibility IN ('public', 'unlisted') OR owner_id = NULLIF($2, '')::uuid))`,
		projectID, userID,
	).Scan(&visible)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return false, ErrNotFound
		}
		return false, err
	}
	return visible, nil
}

// ListUserFavorites returns the user's favorited projects that are still
// accessible to them (public or owned), newest favorite first.
// 他人项目转私有后自动从列表消失（WHERE 过滤），但收藏记录保留——项目再公开
// 时会重新出现；f.created_at DESC + p.id DESC 保证"最新收藏在前"且排序稳定。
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
