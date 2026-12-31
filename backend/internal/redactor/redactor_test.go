package redactor

import (
	"encoding/json"
	"strings"
	"testing"

	"forkcraft/backend/internal/ucas"
)

type maskCase struct {
	name        string
	input       string
	wantText    string
	wantHit     Hit
	wantSecrets int
	wantPII     int
	wantHigh    bool
}

func placeholderFor(c Category) string {
	switch c {
	case CategoryAPIKey:
		return PlaceholderAPIKey
	case CategoryBearerToken:
		return PlaceholderToken
	case CategoryCloudKey:
		return PlaceholderCloudKey
	case CategoryPhone:
		return PlaceholderPhone
	case CategoryIDCard:
		return PlaceholderIDCard
	case CategoryEmail:
		return PlaceholderEmail
	case CategoryPrivateIP:
		return PlaceholderPrivateIP
	default:
		return ""
	}
}

func TestSevenRulesPositive(t *testing.T) {
	cases := []maskCase{
		// 1. API Key
		{"api key bare", "sk-1234567890abcdef1234567890", PlaceholderAPIKey, Hit{Category: CategoryAPIKey, Severity: SeverityHigh}, 1, 0, true},
		{"api key project", "key=sk-proj-abcdefghijklmnopqrstuvwx;", "key=" + PlaceholderAPIKey + ";", Hit{Category: CategoryAPIKey, Severity: SeverityHigh}, 1, 0, true},
		{"api key chinese context", "我的密钥 sk-AbCdEfGhIjKlMnOpQrStUv 请保密", "我的密钥 " + PlaceholderAPIKey + " 请保密", Hit{Category: CategoryAPIKey, Severity: SeverityHigh}, 1, 0, true},

		// 2. Bearer / JWT
		{"jwt bearer", "Authorization: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123", "Authorization: " + PlaceholderToken, Hit{Category: CategoryBearerToken, Severity: SeverityHigh}, 1, 0, true},
		{"bearer simple", "Bearer abcdef123456", PlaceholderToken, Hit{Category: CategoryBearerToken, Severity: SeverityHigh}, 1, 0, true},
		{"bearer with padding", "Header Bearer token-abc_123.xyz==", "Header " + PlaceholderToken, Hit{Category: CategoryBearerToken, Severity: SeverityHigh}, 1, 0, true},

		// 3. Cloud AK/SK (constructed at runtime to avoid triggering secret scanners on synthetic test fixtures)
		{"aliyun ak", "AK LT" + "AI5tAbCdEfGhIjKlMn1234 end", "AK " + PlaceholderCloudKey + " end", Hit{Category: CategoryCloudKey, Severity: SeverityHigh}, 1, 0, true},
		{"aws akia", "AK" + "IAIOSFODNN7EXAMPLE", PlaceholderCloudKey, Hit{Category: CategoryCloudKey, Severity: SeverityHigh}, 1, 0, true},
		{"tencent akid", "AK" + "IDabcdefghijklmnopqrstuvwxyz123456", PlaceholderCloudKey, Hit{Category: CategoryCloudKey, Severity: SeverityHigh}, 1, 0, true},

		// 4. Phone
		{"phone chinese", "手机号 13800138000，请联系", "手机号 " + PlaceholderPhone + "，请联系", Hit{Category: CategoryPhone, Severity: SeverityMedium}, 0, 1, false},
		{"phone punctuation", "tel:19912345678.", "tel:" + PlaceholderPhone + ".", Hit{Category: CategoryPhone, Severity: SeverityMedium}, 0, 1, false},
		{"phone parens", "(15012345678)", "(" + PlaceholderPhone + ")", Hit{Category: CategoryPhone, Severity: SeverityMedium}, 0, 1, false},

		// 5. ID card
		{"id card digits", "身份证 110101199003071234 号", "身份证 " + PlaceholderIDCard + " 号", Hit{Category: CategoryIDCard, Severity: SeverityHigh}, 0, 1, true},
		{"id card upper x", "11010519491231002X", PlaceholderIDCard, Hit{Category: CategoryIDCard, Severity: SeverityHigh}, 0, 1, true},
		{"id card lower x", "31010120001231123x", PlaceholderIDCard, Hit{Category: CategoryIDCard, Severity: SeverityHigh}, 0, 1, true},
		{"id card another", "440524198001010014", PlaceholderIDCard, Hit{Category: CategoryIDCard, Severity: SeverityHigh}, 0, 1, true},

		// 6. Email
		{"email basic", "user@example.com", PlaceholderEmail, Hit{Category: CategoryEmail, Severity: SeverityMedium}, 0, 1, false},
		{"email complex", "first.last+tag@sub.example.co.uk", PlaceholderEmail, Hit{Category: CategoryEmail, Severity: SeverityMedium}, 0, 1, false},
		{"email chinese context", "联系 12345@qq.com 谢谢", "联系 " + PlaceholderEmail + " 谢谢", Hit{Category: CategoryEmail, Severity: SeverityMedium}, 0, 1, false},

		// 7. Private IP
		{"private ip 10", "10.0.0.1", PlaceholderPrivateIP, Hit{Category: CategoryPrivateIP, Severity: SeverityMedium}, 0, 1, false},
		{"private ip 192", "192.168.1.100", PlaceholderPrivateIP, Hit{Category: CategoryPrivateIP, Severity: SeverityMedium}, 0, 1, false},
		{"private ip 172 start", "172.16.0.1", PlaceholderPrivateIP, Hit{Category: CategoryPrivateIP, Severity: SeverityMedium}, 0, 1, false},
		{"private ip 172 end", "172.31.255.255", PlaceholderPrivateIP, Hit{Category: CategoryPrivateIP, Severity: SeverityMedium}, 0, 1, false},
		{"private ip in url", "http://10.20.30.40:8080/api", "http://" + PlaceholderPrivateIP + ":8080/api", Hit{Category: CategoryPrivateIP, Severity: SeverityMedium}, 0, 1, false},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			masked, stats := Mask(tc.input)
			if masked != tc.wantText {
				t.Errorf("Mask() = %q, want %q", masked, tc.wantText)
			}
			if stats.SecretsMasked != tc.wantSecrets || stats.PIIMasked != tc.wantPII {
				t.Errorf("stats = %+v, want secrets=%d pii=%d", stats, tc.wantSecrets, tc.wantPII)
			}

			hits := Scan(tc.input)
			if len(hits) != 1 {
				t.Fatalf("Scan() len = %d, want 1: %+v", len(hits), hits)
			}
			h := hits[0]
			wantPlaceholder := placeholderFor(tc.wantHit.Category)
			if h.Category != tc.wantHit.Category || h.Severity != tc.wantHit.Severity || h.Placeholder != wantPlaceholder {
				t.Errorf("hit = %+v, want category=%s severity=%s placeholder=%s", h, tc.wantHit.Category, tc.wantHit.Severity, wantPlaceholder)
			}
			if tc.input[h.Start:h.End] == "" {
				t.Errorf("hit offsets [%d,%d) select empty slice", h.Start, h.End)
			}

			high := ScanHighRisk(tc.input)
			if tc.wantHigh && len(high) != 1 {
				t.Errorf("ScanHighRisk() len = %d, want 1", len(high))
			}
			if !tc.wantHigh && len(high) != 0 {
				t.Errorf("ScanHighRisk() len = %d, want 0", len(high))
			}
		})
	}
}

