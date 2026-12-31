package repo

import (
	"context"
	"strconv"
	"strings"

	"forkcraft/backend/internal/db"
)

// ChainNode is one ancestor message on the fork path.
type ChainNode struct {
	ID       string
	ParentID string
	Role     string
	Content  string
}

type UserReplayNode struct {
	ProjectID    string
	ParentNodeID string
	BranchLabel  string
	Content      string
}

type AssistantReplayNode struct {
	ProjectID     string
	ParentNodeID  string
	BranchLabel   string
	Content       string
	Reasoning     string
	ModelProvider string
	ModelName     string
	ModelFilingNo string
	TokenIn       int
	TokenOut      int
	CostCredits   int
	EstCostCNY    float64
	TTFTMs        int64
	LatencyMs     int64
	ArtifactID    string
}

// GetAncestorChain returns the ordered upstream context from root to
// parentNodeID (inclusive) with prunedNodeIDs removed, using a single
// recursive CTE (depth guard < 200 prevents cycles).
func GetAncestorChain(ctx context.Context, pool *db.Pool, projectID, parentNodeID string, prunedNodeIDs []string) ([]ChainNode, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}
	if strings.TrimSpace(parentNodeID) == "" {
		return []ChainNode{}, nil
	}
	if prunedNodeIDs == nil {
		prunedNodeIDs = []string{}
	}

	rows, err := raw.Query(ctx,
		`WITH RECURSIVE ancestor_chain AS (
			SELECT id, parent_id, role, content, 0 AS depth
			FROM conversation_nodes
			WHERE id = $1::uuid AND project_id = $2::uuid
			UNION ALL
			SELECT n.id, n.parent_id, n.role, n.content, ac.depth + 1
			FROM conversation_nodes n
			INNER JOIN ancestor_chain ac ON n.id = ac.parent_id
			WHERE ac.depth < 200
		)
		SELECT id::text, COALESCE(parent_id::text, ''), role, content
		FROM ancestor_chain
		WHERE NOT (id::text = ANY($3::text[]))
		ORDER BY depth DESC`,
		parentNodeID, projectID, prunedNodeIDs,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer rows.Close()

	chain := make([]ChainNode, 0, 16)
	for rows.Next() {
		var n ChainNode
		if err := rows.Scan(&n.ID, &n.ParentID, &n.Role, &n.Content); err != nil {
			return nil, err
		}
		chain = append(chain, n)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return chain, nil
}

// InsertUserReplayNode persists a new user turn on the fork.
func InsertUserReplayNode(ctx context.Context, pool *db.Pool, in UserReplayNode) (string, error) {
	raw := pool.Raw()
	if raw == nil {
		return "", db.ErrNotConfigured
	}
	branch := truncateRunes(strings.TrimSpace(in.BranchLabel), 64)
	if branch == "" {
		branch = "main"
	}
	var id string
	err := raw.QueryRow(ctx,
		`INSERT INTO conversation_nodes (project_id, parent_id, branch_label, role, content)
		 VALUES ($1::uuid, $2::uuid, $3, 'user', $4)
		 RETURNING id::text`,
		in.ProjectID, nullableUUID(in.ParentNodeID), branch, in.Content,
	).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

// InsertAssistantReplayNode persists a model response with usage and timing metrics.
func InsertAssistantReplayNode(ctx context.Context, pool *db.Pool, in AssistantReplayNode) (string, error) {
	raw := pool.Raw()
	if raw == nil {
		return "", db.ErrNotConfigured
	}
	branch := truncateRunes(strings.TrimSpace(in.BranchLabel), 64)
	if branch == "" {
		branch = "main"
	}
	var id string
	err := raw.QueryRow(ctx,
		`INSERT INTO conversation_nodes
		 (project_id, parent_id, branch_label, role, content, reasoning,
		  model_provider, model_name, model_filing_no,
		  token_in, token_out, cost_credits, est_cost_cny, ttft_ms, latency_ms, artifact_id)
		 VALUES ($1::uuid, $2::uuid, $3, 'assistant', $4, $5,
		         $6, $7, $8, $9, $10, $11, $12::numeric, $13, $14, $15::uuid)
		 RETURNING id::text`,
		in.ProjectID,
		nullableUUID(in.ParentNodeID),
		branch,
		in.Content,
		nullableString(in.Reasoning),
		nullableString(in.ModelProvider),
		nullableString(in.ModelName),
		nullableString(in.ModelFilingNo),
		in.TokenIn,
		in.TokenOut,
		in.CostCredits,
		strconv.FormatFloat(in.EstCostCNY, 'f', 6, 64),
		nullableInt(in.TTFTMs),
		nullableInt(in.LatencyMs),
		nullableUUID(in.ArtifactID),
	).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

// InsertArtifact persists an extracted artifact snapshot.
func InsertArtifact(ctx context.Context, pool *db.Pool, projectID, artifactType, title, sourceCode string) (string, error) {
	raw := pool.Raw()
	if raw == nil {
		return "", db.ErrNotConfigured
	}
	var id string
	err := raw.QueryRow(ctx,
		`INSERT INTO artifacts (project_id, artifact_type, title, source_code, safety_checked)
		 VALUES ($1::uuid, $2, $3, $4, FALSE)
		 RETURNING id::text`,
		projectID, artifactType, nullableString(truncateRunes(strings.TrimSpace(title), 200)), sourceCode,
	).Scan(&id)
	if err != nil {
		return "", err
	}
	return id, nil
}

func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func nullableUUID(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}

func nullableInt(v int64) any {
	if v <= 0 {
		return nil
	}
	return int(v)
}
