package ucas

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// FieldError describes a schema violation without echoing user content.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// Validate checks a UCAS v1.0 document and returns all field errors found.
// Error messages never include node content, source code, or other sensitive text.
func Validate(doc *Document) []FieldError {
	if doc == nil {
		return []FieldError{{Field: "document", Message: "document must not be null"}}
	}

	var errs []FieldError
	add := func(field, message string) {
		errs = append(errs, FieldError{Field: field, Message: message})
	}

	if doc.SchemaVersion != SchemaVersion {
		add("schema_version", "schema_version must be 1.0")
	}
	if _, ok := ValidSourcePlatforms[doc.SourcePlatform]; !ok {
		add("source_platform", "unsupported source_platform")
	}
	if _, ok := ValidCategories[doc.Category]; !ok {
		add("category", "unsupported category")
	}
	title := strings.TrimSpace(doc.Title)
	if title == "" {
		add("title", "title must not be empty")
	} else if utf8.RuneCountInString(doc.Title) > MaxTitleRunes {
		add("title", "title exceeds 200 characters")
	}

	if len(doc.Nodes) < 1 || len(doc.Nodes) > MaxNodes {
		add("nodes", "nodes count must be between 1 and 100")
	}

	indexByClientID := make(map[string]int, len(doc.Nodes))
	for i, node := range doc.Nodes {
		prefix := fmt.Sprintf("nodes[%d]", i)
		if strings.TrimSpace(node.ClientID) == "" {
			add(prefix+".client_id", "client_id must not be empty")
		} else if _, dup := indexByClientID[node.ClientID]; dup {
			add(prefix+".client_id", "duplicate client_id")
		} else {
			indexByClientID[node.ClientID] = i
		}

		if _, ok := ValidRoles[node.Role]; !ok {
			add(prefix+".role", "unsupported role")
		}
		if strings.TrimSpace(node.Content) == "" {
			add(prefix+".content", "content must not be empty")
		}

		for j, art := range node.Artifacts {
			aprefix := fmt.Sprintf("%s.artifacts[%d]", prefix, j)
			if _, ok := ValidArtifactTypes[art.ArtifactType]; !ok {
				add(aprefix+".artifact_type", "unsupported artifact_type")
			}
			if len(art.SourceCode) > MaxArtifactBytes {
				add(aprefix+".source_code", "source_code exceeds 524288 bytes")
			}
		}
	}

	// Parent references: dangling and self-referencing.
	parentIndex := make([]int, len(doc.Nodes))
	for i := range parentIndex {
		parentIndex[i] = -1
	}
	for i, node := range doc.Nodes {
		if node.ParentClientID == nil || *node.ParentClientID == "" {
			continue
		}
		parentID := *node.ParentClientID
		if parentID == node.ClientID {
			add(fmt.Sprintf("nodes[%d].parent_client_id", i), "node must not be its own parent")
			continue
		}
		idx, ok := indexByClientID[parentID]
		if !ok {
			add(fmt.Sprintf("nodes[%d].parent_client_id", i), "parent_client_id references an unknown node")
			continue
		}
		parentIndex[i] = idx
	}

	// Cycle detection via iterative color walk on the parent chain.
	// state: 0 = unvisited, 1 = visiting, 2 = done.
	state := make([]uint8, len(doc.Nodes))
	for i := range doc.Nodes {
		if state[i] != 0 {
			continue
		}
		var path []int
		cur := i
		for cur != -1 && state[cur] == 0 {
			state[cur] = 1
			path = append(path, cur)
			cur = parentIndex[cur]
		}
		if cur != -1 && state[cur] == 1 {
			add(fmt.Sprintf("nodes[%d].parent_client_id", i), "parent chain contains a cycle")
		}
		for _, idx := range path {
			state[idx] = 2
		}
	}

	return errs
}
