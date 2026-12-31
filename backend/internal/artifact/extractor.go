// Package artifact implements the deterministic artifact extraction rules from
// SPEC Section 1.2.
package artifact

import (
	"strings"
	"unicode/utf8"

	"forkcraft/backend/internal/ucas"
)

const (
	DefaultHTMLTitle     = "HTML Artifact"
	DefaultSVGTitle      = "SVG Artifact"
	DefaultMermaidTitle  = "Mermaid Diagram"
	DefaultMarkdownTitle = "Markdown Report"
)

type CodeBlock struct {
	Lang    string
	Content string
}

// ParseCodeBlocks extracts fenced code blocks (```lang ... ```) from markdown.
// Unclosed fences are ignored.
func ParseCodeBlocks(markdown string) []CodeBlock {
	text := strings.ReplaceAll(markdown, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	lines := strings.Split(text, "\n")

	var (
		blocks   []CodeBlock
		inBlock  bool
		fenceLen int
		lang     string
		buf      []string
	)
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if !inBlock {
			if ticks, info, ok := parseFenceOpen(trimmed); ok {
				inBlock = true
				fenceLen = ticks
				lang = info
				buf = buf[:0]
			}
			continue
		}
		if isFenceClose(trimmed, fenceLen) {
			blocks = append(blocks, CodeBlock{Lang: lang, Content: strings.Join(buf, "\n")})
			inBlock = false
			buf = buf[:0]
			continue
		}
		buf = append(buf, line)
	}
	return blocks
}

// ExtractFromContent extracts artifacts from a single message content.
// When category is doc_report and no HTML artifact is found, the entire content
// is stored as a markdown artifact.
func ExtractFromContent(content, category string) []ucas.Artifact {
	arts := extractFromCodeBlocks(content)
	if category == ucas.CategoryDocReport && !hasArtifactType(arts, ucas.ArtifactHTML) && strings.TrimSpace(content) != "" {
		arts = append(arts, markdownArtifact(content))
	}
	return arts
}

// ExtractFromDocument extracts artifacts from all assistant nodes of a UCAS
// document and applies the document-level doc_report markdown fallback.
func ExtractFromDocument(doc *ucas.Document) []ucas.Artifact {
	if doc == nil {
		return nil
	}
	var (
		arts                 []ucas.Artifact
		hasHTML              bool
		hasAssistant         bool
		lastAssistantContent string
	)
	for _, node := range doc.Nodes {
		if node.Role != ucas.RoleAssistant {
			continue
		}
		hasAssistant = true
		if strings.TrimSpace(node.Content) != "" {
			lastAssistantContent = node.Content
		}
		nodeArts := extractFromCodeBlocks(node.Content)
		for _, a := range nodeArts {
			if a.ArtifactType == ucas.ArtifactHTML {
				hasHTML = true
			}
		}
		arts = append(arts, nodeArts...)
	}
	if doc.Category == ucas.CategoryDocReport && !hasHTML && hasAssistant && strings.TrimSpace(lastAssistantContent) != "" {
		arts = append(arts, markdownArtifact(lastAssistantContent))
	}
	return arts
}

func extractFromCodeBlocks(content string) []ucas.Artifact {
	blocks := ParseCodeBlocks(content)
	var arts []ucas.Artifact

	if html, ok := pickHTML(blocks); ok {
		arts = append(arts, ucas.Artifact{
			ArtifactType: ucas.ArtifactHTML,
			Title:        DefaultHTMLTitle,
			SourceCode:   html,
		})
	}
	if svg, ok := pickSVG(blocks); ok {
		arts = append(arts, ucas.Artifact{
			ArtifactType: ucas.ArtifactSVG,
			Title:        DefaultSVGTitle,
			SourceCode:   svg,
		})
	}
	for _, b := range blocks {
		if b.Lang != "mermaid" {
			continue
		}
		if strings.TrimSpace(b.Content) == "" || len(b.Content) > ucas.MaxArtifactBytes {
			continue
		}
		arts = append(arts, ucas.Artifact{
			ArtifactType: ucas.ArtifactMermaid,
			Title:        DefaultMermaidTitle,
			SourceCode:   b.Content,
		})
	}
	return arts
}

