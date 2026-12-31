package redactor

import (
	"encoding/json"
	"sort"
	"strings"

	"forkcraft/backend/internal/ucas"
)

type Hit struct {
	Category    Category `json:"category"`
	Severity    Severity `json:"severity"`
	Placeholder string   `json:"placeholder"`
	Start       int      `json:"start"`
	End         int      `json:"end"`
}

type Stats struct {
	SecretsMasked int `json:"secrets_masked"`
	PIIMasked     int `json:"pii_masked"`
}

// Scan finds all non-overlapping sensitive hits, sorted by position.
func Scan(text string) []Hit {
	if text == "" {
		return nil
	}
	var candidates []Hit
	for _, r := range rules {
		for _, loc := range r.re.FindAllStringIndex(text, -1) {
			start, end := loc[0], loc[1]
			if start >= end {
				continue
			}
			if r.digitBoundary {
				if start > 0 && isDigit(text[start-1]) {
					continue
				}
				if end < len(text) && isDigit(text[end]) {
					continue
				}
			}
			candidates = append(candidates, Hit{
				Category:    r.category,
				Severity:    r.severity,
				Placeholder: r.placeholder,
				Start:       start,
				End:         end,
			})
		}
	}
	if len(candidates) == 0 {
		return nil
	}

	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].Start != candidates[j].Start {
			return candidates[i].Start < candidates[j].Start
		}
		if candidates[i].End != candidates[j].End {
			return candidates[i].End > candidates[j].End
		}
		return candidates[i].Severity == SeverityHigh && candidates[j].Severity != SeverityHigh
	})

	selected := make([]Hit, 0, len(candidates))
	lastEnd := -1
	for _, h := range candidates {
		if h.Start < lastEnd {
			continue
		}
		selected = append(selected, h)
		lastEnd = h.End
	}
	return selected
}

// ScanHighRisk returns only hits that block public publishing.
func ScanHighRisk(text string) []Hit {
	all := Scan(text)
	if len(all) == 0 {
		return nil
	}
	var high []Hit
	for _, h := range all {
		if h.Severity == SeverityHigh {
			high = append(high, h)
		}
	}
	return high
}

// Mask replaces every sensitive hit with its placeholder and returns stats.
func Mask(text string) (string, Stats) {
	var stats Stats
	hits := Scan(text)
	if len(hits) == 0 {
		return text, stats
	}

	var b strings.Builder
	b.Grow(len(text))
	last := 0
	for _, h := range hits {
		b.WriteString(text[last:h.Start])
		b.WriteString(h.Placeholder)
		last = h.End
		if isSecretCategory(h.Category) {
			stats.SecretsMasked++
		} else {
			stats.PIIMasked++
		}
	}
	b.WriteString(text[last:])
	return b.String(), stats
}

// MaskUCAS deep-copies a UCAS document and masks conversation content, reasoning,
// and artifact fields. The input document is never mutated.
func MaskUCAS(doc *ucas.Document) (*ucas.Document, Stats) {
	if doc == nil {
		return nil, Stats{}
	}
	out := *doc
	out.Nodes = make([]ucas.Node, len(doc.Nodes))
	var total Stats

	maskField := func(s string) string {
		masked, st := Mask(s)
		total.SecretsMasked += st.SecretsMasked
		total.PIIMasked += st.PIIMasked
		return masked
	}

	for i, node := range doc.Nodes {
		nn := node
		nn.Content = maskField(node.Content)
		if node.ParentClientID != nil {
			p := *node.ParentClientID
			nn.ParentClientID = &p
		}
		if node.Reasoning != nil {
			r := maskField(*node.Reasoning)
			nn.Reasoning = &r
		}
		if node.ModelName != nil {
			m := *node.ModelName
			nn.ModelName = &m
		}
		if node.Artifacts != nil {
			arts := make([]ucas.Artifact, len(node.Artifacts))
			for j, art := range node.Artifacts {
				aa := art
				aa.Title = maskField(art.Title)
				aa.SourceCode = maskField(art.SourceCode)
				if art.Meta != nil {
					aa.Meta = append(json.RawMessage(nil), art.Meta...)
				}
				arts[j] = aa
			}
			nn.Artifacts = arts
		}
		out.Nodes[i] = nn
	}

	out.RedactionStats.SecretsMasked += total.SecretsMasked
	out.RedactionStats.PIIMasked += total.PIIMasked
	return &out, total
}

func isDigit(b byte) bool {
	return b >= '0' && b <= '9'
}

func isSecretCategory(c Category) bool {
	switch c {
	case CategoryAPIKey, CategoryBearerToken, CategoryCloudKey:
		return true
	default:
		return false
	}
}
