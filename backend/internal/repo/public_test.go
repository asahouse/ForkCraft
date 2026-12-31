package repo

import (
	"reflect"
	"strings"
	"testing"
)

func TestNormalizeExplorePagination(t *testing.T) {
	cases := []struct {
		name         string
		page         int
		pageSize     int
		wantPage     int
		wantPageSize int
	}{
		{name: "defaults", page: 0, pageSize: 0, wantPage: 1, wantPageSize: DefaultExplorePageSize},
		{name: "negative falls back", page: -3, pageSize: -8, wantPage: 1, wantPageSize: DefaultExplorePageSize},
		{name: "valid values", page: 2, pageSize: 24, wantPage: 2, wantPageSize: 24},
		{name: "min page size", page: 1, pageSize: 1, wantPage: 1, wantPageSize: 1},
		{name: "max page size", page: 4, pageSize: MaxExplorePageSize, wantPage: 4, wantPageSize: MaxExplorePageSize},
		{name: "clamps oversized", page: 3, pageSize: MaxExplorePageSize + 99, wantPage: 3, wantPageSize: MaxExplorePageSize},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			gotPage, gotPageSize := normalizeExplorePagination(tc.page, tc.pageSize)
			if gotPage != tc.wantPage || gotPageSize != tc.wantPageSize {
				t.Errorf("normalizeExplorePagination(%d, %d) = (%d, %d), want (%d, %d)",
					tc.page, tc.pageSize, gotPage, gotPageSize, tc.wantPage, tc.wantPageSize)
			}
		})
	}
}

func TestBuildExploreWhereParameterizesFilters(t *testing.T) {
	where, args := buildExploreWhere(ExploreFilter{
		Category: "html_app",
		Query:    `50%_x'; DROP TABLE projects;--`,
		Model:    "deepseek",
	})

	if !strings.Contains(where, "p.visibility = 'public'") || !strings.Contains(where, "p.audit_status = 'approved'") {
		t.Fatalf("where missing public/approved guards: %s", where)
	}
	if !strings.Contains(where, "p.category = $1") {
		t.Errorf("where missing parameterized category: %s", where)
	}
	if !strings.Contains(where, "(p.title ILIKE $2 OR COALESCE(p.summary, '') ILIKE $2)") {
		t.Errorf("where missing parameterized q: %s", where)
	}
	if !strings.Contains(where, "mn.model_name ILIKE $3") {
		t.Errorf("where missing parameterized model: %s", where)
	}
	if strings.Contains(where, "html_app") || strings.Contains(where, "deepseek") || strings.Contains(where, "DROP TABLE") {
		t.Errorf("filter values leaked into SQL text: %s", where)
	}

	wantArgs := []any{"html_app", `%50\%\_x'; DROP TABLE projects;--%`, "%deepseek%"}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Errorf("args = %#v, want %#v", args, wantArgs)
	}

	emptyWhere, emptyArgs := buildExploreWhere(ExploreFilter{})
	if emptyWhere != "p.visibility = 'public' AND p.audit_status = 'approved'" {
		t.Errorf("empty where = %q", emptyWhere)
	}
	if len(emptyArgs) != 0 {
		t.Errorf("empty args = %#v", emptyArgs)
	}
}

func TestExploreOrderSQLAlwaysHasDeterministicTieBreaker(t *testing.T) {
	cases := []struct {
		sortKey string
		want    string
	}{
		{sortKey: "hot", want: "p.view_count DESC, p.is_verified DESC, p.created_at DESC, p.id DESC"},
		{sortKey: "forks", want: "p.fork_count DESC, p.created_at DESC, p.id DESC"},
		{sortKey: "new", want: "p.created_at DESC, p.id DESC"},
		{sortKey: "", want: "p.is_verified DESC, p.view_count DESC, p.created_at DESC, p.id DESC"},
		{sortKey: "unknown", want: "p.is_verified DESC, p.view_count DESC, p.created_at DESC, p.id DESC"},
	}
	for _, tc := range cases {
		got := exploreOrderSQL(tc.sortKey)
		if got != tc.want {
			t.Errorf("exploreOrderSQL(%q) = %q, want %q", tc.sortKey, got, tc.want)
		}
		if !strings.HasSuffix(got, ", p.id DESC") {
			t.Errorf("exploreOrderSQL(%q) missing deterministic p.id DESC tie-breaker: %q", tc.sortKey, got)
		}
	}
}