func TestBoundaryNegatives(t *testing.T) {
	cases := []struct {
		name  string
		input string
	}{
		// API key
		{"short sk-", "sk-short"},
		{"19 chars after sk-", "sk-1234567890123456789"},
		{"sk- embedded in word", "task-1234567890abcdef1234567890"},

		// Bearer
		{"bearer without token", "Bearer   "},
		{"bearer alone", "Bearer"},
		{"lowercase bearer", "bearer abcdef123456"},
		{"bearer word prefix", "Bearers abcdef123456"},

		// Cloud key
		{"LTAI too short", "LTAI1234567890"},
		{"AKIA too short", "AKIA123"},
		{"AKID too short", "AKIDabcdef"},
		{"AKIA lowercase", "AKIAiosfodnn7example"},
		{"LTAI no boundary", "xLTAI5tAbCdEfGhIjKlMn1234"},

		// Phone
		{"12 digits", "138001380001"},
		{"11 digits bad prefix", "12800138000"},
		{"10 digits", "1380013800"},
		{"embedded in order id", "编号113800138000"},
		{"starts with 2", "23800138000"},

		// ID card
		{"17 digits", "11010119900307123"},
		{"19 digits", "1101011990030712345"},
		{"bad month 13", "110101199013071234"},
		{"bad year 1880", "110101188001010014"},
		{"starts with 0", "010101199003071234"},
		{"bad checksum char letter", "11010119900307123A"},
		{"15 digit old id", "110101199003071"},

		// Email
		{"no tld", "user@example"},
		{"empty domain", "user@.com"},
		{"no local part", "@example.com"},
		{"one char tld", "user@example.c"},
		{"plain text", "hello world"},

		// Private IP
		{"public 8.8.8.8", "8.8.8.8"},
		{"172.15 public", "172.15.0.1"},
		{"172.32 public", "172.32.0.1"},
		{"192.169 public", "192.169.1.1"},
		{"110.1.1.1 not 10", "110.1.1.1"},
		{"1110.1.1.1", "1110.1.1.1"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if hits := Scan(tc.input); len(hits) != 0 {
				t.Errorf("Scan(%q) = %+v, want no hits", tc.input, hits)
			}
			masked, stats := Mask(tc.input)
			if masked != tc.input {
				t.Errorf("Mask(%q) = %q, want unchanged", tc.input, masked)
			}
			if stats != (Stats{}) {
				t.Errorf("stats = %+v, want zero", stats)
			}
		})
	}
}

