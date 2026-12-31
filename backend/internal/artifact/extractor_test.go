package artifact

import (
	"strings"
	"testing"

	"forkcraft/backend/internal/ucas"
)

func TestParseCodeBlocks(t *testing.T) {
	md := "intro\r\n```HTML title=demo\r\n<div>a</div>\r\n```\r\nmid\r\n~~~go\r\nnot a fence\r\n~~~\r\n```js\r\nconsole.log(1)\r\n```\r\n```html\r\nunclosed"
	blocks := ParseCodeBlocks(md)
	if len(blocks) != 2 {
		t.Fatalf("len(blocks) = %d, want 2: %+v", len(blocks), blocks)
	}
	if blocks[0].Lang != "html" || blocks[0].Content != "<div>a</div>" {
		t.Errorf("block[0] = %+v", blocks[0])
	}
	if blocks[1].Lang != "js" || blocks[1].Content != "console.log(1)" {
		t.Errorf("block[1] = %+v", blocks[1])
	}
}

func TestExtractHTML(t *testing.T) {
	scriptDiv := "<script>" + strings.Repeat("var x=1;", 30) + "</script><div id=\"app\"></div>"
	scriptCanvas := "<script>" + strings.Repeat("var y=2;", 30) + "</script><canvas width=\"800\"></canvas>"
	big := "<!DOCTYPE html><html><body>" + strings.Repeat("a", ucas.MaxArtifactBytes) + "</body></html>"

	cases := []struct {
		name        string
		content     string
		wantExtract bool
		wantSource  string
	}{
		{
			name:        "doctype html",
			content:     "```html\n<!DOCTYPE html><html><body>hi</body></html>\n```",
			wantExtract: true,
			wantSource:  "<!DOCTYPE html><html><body>hi</body></html>",
		},
		{
			name:        "htm lang with uppercase tags",
			content:     "```htm\n<HTML><BODY>hi</BODY></HTML>\n```",
			wantExtract: true,
			wantSource:  "<HTML><BODY>hi</BODY></HTML>",
		},
		{
			name:        "body tag only",
			content:     "```html\n<body><p>hello</p></body>\n```",
			wantExtract: true,
			wantSource:  "<body><p>hello</p></body>",
		},
		{
			name:        "script plus div long enough",
			content:     "```html\n" + scriptDiv + "\n```",
			wantExtract: true,
			wantSource:  scriptDiv,
		},
		{
			name:        "script plus canvas long enough",
			content:     "```html\n" + scriptCanvas + "\n```",
			wantExtract: true,
			wantSource:  scriptCanvas,
		},
		{
			name:        "largest html block wins",
			content:     "```html\n<!DOCTYPE html><html><body>small</body></html>\n```\n\n```html\n<!DOCTYPE html><html><body>a much larger body here</body></html>\n```",
			wantExtract: true,
			wantSource:  "<!DOCTYPE html><html><body>a much larger body here</body></html>",
		},
		{
			name:        "tie picks last html block",
			content:     "```html\n<html><body>AAAA</body></html>\n```\n```html\n<html><body>BBBB</body></html>\n```",
			wantExtract: true,
			wantSource:  "<html><body>BBBB</body></html>",
		},
		{
			name:        "invalid largest ignored, smaller valid kept",
			content:     "```html\n<button>示例</button>\n```\n```html\n<!DOCTYPE html><html><body>ok</body></html>\n```",
			wantExtract: true,
			wantSource:  "<!DOCTYPE html><html><body>ok</body></html>",
		},
		{
			name:        "isolated button snippet rejected",
			content:     "```html\n<button>示例</button>\n```",
			wantExtract: false,
		},
		{
			name:        "short script div without full structure rejected",
			content:     "```html\n<script>alert(1)</script><div>x</div>\n```",
			wantExtract: false,
		},
		{
			name:        "long plain div without structure rejected",
			content:     "```html\n<div>" + strings.Repeat("x", 300) + "</div>\n```",
			wantExtract: false,
		},
		{
			name:        "over 512KB rejected",
			content:     "```html\n" + big + "\n```",
			wantExtract: false,
		},
		{
			name:        "non-html fence ignored",
			content:     "```markdown\n<!DOCTYPE html><html><body>hi</body></html>\n```",
			wantExtract: false,
		},
		{
			name:        "unclosed fence ignored",
			content:     "```html\n<!DOCTYPE html><html><body>hi</body></html>",
			wantExtract: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			arts := ExtractFromContent(tc.content, ucas.CategoryHTMLApp)
			var htmlArts []ucas.Artifact
			for _, a := range arts {
				if a.ArtifactType == ucas.ArtifactHTML {
					htmlArts = append(htmlArts, a)
				}
			}
			if !tc.wantExtract {
				if len(htmlArts) != 0 {
					t.Fatalf("unexpected html artifact: %+v", htmlArts)
				}
				return
			}
			if len(htmlArts) != 1 {
				t.Fatalf("html artifacts = %d, want 1: %+v", len(htmlArts), arts)
			}
			if htmlArts[0].SourceCode != tc.wantSource {
				t.Errorf("source_code = %q, want %q", htmlArts[0].SourceCode, tc.wantSource)
			}
			if htmlArts[0].Title == "" {
				t.Error("title should be populated")
			}
		})
	}
}

