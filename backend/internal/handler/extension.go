package handler

import (
	"net/http"

	"forkcraft/backend/internal/httpx"
)

const (
	extensionSchemaVersion = "1.0"
	extensionCacheTTLHours = 24
	extensionUpdatedAt     = "2026-12-31T00:00:00Z"
)

// ExtensionAdapterSelectors maps to the CSS selectors consumed by the MV3 extension.
type ExtensionAdapterSelectors struct {
	Turn          string `json:"turn"`
	UserTurn      string `json:"user_turn"`
	AssistantTurn string `json:"assistant_turn"`
	Content       string `json:"content"`
	CodeBlock     string `json:"code_block"`
	CodeLanguage  string `json:"code_language"`
	Title         string `json:"title"`
}

// ExtensionAdapter describes one supported web chat platform.
type ExtensionAdapter struct {
	Platform     string                    `json:"platform"`
	Label        string                    `json:"label"`
	Domains      []string                  `json:"domains"`
	DefaultModel string                    `json:"default_model"`
	Selectors    ExtensionAdapterSelectors `json:"selectors"`
}

// ExtensionAdaptersData is the payload served to the Chrome extension.
type ExtensionAdaptersData struct {
	SchemaVersion string             `json:"schema_version"`
	UpdatedAt     string             `json:"updated_at"`
	CacheTTLHours int                `json:"cache_ttl_hours"`
	Platforms     []ExtensionAdapter `json:"platforms"`
}

// DefaultExtensionAdapters returns the built-in hot-updatable selector configs
// for the six supported web chat platforms.
func DefaultExtensionAdapters() []ExtensionAdapter {
	return []ExtensionAdapter{
		{
			Platform:     "deepseek",
			Label:        "DeepSeek",
			Domains:      []string{"chat.deepseek.com"},
			DefaultModel: "deepseek-r1",
			Selectors: ExtensionAdapterSelectors{
				Turn:          ".ds-message, [class*='ds-message'], [data-message-author-role]",
				UserTurn:      ".ds-message--user, [class*='message--user'], [data-message-author-role='user']",
				AssistantTurn: ".ds-message--assistant, [class*='message--assistant'], [data-message-author-role='assistant']",
				Content:       ".ds-markdown, .ds-message-markdown, [class*='markdown']",
				CodeBlock:     "pre code",
				CodeLanguage:  "pre code[class*='language-'], [class*='code-info'] [class*='language']",
				Title:         "title",
			},
		},
		{
			Platform:     "doubao",
			Label:        "豆包",
			Domains:      []string{"www.doubao.com", "doubao.com"},
			DefaultModel: "doubao-1-5-pro-32k",
			Selectors: ExtensionAdapterSelectors{
				Turn:          "[data-testid='send_message'], [data-testid='receive_message'], [class*='message-item']",
				UserTurn:      "[data-testid='send_message'], [class*='message-item'][class*='user']",
				AssistantTurn: "[data-testid='receive_message'], [class*='message-item'][class*='assistant']",
				Content:       "[data-testid='message_text_content'], .flow-markdown-body, [class*='markdown']",
				CodeBlock:     "pre code",
				CodeLanguage:  "pre code[class*='language-'], [class*='code-header'] [class*='language']",
				Title:         "title",
			},
		},
		{
			Platform:     "kimi",
			Label:        "Kimi",
			Domains:      []string{"kimi.moonshot.cn", "www.kimi.com", "kimi.com"},
			DefaultModel: "kimi-k2",
			Selectors: ExtensionAdapterSelectors{
				Turn:          ".chat-content-item, [class*='chat-item'], [class*='message-item']",
				UserTurn:      ".chat-content-item-user, [class*='chat-item'][class*='user'], [class*='message-item'][class*='user']",
				AssistantTurn: ".chat-content-item-assistant, [class*='chat-item'][class*='assistant'], [class*='message-item'][class*='assistant']",
				Content:       ".markdown, [class*='markdown-container'], [class*='segment-content']",
				CodeBlock:     "pre code",
				CodeLanguage:  "pre code[class*='language-'], [class*='code-block'] [class*='language']",
				Title:         "title",
			},
		},
		{
			Platform:     "qwen",
			Label:        "通义千问",
			Domains:      []string{"chat.qwen.ai", "tongyi.aliyun.com", "www.tongyi.com"},
			DefaultModel: "qwen-max",
			Selectors: ExtensionAdapterSelectors{
				Turn:          "[class*='message-item'], [class*='chat-message'], [data-role]",
				UserTurn:      "[data-role='user'], [class*='message-item'][class*='user']",
				AssistantTurn: "[data-role='assistant'], [class*='message-item'][class*='assistant'], [class*='message-item'][class*='bot']",
				Content:       "[class*='markdown'], [class*='response-content'], [class*='message-content']",
				CodeBlock:     "pre code",
				CodeLanguage:  "pre code[class*='language-'], [class*='code-block'] [class*='language']",
				Title:         "title",
			},
		},
		{
			Platform:     "chatgpt",
			Label:        "ChatGPT",
			Domains:      []string{"chatgpt.com", "chat.openai.com"},
			DefaultModel: "gpt-4o",
			Selectors: ExtensionAdapterSelectors{
				Turn:          "[data-message-author-role]",
				UserTurn:      "[data-message-author-role='user']",
				AssistantTurn: "[data-message-author-role='assistant']",
				Content:       ".markdown, .whitespace-pre-wrap",
				CodeBlock:     "pre code",
				CodeLanguage:  "pre code[class*='language-'], [class*='code-block'] [class*='language']",
				Title:         "title",
			},
		},
		{
			Platform:     "claude",
			Label:        "Claude",
			Domains:      []string{"claude.ai"},
			DefaultModel: "claude-sonnet-4",
			Selectors: ExtensionAdapterSelectors{
				Turn:          "[data-testid='user-message'], [data-testid='assistant-message'], .font-claude-message",
				UserTurn:      "[data-testid='user-message']",
				AssistantTurn: "[data-testid='assistant-message'], .font-claude-message",
				Content:       ".font-claude-message, [data-testid='user-message'], [class*='markdown']",
				CodeBlock:     "pre code",
				CodeLanguage:  "pre code[class*='language-'], [class*='code-block'] [class*='language']",
				Title:         "title",
			},
		},
	}
}

// ExtensionHandler serves hot-updatable extension adapter configurations.
type ExtensionHandler struct{}

func NewExtensionHandler() *ExtensionHandler {
	return &ExtensionHandler{}
}

// Adapters handles GET /api/v1/public/extension/adapters.
func (h *ExtensionHandler) Adapters(w http.ResponseWriter, r *http.Request) {
	reqID := httpx.RequestIDFromContext(r.Context())
	w.Header().Set("Cache-Control", "public, max-age=3600")
	httpx.WriteJSON(w, http.StatusOK, reqID, ExtensionAdaptersData{
		SchemaVersion: extensionSchemaVersion,
		UpdatedAt:     extensionUpdatedAt,
		CacheTTLHours: extensionCacheTTLHours,
		Platforms:     DefaultExtensionAdapters(),
	})
}