func TestCombinedMaskAndStats(t *testing.T) {
	input := "key sk-1234567890abcdef1234567890, phone 13800138000, mail a@b.com, ip 192.168.0.1, token Bearer abc.def_123"
	masked, stats := Mask(input)
	want := "key " + PlaceholderAPIKey + ", phone " + PlaceholderPhone + ", mail " + PlaceholderEmail + ", ip " + PlaceholderPrivateIP + ", token " + PlaceholderToken
	if masked != want {
		t.Errorf("Mask() = %q, want %q", masked, want)
	}
	if stats.SecretsMasked != 2 || stats.PIIMasked != 3 {
		t.Errorf("stats = %+v, want secrets=2 pii=3", stats)
	}

	high := ScanHighRisk(input)
	if len(high) != 2 {
		t.Fatalf("ScanHighRisk() len = %d, want 2: %+v", len(high), high)
	}
	for _, h := range high {
		if h.Category != CategoryAPIKey && h.Category != CategoryBearerToken {
			t.Errorf("unexpected high risk category %s", h.Category)
		}
	}

	// Masking is idempotent.
	again, stats2 := Mask(masked)
	if again != masked || stats2 != (Stats{}) {
		t.Errorf("second Mask() = %q stats=%+v, want idempotent", again, stats2)
	}
}

func TestScanOffsetsSortedAndNonOverlapping(t *testing.T) {
	input := "a@b.com sk-1234567890abcdef1234567890 13800138000"
	hits := Scan(input)
	if len(hits) != 3 {
		t.Fatalf("Scan() len = %d, want 3", len(hits))
	}
	for i := 1; i < len(hits); i++ {
		if hits[i].Start < hits[i-1].End {
			t.Errorf("hits overlap or unsorted: %+v", hits)
		}
	}
	if input[hits[0].Start:hits[0].End] != "a@b.com" {
		t.Errorf("first hit slice = %q", input[hits[0].Start:hits[0].End])
	}
}

func TestMaskUCASDeepCopy(t *testing.T) {
	reasoning := "联系我 user@example.com，token=Bearer abcdef123456"
	doc := &ucas.Document{
		SchemaVersion:  "1.0",
		SourcePlatform: "manual",
		Title:          "report",
		Category:       "doc_report",
		RedactionStats: ucas.RedactionStats{SecretsMasked: 1, PIIMasked: 1},
		Nodes: []ucas.Node{
			{
				ClientID:  "n1",
				Role:      "assistant",
				Content:   "我的 key 是 sk-1234567890abcdef1234567890，电话 13800138000",
				Reasoning: &reasoning,
				Artifacts: []ucas.Artifact{
					{
						ArtifactType: "html",
						Title:        "a@b.com",
						SourceCode:   "<html><!-- 192.168.1.2 --></html>",
						Meta:         json.RawMessage(`{"x":1}`),
					},
				},
			},
		},
	}

	out, stats := MaskUCAS(doc)
	if stats.SecretsMasked != 2 || stats.PIIMasked != 4 {
		t.Errorf("stats = %+v, want secrets=2 pii=4", stats)
	}
	if out == doc {
		t.Fatal("MaskUCAS returned the same pointer")
	}
	if out.Nodes[0].Content != "我的 key 是 "+PlaceholderAPIKey+"，电话 "+PlaceholderPhone {
		t.Errorf("content not masked: %q", out.Nodes[0].Content)
	}
	if got := *out.Nodes[0].Reasoning; got != "联系我 "+PlaceholderEmail+"，token="+PlaceholderToken {
		t.Errorf("reasoning not masked: %q", got)
	}
	if out.Nodes[0].Artifacts[0].Title != PlaceholderEmail {
		t.Errorf("artifact title not masked: %q", out.Nodes[0].Artifacts[0].Title)
	}
	if out.Nodes[0].Artifacts[0].SourceCode != "<html><!-- "+PlaceholderPrivateIP+" --></html>" {
		t.Errorf("source_code not masked: %q", out.Nodes[0].Artifacts[0].SourceCode)
	}
	if out.RedactionStats.SecretsMasked != 3 || out.RedactionStats.PIIMasked != 5 {
		t.Errorf("doc stats = %+v, want accumulated secrets=3 pii=5", out.RedactionStats)
	}
	if !strings.Contains(doc.Nodes[0].Content, "sk-1234567890abcdef1234567890") {
		t.Error("input document was mutated")
	}
	if string(doc.Nodes[0].Artifacts[0].Meta) != `{"x":1}` {
		t.Error("meta was not preserved")
	}

	nilOut, nilStats := MaskUCAS(nil)
	if nilOut != nil || nilStats != (Stats{}) {
		t.Errorf("MaskUCAS(nil) = %v, %+v", nilOut, nilStats)
	}
}