func TestExtractSVG(t *testing.T) {
	cases := []struct {
		name        string
		content     string
		wantExtract bool
	}{
		{"valid svg", "```svg\n<svg xmlns=\"http://www.w3.org/2000/svg\"><circle r=\"5\"/></svg>\n```", true},
		{"xml prolog", "```xml\n  <?xml version=\"1.0\" encoding=\"UTF-8\"?>\n  <svg viewBox=\"0 0 10 10\"></svg>  \n```", true},
		{"uppercase closing", "```svg\n<SVG><rect/></SVG>\n```", true},
		{"xml lang", "```xml\n<svg><g/></svg>\n```", true},
		{"non svg root", "```svg\n<div><svg></svg></div>\n```", false},
		{"missing closing tag", "```svg\n<svg><circle/></svg", false},
		{"missing closing tag entirely", "```svg\n<svg><circle/>\n```", false},
		{"svg prefix not root tag", "```svg\n<svganimation></svganimation>\n```", false},
		{"other lang", "```html\n<svg></svg>\n```", false},
		{"empty svg block", "```svg\n\n```", false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			arts := ExtractFromContent(tc.content, ucas.CategoryHTMLApp)
			svgCount := 0
			for _, a := range arts {
				if a.ArtifactType == ucas.ArtifactSVG {
					svgCount++
				}
			}
			if tc.wantExtract && svgCount != 1 {
				t.Fatalf("svgCount = %d, want 1 (arts=%+v)", svgCount, arts)
			}
			if !tc.wantExtract && svgCount != 0 {
				t.Fatalf("svgCount = %d, want 0", svgCount)
			}
		})
	}
}

func TestExtractMermaid(t *testing.T) {
	content := "```mermaid\ngraph TD\nA-->B\n```\n```mermaid\nsequenceDiagram\nA->>B: hi\n```\n```mermaid\n   \n```"
	arts := ExtractFromContent(content, ucas.CategoryHTMLApp)
	if len(arts) != 2 {
		t.Fatalf("len(arts) = %d, want 2: %+v", len(arts), arts)
	}
	if arts[0].ArtifactType != ucas.ArtifactMermaid || arts[0].SourceCode != "graph TD\nA-->B" {
		t.Errorf("arts[0] = %+v", arts[0])
	}
	if arts[1].ArtifactType != ucas.ArtifactMermaid || arts[1].SourceCode != "sequenceDiagram\nA->>B: hi" {
		t.Errorf("arts[1] = %+v", arts[1])
	}
}

func TestDocReportMarkdownFallback(t *testing.T) {
	t.Run("per content fallback", func(t *testing.T) {
		content := "## 市场分析报告\n\n第一段内容。"
		arts := ExtractFromContent(content, ucas.CategoryDocReport)
		if len(arts) != 1 || arts[0].ArtifactType != ucas.ArtifactMarkdown || arts[0].SourceCode != content {
			t.Fatalf("arts = %+v, want single markdown artifact with full content", arts)
		}
	})

	t.Run("document uses last assistant node", func(t *testing.T) {
		doc := &ucas.Document{
			Category: ucas.CategoryDocReport,
			Nodes: []ucas.Node{
				{ClientID: "n1", Role: ucas.RoleUser, Content: "写一份报告"},
				{ClientID: "n2", Role: ucas.RoleAssistant, Content: "初稿内容"},
				{ClientID: "n3", Role: ucas.RoleAssistant, Content: "最终报告内容"},
			},
		}
		arts := ExtractFromDocument(doc)
		if len(arts) != 1 {
			t.Fatalf("len(arts) = %d, want 1: %+v", len(arts), arts)
		}
		if arts[0].ArtifactType != ucas.ArtifactMarkdown || arts[0].SourceCode != "最终报告内容" {
			t.Errorf("artifact = %+v", arts[0])
		}
	})

	t.Run("document skips fallback when html exists", func(t *testing.T) {
		doc := &ucas.Document{
			Category: ucas.CategoryDocReport,
			Nodes: []ucas.Node{
				{ClientID: "n1", Role: ucas.RoleAssistant, Content: "```html\n<!DOCTYPE html><html><body>ok</body></html>\n```"},
				{ClientID: "n2", Role: ucas.RoleAssistant, Content: "补充说明文字"},
			},
		}
		arts := ExtractFromDocument(doc)
		if len(arts) != 1 || arts[0].ArtifactType != ucas.ArtifactHTML {
			t.Fatalf("arts = %+v, want only html", arts)
		}
	})

	t.Run("non doc_report has no markdown fallback", func(t *testing.T) {
		doc := &ucas.Document{
			Category: ucas.CategoryHTMLApp,
			Nodes: []ucas.Node{
				{ClientID: "n1", Role: ucas.RoleAssistant, Content: "纯文本回答"},
			},
		}
		if arts := ExtractFromDocument(doc); len(arts) != 0 {
			t.Fatalf("arts = %+v, want none", arts)
		}
		if arts := ExtractFromContent("纯文本回答", ucas.CategoryHTMLApp); len(arts) != 0 {
			t.Fatalf("arts = %+v, want none", arts)
		}
	})

	t.Run("user nodes ignored", func(t *testing.T) {
		doc := &ucas.Document{
			Category: ucas.CategoryDocReport,
			Nodes: []ucas.Node{
				{ClientID: "n1", Role: ucas.RoleUser, Content: "```html\n<!DOCTYPE html><html><body>u</body></html>\n```"},
			},
		}
		if arts := ExtractFromDocument(doc); len(arts) != 0 {
			t.Fatalf("arts = %+v, want none", arts)
		}
	})

	t.Run("nil document", func(t *testing.T) {
		if arts := ExtractFromDocument(nil); arts != nil {
			t.Fatalf("arts = %+v, want nil", arts)
		}
	})
}
