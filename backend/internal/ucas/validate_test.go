package ucas

import (
	"encoding/json"
	"strings"
	"testing"
)

func strPtr(s string) *string { return &s }

func validDoc() *Document {
	return &Document{
		SchemaVersion:      "1.0",
		SourcePlatform:     "deepseek",
		SourceURL:          "https://chat.deepseek.com/abc",
		Title:              "3D 交互太阳系网页生成过程",
		Category:           "html_app",
		ExportedAt:         "2026-12-30T14:00:00Z",
		RedactionConfirmed: true,
		RedactionStats:     RedactionStats{SecretsMasked: 1, PIIMasked: 2},
		Nodes: []Node{
			{
				ClientID:       "n1",
				ParentClientID: nil,
				BranchLabel:    "main",
				Role:           "user",
				Content:        "写一个 3D 太阳系",
			},
			{
				ClientID:       "n2",
				ParentClientID: strPtr("n1"),
				BranchLabel:    "main",
				Role:           "assistant",
				Content:        "完整代码如下",
				Reasoning:      strPtr("先确定 CDN"),
				ModelName:      strPtr("deepseek-r1"),
				Artifacts: []Artifact{
					{
						ArtifactType: "html",
						Title:        "Solar System",
						SourceCode:   "<!DOCTYPE html><html><body>hi</body></html>",
						Meta:         json.RawMessage(`{"viewport":"desktop"}`),
					},
				},
			},
		},
	}
}

func TestValidateValidDocuments(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*Document)
	}{
		{"minimal valid", func(d *Document) {}},
		{"null optional fields", func(d *Document) {
			d.Nodes = []Node{{ClientID: "n1", Role: "system", Content: "x"}}
		}},
		{"title exactly 200 runes", func(d *Document) {
			d.Title = strings.Repeat("太", 200)
		}},
		{"100 nodes chain", func(d *Document) {
			nodes := make([]Node, maxNodesForTest())
			for i := range nodes {
				nodes[i] = Node{ClientID: "n" + itoa(i), Role: "user", Content: "x"}
				if i > 0 {
					nodes[i].ParentClientID = strPtr("n" + itoa(i-1))
				}
			}
			d.Nodes = nodes
		}},
		{"diamond DAG", func(d *Document) {
			d.Nodes = []Node{
				{ClientID: "a", Role: "user", Content: "a"},
				{ClientID: "b", ParentClientID: strPtr("a"), Role: "assistant", Content: "b"},
				{ClientID: "c", ParentClientID: strPtr("a"), Role: "assistant", Content: "c"},
				{ClientID: "d", ParentClientID: strPtr("b"), Role: "user", Content: "d"},
				{ClientID: "e", ParentClientID: strPtr("c"), Role: "user", Content: "e"},
			}
		}},
		{"all platforms and artifact types", func(d *Document) {
			for p := range ValidSourcePlatforms {
				dd := validDoc()
				dd.SourcePlatform = p
				if errs := Validate(dd); len(errs) != 0 {
					t.Errorf("platform %s rejected: %+v", p, errs)
				}
			}
			d.Nodes[1].Artifacts = nil
			for at := range ValidArtifactTypes {
				d.Nodes[1].Artifacts = append(d.Nodes[1].Artifacts, Artifact{ArtifactType: at, Title: "t", SourceCode: "code"})
			}
		}},
		{"source_code exactly 524288 bytes", func(d *Document) {
			d.Nodes[1].Artifacts[0].SourceCode = strings.Repeat("a", MaxArtifactBytes)
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			doc := validDoc()
			tc.mutate(doc)
			if errs := Validate(doc); len(errs) != 0 {
				t.Fatalf("Validate() unexpected errors: %+v", errs)
			}
		})
	}
}

func maxNodesForTest() int { return MaxNodes }

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

