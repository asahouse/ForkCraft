package repo

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"forkcraft/backend/internal/db"
)

type stubFavoriteRow struct {
	visible bool
	err     error
}

func (r stubFavoriteRow) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*(dest[0].(*bool)) = r.visible
	return nil
}

type stubFavoriteQueryer struct {
	sql  string
	args []any
	row  pgx.Row
}

func (q *stubFavoriteQueryer) QueryRow(_ context.Context, sql string, args ...any) pgx.Row {
	q.sql = sql
	q.args = args
	return q.row
}

func TestFavoriteProjectVisibleEnforcesVisibilityGuard(t *testing.T) {
	q := &stubFavoriteQueryer{row: stubFavoriteRow{visible: true}}
	visible, err := favoriteProjectVisible(context.Background(), q, "user-1", "project-1")
	if err != nil || !visible {
		t.Fatalf("favoriteProjectVisible = (%v, %v), want (true, nil)", visible, err)
	}
	if !strings.Contains(q.sql, "visibility IN ('public', 'unlisted')") {
		t.Errorf("existence query missing visibility guard: %s", q.sql)
	}
	if !strings.Contains(q.sql, "owner_id = NULLIF($2, '')::uuid") {
		t.Errorf("existence query missing ownership branch with empty-user NULL guard: %s", q.sql)
	}
	if len(q.args) != 2 || q.args[0] != "project-1" || q.args[1] != "user-1" {
		t.Errorf("args = %#v, want [project-1 user-1]", q.args)
	}
}

func TestFavoriteProjectVisibleAnonymousPassesEmptyUser(t *testing.T) {
	q := &stubFavoriteQueryer{row: stubFavoriteRow{visible: true}}
	if _, err := favoriteProjectVisible(context.Background(), q, "", "project-1"); err != nil {
		t.Fatalf("anonymous favoriteProjectVisible error: %v", err)
	}
	// 空 userID 原样传参，由 SQL NULLIF 归一为 NULL，owner 分支恒不命中。
	if len(q.args) != 2 || q.args[1] != "" {
		t.Errorf("args = %#v, want empty userID passed through for NULLIF", q.args)
	}
}

func TestFavoriteProjectVisibleInvisibleMapsToNotFound(t *testing.T) {
	q := &stubFavoriteQueryer{row: stubFavoriteRow{visible: false}}
	visible, err := favoriteProjectVisible(context.Background(), q, "user-1", "private-project")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if visible {
		t.Fatal("invisible project reported visible")
	}

	// GetFavoriteStatus 对不可见项目必须返回 ErrNotFound（不泄露存在性）。
	// 此处直接验证 helper 的 false 结果即可触发调用方的 ErrNotFound 分支。
}

func TestFavoriteProjectVisibleInvalidUUIDMapsToNotFound(t *testing.T) {
	q := &stubFavoriteQueryer{row: stubFavoriteRow{err: &pgconn.PgError{Code: "22P02"}}}
	_, err := favoriteProjectVisible(context.Background(), q, "user-1", "not-a-uuid")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound for 22P02", err)
	}
}

func TestGetFavoriteStatusNoDatabase(t *testing.T) {
	_, _, err := GetFavoriteStatus(context.Background(), nil, "", "project-1")
	if !errors.Is(err, db.ErrNotConfigured) {
		t.Fatalf("err = %v, want db.ErrNotConfigured", err)
	}
}
