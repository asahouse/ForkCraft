package repo

import (
	"errors"
	"testing"

	"forkcraft/backend/internal/ucas"
)

func strPtr(s string) *string { return &s }

func TestTopoOrderNodes(t *testing.T) {
	nodes := []ucas.Node{
		{ClientID: "child", ParentClientID: strPtr("parent"), Role: ucas.RoleAssistant, Content: "a"},
		{ClientID: "root", Role: ucas.RoleUser, Content: "u"},
		{ClientID: "parent", ParentClientID: strPtr("root"), Role: ucas.RoleAssistant, Content: "b"},
	}
	order, err := topoOrderNodes(nodes)
	if err != nil {
		t.Fatalf("topoOrderNodes() error = %v", err)
	}
	if len(order) != 3 {
		t.Fatalf("order len = %d, want 3", len(order))
	}
	pos := make(map[string]int)
	for i, idx := range order {
		pos[nodes[idx].ClientID] = i
	}
	if pos["root"] > pos["parent"] || pos["parent"] > pos["child"] {
		t.Errorf("unexpected order %v", order)
	}
}

func TestTopoOrderNodesRejectsInvalidGraphs(t *testing.T) {
	cases := []struct {
		name  string
		nodes []ucas.Node
	}{
		{
			name: "dangling parent",
			nodes: []ucas.Node{
				{ClientID: "a", ParentClientID: strPtr("missing")},
			},
		},
		{
			name: "cycle",
			nodes: []ucas.Node{
				{ClientID: "a", ParentClientID: strPtr("b")},
				{ClientID: "b", ParentClientID: strPtr("a")},
			},
		},
		{
			name: "duplicate client id",
			nodes: []ucas.Node{
				{ClientID: "a"},
				{ClientID: "a"},
			},
		},
		{
			name: "empty client id",
			nodes: []ucas.Node{
				{ClientID: ""},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := topoOrderNodes(tc.nodes); !errors.Is(err, ErrInvalidNodeGraph) {
				t.Errorf("topoOrderNodes() error = %v, want ErrInvalidNodeGraph", err)
			}
		})
	}
}

func TestPickDefaultNode(t *testing.T) {
	ids := map[string]string{"a": "id-a", "b": "id-b", "c": "id-c", "d": "id-d"}

	t.Run("last assistant with artifact wins", func(t *testing.T) {
		refs := []importedNode{
			{clientID: "a", role: ucas.RoleUser},
			{clientID: "b", role: ucas.RoleAssistant, hasArtifact: true},
			{clientID: "c", role: ucas.RoleAssistant},
			{clientID: "d", role: ucas.RoleUser},
		}
		if got := pickDefaultNode(refs, ids); got != "id-b" {
			t.Errorf("pickDefaultNode() = %q, want id-b", got)
		}
	})

	t.Run("falls back to last assistant", func(t *testing.T) {
		refs := []importedNode{
			{clientID: "a", role: ucas.RoleUser},
			{clientID: "b", role: ucas.RoleAssistant},
			{clientID: "c", role: ucas.RoleAssistant},
			{clientID: "d", role: ucas.RoleUser},
		}
		if got := pickDefaultNode(refs, ids); got != "id-c" {
			t.Errorf("pickDefaultNode() = %q, want id-c", got)
		}
	})

	t.Run("falls back to last node", func(t *testing.T) {
		refs := []importedNode{
			{clientID: "a", role: ucas.RoleUser},
			{clientID: "b", role: ucas.RoleUser},
		}
		if got := pickDefaultNode(refs, ids); got != "id-b" {
			t.Errorf("pickDefaultNode() = %q, want id-b", got)
		}
	})

	t.Run("empty refs", func(t *testing.T) {
		if got := pickDefaultNode(nil, ids); got != "" {
			t.Errorf("pickDefaultNode() = %q, want empty", got)
		}
	})
}