func pickHTML(blocks []CodeBlock) (string, bool) {
	best := ""
	bestLen := -1
	for _, b := range blocks {
		if b.Lang != "html" && b.Lang != "htm" {
			continue
		}
		if !isEligibleHTML(b.Content) {
			continue
		}
		if len(b.Content) >= bestLen {
			best = b.Content
			bestLen = len(b.Content)
		}
	}
	return best, bestLen >= 0
}

func pickSVG(blocks []CodeBlock) (string, bool) {
	best := ""
	bestLen := -1
	for _, b := range blocks {
		if b.Lang != "svg" && b.Lang != "xml" {
			continue
		}
		if !isEligibleSVG(b.Content) {
			continue
		}
		if len(b.Content) >= bestLen {
			best = b.Content
			bestLen = len(b.Content)
		}
	}
	return best, bestLen >= 0
}

func isEligibleHTML(src string) bool {
	if src == "" || len(src) > ucas.MaxArtifactBytes {
		return false
	}
	lower := strings.ToLower(src)
	hasFullStructure := strings.Contains(lower, "<!doctype html") ||
		strings.Contains(lower, "<html") ||
		strings.Contains(lower, "<body")
	hasScriptCombo := strings.Contains(lower, "<script") &&
		(strings.Contains(lower, "<div") || strings.Contains(lower, "<canvas"))
	if !hasFullStructure && !hasScriptCombo {
		return false
	}
	// Isolated short snippets without complete HTML structure stay as markdown code blocks.
	if !hasFullStructure && utf8.RuneCountInString(src) < ucas.MinHTMLSnippetBytes {
		return false
	}
	return true
}

func isEligibleSVG(src string) bool {
	if len(src) > ucas.MaxArtifactBytes {
		return false
	}
	trimmed := strings.TrimSpace(strings.TrimPrefix(src, "\uFEFF"))
	lower := strings.ToLower(trimmed)
	if strings.HasPrefix(lower, "<?xml") {
		idx := strings.Index(lower, "?>")
		if idx < 0 {
			return false
		}
		trimmed = strings.TrimSpace(trimmed[idx+2:])
		lower = strings.ToLower(trimmed)
	}
	if !strings.HasPrefix(lower, "<svg") {
		return false
	}
	if len(lower) > 4 && !isRootBoundary(lower[4]) {
		return false
	}
	return strings.HasSuffix(lower, "</svg>")
}

func isRootBoundary(c byte) bool {
	switch c {
	case ' ', '\t', '\n', '\r', '>', '/':
		return true
	default:
		return false
	}
}

func parseFenceOpen(trimmed string) (int, string, bool) {
	if !strings.HasPrefix(trimmed, "```") {
		return 0, "", false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == '`' {
		n++
	}
	if n < 3 {
		return 0, "", false
	}
	rest := strings.TrimSpace(trimmed[n:])
	lang := ""
	if rest != "" {
		fields := strings.Fields(rest)
		if len(fields) > 0 {
			lang = strings.ToLower(fields[0])
		}
	}
	return n, lang, true
}

func isFenceClose(trimmed string, fenceLen int) bool {
	if trimmed == "" || !strings.HasPrefix(trimmed, "```") {
		return false
	}
	n := 0
	for n < len(trimmed) && trimmed[n] == '`' {
		n++
	}
	if n < fenceLen {
		return false
	}
	return strings.TrimSpace(trimmed[n:]) == ""
}

func markdownArtifact(content string) ucas.Artifact {
	return ucas.Artifact{
		ArtifactType: ucas.ArtifactMarkdown,
		Title:        DefaultMarkdownTitle,
		SourceCode:   content,
	}
}

func hasArtifactType(arts []ucas.Artifact, artifactType string) bool {
	for _, a := range arts {
		if a.ArtifactType == artifactType {
			return true
		}
	}
	return false
}
