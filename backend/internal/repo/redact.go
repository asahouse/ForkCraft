package repo

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"forkcraft/backend/internal/db"
	"forkcraft/backend/internal/redactor"
)

// redactTally aggregates masking results across many text fields.
// Only counts are retained; raw or masked text is never stored here.
type redactTally struct {
	TotalHits  int
	ByCategory map[string]int
}

func (t *redactTally) mask(text string) string {
	masked, stats := redactor.Mask(text)
	hits := stats.SecretsMasked + stats.PIIMasked
	if hits == 0 {
		return masked
	}
	t.TotalHits += hits
	if t.ByCategory == nil {
		t.ByCategory = make(map[string]int)
	}
	for _, h := range redactor.Scan(text) {
		t.ByCategory[string(h.Category)]++
	}
	return masked
}

// RedactProjectForOwner re-runs PII/secret masking over the owner's draft
// project (title, summary, node content/reasoning, artifact title/source)
// inside a single transaction and returns aggregate hit counts.
func RedactProjectForOwner(ctx context.Context, pool *db.Pool, projectID, ownerID string) (int, map[string]int, error) {
	raw := pool.Raw()
	if raw == nil {
		return 0, nil, db.ErrNotConfigured
	}

	tx, err := raw.Begin(ctx)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var title string
	var summary *string
	err = tx.QueryRow(ctx,
		`SELECT title, summary FROM projects
		 WHERE id = $1::uuid AND owner_id = $2::uuid
		 FOR UPDATE`,
		projectID, ownerID,
	).Scan(&title, &summary)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) || isInvalidTextRepresentation(err) {
			return 0, nil, ErrNotFound
		}
		return 0, nil, err
	}

	var tally redactTally
	newTitle := tally.mask(title)
	var newSummary *string
	if summary != nil {
		s := tally.mask(*summary)
		newSummary = &s
	}

	nodeRows, err := tx.Query(ctx,
		`SELECT id::text, content, reasoning FROM conversation_nodes WHERE project_id = $1::uuid`,
		projectID,
	)
	if err != nil {
		return 0, nil, err
	}
	type nodeUpdate struct {
		id        string
		content   string
		reasoning *string
	}
	nodeUpdates := make([]nodeUpdate, 0)
	for nodeRows.Next() {
		var id, content string
		var reasoning *string
		if err := nodeRows.Scan(&id, &content, &reasoning); err != nil {
			nodeRows.Close()
			return 0, nil, err
		}
		newContent := tally.mask(content)
		var newReasoning *string
		if reasoning != nil {
			r := tally.mask(*reasoning)
			newReasoning = &r
		}
		contentChanged := newContent != content
		reasoningChanged := reasoning != nil && newReasoning != nil && *newReasoning != *reasoning
		if contentChanged || reasoningChanged {
			nodeUpdates = append(nodeUpdates, nodeUpdate{id: id, content: newContent, reasoning: newReasoning})
		}
	}
	if err := nodeRows.Err(); err != nil {
		nodeRows.Close()
		return 0, nil, err
	}
	nodeRows.Close()

	for _, u := range nodeUpdates {
		if _, err := tx.Exec(ctx,
			`UPDATE conversation_nodes SET content = $1, reasoning = $2 WHERE id = $3::uuid`,
			u.content, u.reasoning, u.id,
		); err != nil {
			return 0, nil, err
		}
	}

	artRows, err := tx.Query(ctx,
		`SELECT id::text, title, source_code FROM artifacts WHERE project_id = $1::uuid`,
		projectID,
	)
	if err != nil {
		return 0, nil, err
	}
	type artifactUpdate struct {
		id         string
		title      *string
		sourceCode *string
	}
	artUpdates := make([]artifactUpdate, 0)
	for artRows.Next() {
		var id string
		var artTitle, sourceCode *string
		if err := artRows.Scan(&id, &artTitle, &sourceCode); err != nil {
			artRows.Close()
			return 0, nil, err
		}
		var newArtTitle, newSourceCode *string
		if artTitle != nil {
			t := tally.mask(*artTitle)
			newArtTitle = &t
		}
		if sourceCode != nil {
			c := tally.mask(*sourceCode)
			newSourceCode = &c
		}
		titleChanged := artTitle != nil && newArtTitle != nil && *newArtTitle != *artTitle
		codeChanged := sourceCode != nil && newSourceCode != nil && *newSourceCode != *sourceCode
		if titleChanged || codeChanged {
			artUpdates = append(artUpdates, artifactUpdate{id: id, title: newArtTitle, sourceCode: newSourceCode})
		}
	}
	if err := artRows.Err(); err != nil {
		artRows.Close()
		return 0, nil, err
	}
	artRows.Close()

	for _, u := range artUpdates {
		if _, err := tx.Exec(ctx,
			`UPDATE artifacts SET title = $1, source_code = $2 WHERE id = $3::uuid`,
			u.title, u.sourceCode, u.id,
		); err != nil {
			return 0, nil, err
		}
	}

	titleChanged := newTitle != title
	summaryChanged := summary != nil && newSummary != nil && *newSummary != *summary
	if titleChanged || summaryChanged {
		if _, err := tx.Exec(ctx,
			`UPDATE projects SET title = $1, summary = $2, updated_at = NOW() WHERE id = $3::uuid`,
			newTitle, newSummary, projectID,
		); err != nil {
			return 0, nil, err
		}
	} else if tally.TotalHits > 0 {
		if _, err := tx.Exec(ctx,
			`UPDATE projects SET updated_at = NOW() WHERE id = $1::uuid`,
			projectID,
		); err != nil {
			return 0, nil, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, nil, err
	}
	if tally.ByCategory == nil {
		tally.ByCategory = map[string]int{}
	}
	return tally.TotalHits, tally.ByCategory, nil
}
