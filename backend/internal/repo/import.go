package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/artifact"
	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/ucas"
)

// sanitizeSourcePlatform normalizes the UCAS source platform for storage.
func sanitizeSourcePlatform(raw string) string {
	p := truncateRunes(strings.ToLower(strings.TrimSpace(raw)), 32)
	if p == "" {
		return ucas.PlatformManual
	}
	return p
}

// sanitizeSourceURL only accepts empty values or http(s) URLs up to 2048 bytes;
// anything else (javascript:, data:, oversized, whitespace-bearing) is dropped.
func sanitizeSourceURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" || len(u) > 2048 {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		return ""
	}
	if strings.ContainsAny(u, " \t\r\n") {
		return ""
	}
	return u
}

var ErrInvalidNodeGraph = errors.New("invalid node graph")

type importedNode struct {
	clientID    string
	role        string
	hasArtifact bool
}

// ImportProject persists a UCAS document atomically.
// The project is always created private + pending audit; any failure rolls back
// the entire transaction so no partial project/tree/artifact remains.
func ImportProject(ctx context.Context, pool *db.Pool, ownerID string, doc *ucas.Document) (string, string, error) {
	if doc == nil || len(doc.Nodes) == 0 {
		return "", "", ErrInvalidNodeGraph
	}
	raw := pool.Raw()
	if raw == nil {
		return "", "", db.ErrNotConfigured
	}

	order, err := topoOrderNodes(doc.Nodes)
	if err != nil {
		return "", "", err
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	slug, err := allocateSlug(ctx, tx, doc.Title)
	if err != nil {
		return "", "", err
	}

	var projectID string
	err = tx.QueryRow(ctx,
		`INSERT INTO projects (owner_id, slug, title, category, visibility, audit_status, source_platform, source_url)
		 VALUES ($1::uuid, $2, $3, $4, 'private', 'pending', $5, $6)
		 RETURNING id::text`,
		ownerID, slug, truncateRunes(strings.TrimSpace(doc.Title), ucas.MaxTitleRunes), doc.Category,
		sanitizeSourcePlatform(doc.SourcePlatform), sanitizeSourceURL(doc.SourceURL),
	).Scan(&projectID)
	if err != nil {
		return "", "", err
	}

	nodeIDs := make(map[string]string, len(doc.Nodes))
	refs := make([]importedNode, len(doc.Nodes))

	for _, idx := range order {
		node := doc.Nodes[idx]

		var parentParam any
		if node.ParentClientID != nil && *node.ParentClientID != "" {
			parentID, ok := nodeIDs[*node.ParentClientID]
			if !ok {
				return "", "", ErrInvalidNodeGraph
			}
			parentParam = parentID
		}

		arts := node.Artifacts
		if len(arts) == 0 && node.Role == ucas.RoleAssistant {
			arts = artifact.ExtractFromContent(node.Content, doc.Category)
		}

		var artifactID any
		written := 0
		for i, art := range arts {
			var titleParam any
			if t := truncateRunes(strings.TrimSpace(art.Title), 200); t != "" {
				titleParam = t
			}
			var metaParam any
			if len(art.Meta) > 0 && json.Valid(art.Meta) {
				metaParam = string(art.Meta)
			}
			var id string
			err := tx.QueryRow(ctx,
				`INSERT INTO artifacts (project_id, artifact_type, title, source_code, meta, safety_checked)
				 VALUES ($1::uuid, $2, $3, $4, $5::jsonb, FALSE)
				 RETURNING id::text`,
				projectID, art.ArtifactType, titleParam, art.SourceCode, metaParam,
			).Scan(&id)
			if err != nil {
				return "", "", err
			}
			written++
			if i == 0 {
				artifactID = id
			}
		}

		branch := truncateRunes(strings.TrimSpace(node.BranchLabel), 64)
		if branch == "" {
			branch = "main"
		}
		var reasoningParam any
		if node.Reasoning != nil {
			reasoningParam = *node.Reasoning
		}
		var modelParam any
		if node.ModelName != nil {
			if m := truncateRunes(strings.TrimSpace(*node.ModelName), 128); m != "" {
				modelParam = m
			}
		}

		var nodeID string
		err = tx.QueryRow(ctx,
			`INSERT INTO conversation_nodes
			 (project_id, parent_id, branch_label, role, content, reasoning, model_name, artifact_id)
			 VALUES ($1::uuid, $2, $3, $4, $5, $6, $7, $8)
			 RETURNING id::text`,
			projectID, parentParam, branch, node.Role, node.Content, reasoningParam, modelParam, artifactID,
		).Scan(&nodeID)
		if err != nil {
			return "", "", err
		}

		nodeIDs[node.ClientID] = nodeID
		refs[idx] = importedNode{clientID: node.ClientID, role: node.Role, hasArtifact: written > 0}
	}

	if defaultNodeID := pickDefaultNode(refs, nodeIDs); defaultNodeID != "" {
		if _, err := tx.Exec(ctx,
			`UPDATE projects SET default_node_id = $1::uuid, updated_at = NOW() WHERE id = $2::uuid`,
			defaultNodeID, projectID,
		); err != nil {
			return "", "", err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return projectID, slug, nil
}

func allocateSlug(ctx context.Context, tx pgx.Tx, title string) (string, error) {
	for attempt := 0; attempt < 5; attempt++ {
		slug := GenerateSlug(title)
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM projects WHERE slug = $1)`, slug).Scan(&exists); err != nil {
			return "", err
		}
		if !exists {
			return slug, nil
		}
	}
	return "", errors.New("failed to allocate unique slug")
}

// topoOrderNodes returns node indices in parent-before-child order.
func topoOrderNodes(nodes []ucas.Node) ([]int, error) {
	index := make(map[string]int, len(nodes))
	for i, node := range nodes {
		if strings.TrimSpace(node.ClientID) == "" {
			return nil, ErrInvalidNodeGraph
		}
		if _, dup := index[node.ClientID]; dup {
			return nil, ErrInvalidNodeGraph
		}
		index[node.ClientID] = i
	}

	state := make([]uint8, len(nodes))
	order := make([]int, 0, len(nodes))

	var visit func(i int) error
	visit = func(i int) error {
		switch state[i] {
		case 2:
			return nil
		case 1:
			return ErrInvalidNodeGraph
		}
		state[i] = 1
		if parent := nodes[i].ParentClientID; parent != nil && *parent != "" {
			pi, ok := index[*parent]
			if !ok {
				return ErrInvalidNodeGraph
			}
			if err := visit(pi); err != nil {
				return err
			}
		}
		state[i] = 2
		order = append(order, i)
		return nil
	}

	for i := range nodes {
		if state[i] == 0 {
			if err := visit(i); err != nil {
				return nil, err
			}
		}
	}
	return order, nil
}

// pickDefaultNode prefers the last assistant node with artifacts, then the last
// assistant node, then the last node in document order.
func pickDefaultNode(refs []importedNode, nodeIDs map[string]string) string {
	var lastAny, lastAssistant, lastAssistantWithArtifact string
	for _, ref := range refs {
		id, ok := nodeIDs[ref.clientID]
		if !ok || id == "" {
			continue
		}
		lastAny = id
		if ref.role == ucas.RoleAssistant {
			lastAssistant = id
			if ref.hasArtifact {
				lastAssistantWithArtifact = id
			}
		}
	}
	if lastAssistantWithArtifact != "" {
		return lastAssistantWithArtifact
	}
	if lastAssistant != "" {
		return lastAssistant
	}
	return lastAny
}

func truncateRunes(s string, max int) string {
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}
