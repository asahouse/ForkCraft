package repo

import (
	"regexp"
	"strings"
	"testing"
)

func TestBuildSlug(t *testing.T) {
	cases := []struct {
		name   string
		title  string
		suffix string
		want   string
	}{
		{"english title", "My First HTML App", "abc123", "my-first-html-app-abc123"},
		{"chinese only falls back to work", "我的第一个作品", "x9y8z7", "work-x9y8z7"},
		{"mixed ascii keeps ascii tokens", "复刻 DeepSeek 分叉作品", "a1b2c3", "deepseek-a1b2c3"},
		{"symbols only", "!!!@@@###", "000000", "work-000000"},
		{"empty title", "", "zzzzzz", "work-zzzzzz"},
		{"collapse separators", "hello___world---2025", "abc123", "hello-world-2025-abc123"},
		{"leading digits", "2025 Roadmap", "abc123", "2025-roadmap-abc123"},
		{"uppercase lowercased", "AI Chat-Bot", "abc123", "ai-chat-bot-abc123"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := buildSlug(tc.title, tc.suffix); got != tc.want {
				t.Errorf("buildSlug(%q, %q) = %q, want %q", tc.title, tc.suffix, got, tc.want)
			}
		})
	}
}

func TestBuildSlugTruncatesLongTitle(t *testing.T) {
	slug := buildSlug(strings.Repeat("a", 200), "abc123")
	base := strings.TrimSuffix(slug, "-abc123")
	if len(base) > slugBaseMaxLen {
		t.Errorf("base length = %d, want <= %d", len(base), slugBaseMaxLen)
	}
	if base == "" {
		t.Error("base must not be empty")
	}
	if strings.HasPrefix(base, "-") || strings.HasSuffix(base, "-") {
		t.Errorf("base has dangling dash: %q", base)
	}
}

func TestGenerateSlugFormat(t *testing.T) {
	allowed := regexp.MustCompile(`^[a-z0-9]+(?:-[a-z0-9]+)*$`)
	for i := 0; i < 50; i++ {
		slug := GenerateSlug("Hello World")
		if !strings.HasPrefix(slug, "hello-world-") {
			t.Fatalf("GenerateSlug() = %q, want hello-world- prefix", slug)
		}
		suffix := strings.TrimPrefix(slug, "hello-world-")
		if len(suffix) != slugSuffixLen {
			t.Fatalf("suffix %q length = %d, want %d", suffix, len(suffix), slugSuffixLen)
		}
		if !allowed.MatchString(slug) {
			t.Fatalf("slug %q is not ASCII safe", slug)
		}
		for _, ch := range suffix {
			if !strings.ContainsRune(slugSuffixChars, ch) {
				t.Fatalf("suffix %q contains invalid char %q", suffix, ch)
			}
		}
	}
}

func TestGenerateSlugChineseFallback(t *testing.T) {
	slug := GenerateSlug("纯中文标题")
	if !strings.HasPrefix(slug, "work-") {
		t.Fatalf("GenerateSlug() = %q, want work- prefix", slug)
	}
	if len(slug) != len("work-")+slugSuffixLen {
		t.Fatalf("GenerateSlug() = %q, unexpected length", slug)
	}
}
