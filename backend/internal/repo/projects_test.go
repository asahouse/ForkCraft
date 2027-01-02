package repo

import (
	"strings"
	"testing"
)

func TestSanitizeSourcePlatform(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", "manual"},
		{"   ", "manual"},
		{"DeepSeek", "deepseek"},
		{"  ChatGPT  ", "chatgpt"},
		{strings.Repeat("x", 40), strings.Repeat("x", 32)},
		{strings.Repeat("字", 40), strings.Repeat("字", 32)},
	}
	for _, c := range cases {
		if got := sanitizeSourcePlatform(c.in); got != c.want {
			t.Errorf("sanitizeSourcePlatform(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestSanitizeSourceURL(t *testing.T) {
	cases := []struct {
		in   string
		want string
	}{
		{"", ""},
		{"   ", ""},
		{"https://example.com/chat/123", "https://example.com/chat/123"},
		{"http://example.com", "http://example.com"},
		{"  https://example.com  ", "https://example.com"},
		{"javascript:alert(1)", ""},
		{"data:text/html,hi", ""},
		{"ftp://example.com", ""},
		{"HTTPS://example.com", ""},
		{"https://example.com/" + strings.Repeat("a", 2048), ""},
		{"https://example.com/带 空格", ""},
		{"https://example.com/\npath", ""},
	}
	for _, c := range cases {
		if got := sanitizeSourceURL(c.in); got != c.want {
			t.Errorf("sanitizeSourceURL(%q) = %q, want %q", c.in, got, c.want)
		}
	}
	longOK := "https://example.com/" + strings.Repeat("a", 2048-len("https://example.com/"))
	if got := sanitizeSourceURL(longOK); got != longOK {
		t.Errorf("2048-byte https URL rejected")
	}
}

func chainNodes() []forkNode {
	// root a -> b -> c (target branch), plus sibling s under b and deeper d under c.
	return []forkNode{
		{oldID: "a", oldParentID: ""},
		{oldID: "b", oldParentID: "a"},
		{oldID: "s", oldParentID: "b"},
		{oldID: "c", oldParentID: "b"},
		{oldID: "d", oldParentID: "c"},
	}
}

func nodeIDsOf(nodes []forkNode) []string {
	ids := make([]string, len(nodes))
	for i, n := range nodes {
		ids[i] = n.oldID
	}
	return ids
}

func TestAncestorPathNodes(t *testing.T) {
	nodes := chainNodes()

	got := nodeIDsOf(ancestorPathNodes(nodes, "c"))
	want := []string{"a", "b", "c"}
	if strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("path to c = %v, want %v (siblings and descendants excluded)", got, want)
	}

	got = nodeIDsOf(ancestorPathNodes(nodes, "a"))
	if len(got) != 1 || got[0] != "a" {
		t.Errorf("path to root = %v, want [a]", got)
	}

	got = nodeIDsOf(ancestorPathNodes(nodes, "d"))
	if strings.Join(got, ",") != "a,b,c,d" {
		t.Errorf("path to d = %v, want [a b c d]", got)
	}

	if got := ancestorPathNodes(nodes, "missing"); got != nil {
		t.Errorf("missing target = %v, want nil", got)
	}
}

func TestAncestorPathNodesCycleGuard(t *testing.T) {
	cyclic := []forkNode{
		{oldID: "n1", oldParentID: "n2"},
		{oldID: "n2", oldParentID: "n1"},
	}
	got := nodeIDsOf(ancestorPathNodes(cyclic, "n1"))
	if len(got) != 2 {
		t.Fatalf("cycle path = %v, want both nodes without infinite loop", got)
	}
	if got[len(got)-1] != "n1" {
		t.Errorf("cycle path = %v, want target n1 last", got)
	}

	self := []forkNode{{oldID: "n1", oldParentID: "n1"}}
	if got := nodeIDsOf(ancestorPathNodes(self, "n1")); len(got) != 1 || got[0] != "n1" {
		t.Errorf("self-parent path = %v, want [n1]", got)
	}

	orphan := []forkNode{{oldID: "n1", oldParentID: "ghost"}}
	if got := nodeIDsOf(ancestorPathNodes(orphan, "n1")); len(got) != 1 || got[0] != "n1" {
		t.Errorf("orphan path = %v, want [n1]", got)
	}
}

func TestRedactTallyAggregation(t *testing.T) {
	var tally redactTally

	clean := tally.mask("这是一段干净的文本")
	if clean != "这是一段干净的文本" {
		t.Errorf("clean text mutated")
	}
	if tally.TotalHits != 0 || len(tally.ByCategory) != 0 {
		t.Fatalf("clean text counted: %+v", tally)
	}

	secretText := "key=sk-1234567890abcdef1234567890; 手机号 13800138000"
	masked := tally.mask(secretText)
	if strings.Contains(masked, "sk-1234567890abcdef1234567890") || strings.Contains(masked, "13800138000") {
		t.Errorf("secrets not masked")
	}
	if tally.TotalHits != 2 {
		t.Errorf("TotalHits = %d, want 2", tally.TotalHits)
	}
	if tally.ByCategory["api_key"] != 1 || tally.ByCategory["phone"] != 1 {
		t.Errorf("ByCategory = %v, want api_key:1 phone:1", tally.ByCategory)
	}

	masked2 := tally.mask("联系 admin@example.com")
	if strings.Contains(masked2, "admin@example.com") {
		t.Errorf("email not masked")
	}
	if tally.TotalHits != 3 {
		t.Errorf("accumulated TotalHits = %d, want 3", tally.TotalHits)
	}
	if tally.ByCategory["email"] != 1 || tally.ByCategory["api_key"] != 1 {
		t.Errorf("accumulated ByCategory = %v", tally.ByCategory)
	}

	tally.mask("no hits here")
	if tally.TotalHits != 3 {
		t.Errorf("TotalHits changed on clean text: %d", tally.TotalHits)
	}
}
