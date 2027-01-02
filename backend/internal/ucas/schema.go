// Package ucas defines the frozen UCAS v1.0 data contract (SPEC Section 1.1).
package ucas

import "encoding/json"

const (
	SchemaVersion = "1.0"

	MaxNodes            = 100
	MaxTitleRunes       = 200
	MaxArtifactBytes    = 524288 // 512KB, UTF-8 byte limit for source_code
	MinHTMLSnippetBytes = 200
)

// Enum values for UCAS v1.0.
const (
	PlatformDeepSeek = "deepseek"
	PlatformDoubao   = "doubao"
	PlatformKimi     = "kimi"
	PlatformQwen     = "qwen"
	PlatformChatGPT  = "chatgpt"
	PlatformClaude   = "claude"
	PlatformManual   = "manual"

	PlatformQoder     = "qoder"
	PlatformTrae      = "trae"
	PlatformMiniMax   = "minimax"
	PlatformCursor    = "cursor"
	PlatformZhipu     = "zhipu"
	PlatformYuanbao   = "yuanbao"
	PlatformWenxin    = "wenxin"
	PlatformStepfun   = "stepfun"
	PlatformWorkBuddy = "workbuddy"

	CategoryHTMLApp      = "html_app"
	CategoryDocReport    = "doc_report"
	CategoryImageGallery = "image_gallery"

	RoleSystem    = "system"
	RoleUser      = "user"
	RoleAssistant = "assistant"

	ArtifactHTML     = "html"
	ArtifactSVG      = "svg"
	ArtifactMermaid  = "mermaid"
	ArtifactMarkdown = "markdown"
	ArtifactImage    = "image"
)

var (
	ValidSourcePlatforms = map[string]struct{}{
		PlatformDeepSeek:  {},
		PlatformDoubao:    {},
		PlatformKimi:      {},
		PlatformQwen:      {},
		PlatformChatGPT:   {},
		PlatformClaude:    {},
		PlatformManual:    {},
		PlatformQoder:     {},
		PlatformTrae:      {},
		PlatformMiniMax:   {},
		PlatformCursor:    {},
		PlatformZhipu:     {},
		PlatformYuanbao:   {},
		PlatformWenxin:    {},
		PlatformStepfun:   {},
		PlatformWorkBuddy: {},
	}
	ValidCategories = map[string]struct{}{
		CategoryHTMLApp:      {},
		CategoryDocReport:    {},
		CategoryImageGallery: {},
	}
	ValidRoles = map[string]struct{}{
		RoleSystem:    {},
		RoleUser:      {},
		RoleAssistant: {},
	}
	ValidArtifactTypes = map[string]struct{}{
		ArtifactHTML:     {},
		ArtifactSVG:      {},
		ArtifactMermaid:  {},
		ArtifactMarkdown: {},
		ArtifactImage:    {},
	}
)

type Document struct {
	SchemaVersion      string         `json:"schema_version"`
	SourcePlatform     string         `json:"source_platform"`
	SourceURL          string         `json:"source_url"`
	Title              string         `json:"title"`
	Category           string         `json:"category"`
	ExportedAt         string         `json:"exported_at"`
	RedactionConfirmed bool           `json:"redaction_confirmed"`
	RedactionStats     RedactionStats `json:"redaction_stats"`
	Nodes              []Node         `json:"nodes"`
}

type RedactionStats struct {
	SecretsMasked int `json:"secrets_masked"`
	PIIMasked     int `json:"pii_masked"`
}

type Node struct {
	ClientID       string     `json:"client_id"`
	ParentClientID *string    `json:"parent_client_id"`
	BranchLabel    string     `json:"branch_label"`
	Role           string     `json:"role"`
	Content        string     `json:"content"`
	Reasoning      *string    `json:"reasoning"`
	ModelName      *string    `json:"model_name"`
	Artifacts      []Artifact `json:"artifacts"`
}

type Artifact struct {
	ArtifactType string          `json:"artifact_type"`
	Title        string          `json:"title"`
	SourceCode   string          `json:"source_code"`
	Meta         json.RawMessage `json:"meta,omitempty"`
}