func TestValidateInvalidDocuments(t *testing.T) {
	cases := []struct {
		name      string
		mutate    func(*Document)
		wantField string
	}{
		{"nil document", nil, "document"},
		{"bad schema version", func(d *Document) { d.SchemaVersion = "2.0" }, "schema_version"},
		{"bad source platform", func(d *Document) { d.SourcePlatform = "unknown" }, "source_platform"},
		{"bad category", func(d *Document) { d.Category = "video" }, "category"},
		{"empty title", func(d *Document) { d.Title = "   " }, "title"},
		{"title too long", func(d *Document) { d.Title = strings.Repeat("太", 201) }, "title"},
		{"zero nodes", func(d *Document) { d.Nodes = nil }, "nodes"},
		{"too many nodes", func(d *Document) {
			nodes := make([]Node, MaxNodes+1)
			for i := range nodes {
				nodes[i] = Node{ClientID: "n" + itoa(i), Role: "user", Content: "x"}
			}
			d.Nodes = nodes
		}, "nodes"},
		{"empty client id", func(d *Document) { d.Nodes[0].ClientID = " " }, "nodes[0].client_id"},
		{"duplicate client id", func(d *Document) { d.Nodes[1].ClientID = "n1" }, "nodes[1].client_id"},
		{"bad role", func(d *Document) { d.Nodes[0].Role = "tool" }, "nodes[0].role"},
		{"empty content", func(d *Document) { d.Nodes[0].Content = " \n\t " }, "nodes[0].content"},
		{"bad artifact type", func(d *Document) { d.Nodes[1].Artifacts[0].ArtifactType = "pdf" }, "nodes[1].artifacts[0].artifact_type"},
		{"artifact too large", func(d *Document) {
			d.Nodes[1].Artifacts[0].SourceCode = strings.Repeat("a", MaxArtifactBytes+1)
		}, "nodes[1].artifacts[0].source_code"},
		{"dangling parent", func(d *Document) { d.Nodes[1].ParentClientID = strPtr("missing") }, "nodes[1].parent_client_id"},
		{"self parent", func(d *Document) { d.Nodes[0].ParentClientID = strPtr("n1") }, "nodes[0].parent_client_id"},
		{"two node cycle", func(d *Document) { d.Nodes[0].ParentClientID = strPtr("n2") }, "nodes[0].parent_client_id"},
		{"three node cycle", func(d *Document) {
			d.Nodes = []Node{
				{ClientID: "a", ParentClientID: strPtr("c"), Role: "user", Content: "a"},
				{ClientID: "b", ParentClientID: strPtr("a"), Role: "user", Content: "b"},
				{ClientID: "c", ParentClientID: strPtr("b"), Role: "user", Content: "c"},
			}
		}, "nodes[0].parent_client_id"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var doc *Document
			if tc.mutate != nil {
				doc = validDoc()
				tc.mutate(doc)
			}
			errs := Validate(doc)
			if len(errs) == 0 {
				t.Fatalf("Validate() expected errors, got none")
			}
			found := false
			for _, e := range errs {
				if e.Field == tc.wantField {
					found = true
				}
				if e.Message == "" {
					t.Errorf("empty message for %s", e.Field)
				}
				// Errors must never echo raw content.
				if strings.Contains(e.Message, "写一个") || strings.Contains(e.Message, "<!DOCTYPE") {
					t.Errorf("error message leaked content: %+v", e)
				}
			}
			if !found {
				t.Fatalf("expected field error on %q, got %+v", tc.wantField, errs)
			}
		})
	}
}

func TestValidSourcePlatformsExpandedToSixteen(t *testing.T) {
	want := []string{
		PlatformQoder, PlatformTrae, PlatformMiniMax, PlatformCursor,
		PlatformClaude, PlatformChatGPT,
		PlatformDeepSeek, PlatformDoubao, PlatformKimi, PlatformQwen,
		PlatformZhipu, PlatformYuanbao, PlatformWenxin, PlatformStepfun,
		PlatformWorkBuddy,
		PlatformManual,
	}
	if len(ValidSourcePlatforms) != len(want) {
		t.Fatalf("ValidSourcePlatforms count = %d, want %d", len(ValidSourcePlatforms), len(want))
	}
	for _, p := range want {
		if _, ok := ValidSourcePlatforms[p]; !ok {
			t.Errorf("platform %q missing from ValidSourcePlatforms", p)
		}
		doc := validDoc()
		doc.SourcePlatform = p
		if errs := Validate(doc); len(errs) != 0 {
			t.Errorf("platform %q rejected: %+v", p, errs)
		}
	}
}

func TestValidateCollectsMultipleErrors(t *testing.T) {
	doc := validDoc()
	doc.SchemaVersion = "0.9"
	doc.Title = ""
	doc.Nodes[0].Role = "robot"
	errs := Validate(doc)
	if len(errs) < 3 {
		t.Fatalf("expected at least 3 errors, got %+v", errs)
	}
}
