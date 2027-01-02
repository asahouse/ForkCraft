package repo

import (
	"encoding/json"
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

func TestBuildCategoryCountsDefaultsAndSumsAll(t *testing.T) {
	got := buildCategoryCounts(map[string]int{"html_app": 5, "doc_report": 3})
	want := map[string]int{"all": 8, "html_app": 5, "doc_report": 3, "image_gallery": 0}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("buildCategoryCounts = %#v, want %#v", got, want)
	}

	empty := buildCategoryCounts(nil)
	wantEmpty := map[string]int{"all": 0, "html_app": 0, "doc_report": 0, "image_gallery": 0}
	if !reflect.DeepEqual(empty, wantEmpty) {
		t.Fatalf("buildCategoryCounts(nil) = %#v, want %#v", empty, wantEmpty)
	}

	withUnknown := buildCategoryCounts(map[string]int{"html_app": 2, "image_gallery": 4, "legacy": 1})
	wantUnknown := map[string]int{"all": 7, "html_app": 2, "doc_report": 0, "image_gallery": 4}
	if !reflect.DeepEqual(withUnknown, wantUnknown) {
		t.Fatalf("buildCategoryCounts(withUnknown) = %#v, want %#v", withUnknown, wantUnknown)
	}
}

func TestBuildExploreWhereTagFilter(t *testing.T) {
	where, args := buildExploreWhere(ExploreFilter{Tag: " #3D网页 "})
	if !strings.Contains(where, "$1 = ANY(p.tags)") {
		t.Errorf("where missing parameterized tag filter: %s", where)
	}
	if strings.Contains(where, "3D网页") {
		t.Errorf("tag value leaked into SQL text: %s", where)
	}
	wantArgs := []any{"3D网页"}
	if !reflect.DeepEqual(args, wantArgs) {
		t.Errorf("args = %#v, want %#v", args, wantArgs)
	}
}

func TestNormalizeTags(t *testing.T) {
	got := NormalizeTags([]string{" #AI ", "ai", "", "  ", "##", "Web3", "AI", "数据可视化"})
	want := []string{"AI", "Web3", "数据可视化"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NormalizeTags = %#v, want %#v", got, want)
	}

	empty := NormalizeTags(nil)
	if empty == nil || len(empty) != 0 {
		t.Errorf("NormalizeTags(nil) = %#v, want non-nil empty slice", empty)
	}

	long := strings.Repeat("长", 30)
	truncated := NormalizeTags([]string{long})
	if len(truncated) != 1 || len([]rune(truncated[0])) != 20 {
		t.Errorf("truncated tag = %#v", truncated)
	}

	many := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	capped := NormalizeTags(many)
	if len(capped) != 8 {
		t.Errorf("len(NormalizeTags(many)) = %d, want 8", len(capped))
	}
}

func TestExploreItemSQLSelectsAuthorIDWithoutPrivateFields(t *testing.T) {
	if !strings.Contains(exploreItemSQL, "COALESCE(p.owner_id::text, '')") {
		t.Errorf("exploreItemSQL missing author_id projection (p.owner_id::text)")
	}
	if strings.Contains(exploreItemSQL, "email") || strings.Contains(exploreItemSQL, "password_hash") {
		t.Errorf("exploreItemSQL must never select email or password_hash")
	}
}

func TestExploreItemAuthorIDJSONContract(t *testing.T) {
	withAuthor, err := json.Marshal(ExploreItem{ID: "p1", AuthorID: "u1", AuthorName: "创作者"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if !strings.Contains(string(withAuthor), `"author_id":"u1"`) {
		t.Errorf("author_id missing from JSON: %s", withAuthor)
	}

	anonymous, err := json.Marshal(ExploreItem{ID: "p2"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	if strings.Contains(string(anonymous), "author_id") {
		t.Errorf("empty author_id must be omitted: %s", anonymous)
	}
}
