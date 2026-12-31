package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"forkcraft/backend/internal/db"
)

// CandidateNode is a conversation node loaded for judging along with its
// parent prompt and usage/cost metadata.
type CandidateNode struct {
	ID            string
	ParentID      string
	ParentContent string
	Role          string
	Content       string
	ModelProvider string
	ModelName     string
	TokenIn       int
	TokenOut      int
	CostCredits   int
	EstCostCNY    float64
	ArtifactID    string
}

// LoadCandidateNodes loads the requested nodes belonging to projectID, returning
// them in the same order as nodeIDs. Missing IDs are simply omitted.
func LoadCandidateNodes(ctx context.Context, pool *db.Pool, projectID string, nodeIDs []string) ([]CandidateNode, error) {
	raw := pool.Raw()
	if raw == nil {
		return nil, db.ErrNotConfigured
	}
	if len(nodeIDs) == 0 {
		return []CandidateNode{}, nil
	}

	rows, err := raw.Query(ctx,
		`SELECT n.id::text,
		        COALESCE(n.parent_id::text, ''),
		        COALESCE(p.content, ''),
		        n.role,
		        n.content,
		        COALESCE(n.model_provider, ''),
		        COALESCE(n.model_name, ''),
		        COALESCE(n.token_in, 0),
		        COALESCE(n.token_out, 0),
		        COALESCE(n.cost_credits, 0),
		        COALESCE(n.est_cost_cny, 0)::float8,
		        COALESCE(n.artifact_id::text, '')
		 FROM conversation_nodes n
		 LEFT JOIN conversation_nodes p ON p.id = n.parent_id
		 WHERE n.project_id = $1::uuid AND n.id::text = ANY($2::text[])`,
		projectID, nodeIDs,
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer rows.Close()

	byID := make(map[string]CandidateNode, len(nodeIDs))
	for rows.Next() {
		var n CandidateNode
		if err := rows.Scan(
			&n.ID, &n.ParentID, &n.ParentContent, &n.Role, &n.Content,
			&n.ModelProvider, &n.ModelName, &n.TokenIn, &n.TokenOut,
			&n.CostCredits, &n.EstCostCNY, &n.ArtifactID,
		); err != nil {
			return nil, err
		}
		byID[n.ID] = n
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	ordered := make([]CandidateNode, 0, len(byID))
	for _, id := range nodeIDs {
		if n, ok := byID[strings.TrimSpace(id)]; ok {
			ordered = append(ordered, n)
			delete(byID, strings.TrimSpace(id))
		}
	}
	return ordered, nil
}

// SaveEvalScores persists the judge scorecard JSON into conversation_nodes.eval_scores.
func SaveEvalScores(ctx context.Context, pool *db.Pool, projectID, nodeID string, scoresJSON []byte) error {
	raw := pool.Raw()
	if raw == nil {
		return db.ErrNotConfigured
	}
	if !json.Valid(scoresJSON) {
		return errors.New("invalid eval_scores json")
	}

	tag, err := raw.Exec(ctx,
		`UPDATE conversation_nodes
		 SET eval_scores = $3::jsonb
		 WHERE id = $1::uuid AND project_id = $2::uuid`,
		nodeID, projectID, string(scoresJSON),
	)
	if err != nil {
		if isInvalidTextRepresentation(err) {
			return ErrNotFound
		}
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
