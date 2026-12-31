// Package optimizer implements ForkCraft's one-shot prompt compression and
// 5-dimension LLM-as-a-Judge engine. All upstream LLM output is treated as
// untrusted input: JSON is extracted defensively, required fields are
// validated and numeric values are clamped to safe ranges.
package optimizer

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/url"
	"strings"

	"forkcraft/backend/internal/llm"
)

// MaxJSONResponseBytes caps how much of an upstream response body we read.
const MaxJSONResponseBytes = 2 << 20

// MaxPromptOutputRunes caps generated prompt fields to prevent memory bloat.
const MaxPromptOutputRunes = 20000

// Target describes the OpenAI-compatible upstream used for optimizer calls.
type Target struct {
	BaseURL  string
	APIKey   string
	Model    string
	Provider string
}

// ChatResult is the non-streaming chat completion result plus usage.
type ChatResult struct {
	Content  string
	TokenIn  int
	TokenOut int
}

// Error is a fixed-message upstream failure. It never carries API keys,
// request headers or raw upstream response bodies.
type Error struct {
	Code       string
	StatusCode int
	Message    string
	Err        error
}

func (e *Error) Error() string { return e.Message }

func (e *Error) Unwrap() error { return e.Err }

// ErrorCode extracts the stable code from an *Error, defaulting to UPSTREAM_ERROR.
func ErrorCode(err error) string {
	var optErr *Error
	if errors.As(err, &optErr) && optErr.Code != "" {
		return optErr.Code
	}
	return "UPSTREAM_ERROR"
}

type jsonChatRequest struct {
	Model          string         `json:"model"`
	Messages       []llm.Message  `json:"messages"`
	Stream         bool           `json:"stream"`
	Temperature    float64        `json:"temperature"`
	ResponseFormat responseFormat `json:"response_format"`
}

type responseFormat struct {
	Type string `json:"type"`
}

type jsonChatResponse struct {
	Choices []struct {
		Message struct {
			Content string `json:"content"`
		} `json:"message"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// RequestJSONChat issues one non-streaming OpenAI-compatible chat completion
// request with response_format {"type":"json_object"}. It respects ctx
// cancellation/deadlines and caps the upstream response body at 2MB.
func RequestJSONChat(
	ctx context.Context,
	client *http.Client,
	target Target,
	messages []llm.Message,
) (*ChatResult, error) {
	endpoint, err := completionsURL(target.BaseURL)
	if err != nil {
		return nil, &Error{Code: "INVALID_BASE_URL", Message: "无效的上游接口地址", Err: err}
	}
	if strings.TrimSpace(target.Model) == "" {
		return nil, &Error{Code: "INVALID_MODEL", Message: "缺少模型名称"}
	}

	payload, err := json.Marshal(jsonChatRequest{
		Model:          target.Model,
		Messages:       messages,
		Stream:         false,
		Temperature:    0.2,
		ResponseFormat: responseFormat{Type: "json_object"},
	})
	if err != nil {
		return nil, &Error{Code: "UPSTREAM_ERROR", Message: "请求编码失败", Err: err}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, &Error{Code: "INVALID_BASE_URL", Message: "无效的上游接口地址", Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if target.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+target.APIKey)
	}

	if client == nil {
		client = http.DefaultClient
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, classifyTransportError(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		// Drain a tiny amount so the connection can be reused; body is never surfaced.
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, statusError(resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxJSONResponseBytes+1))
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctxError(ctx)
		}
		return nil, &Error{Code: "UPSTREAM_READ", Message: "读取上游响应失败", Err: err}
	}
	if int64(len(body)) > MaxJSONResponseBytes {
		return nil, &Error{Code: "UPSTREAM_RESPONSE_TOO_LARGE", Message: "上游模型响应过大"}
	}

	var parsed jsonChatResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, &Error{Code: "UPSTREAM_BAD_RESPONSE", Message: "上游模型响应格式异常", Err: err}
	}
	if len(parsed.Choices) == 0 {
		return nil, &Error{Code: "UPSTREAM_EMPTY", Message: "上游模型返回为空"}
	}
	content := parsed.Choices[0].Message.Content
	if strings.TrimSpace(content) == "" {
		return nil, &Error{Code: "UPSTREAM_EMPTY", Message: "上游模型返回为空"}
	}

	result := &ChatResult{Content: content}
	if parsed.Usage != nil && (parsed.Usage.PromptTokens > 0 || parsed.Usage.CompletionTokens > 0) {
		result.TokenIn = parsed.Usage.PromptTokens
		result.TokenOut = parsed.Usage.CompletionTokens
	} else {
		var promptText strings.Builder
		for _, m := range messages {
			promptText.WriteString(m.Content)
			promptText.WriteByte('\n')
		}
		result.TokenIn = llm.EstimateTokens(promptText.String())
		result.TokenOut = llm.EstimateTokens(content)
	}
	return result, nil
}

// ExtractJSONObject tolerantly strips ```json / ``` code fences and any
// surrounding prose, then returns the outermost balanced {...} JSON object.
func ExtractJSONObject(raw string) ([]byte, error) {
	s := strings.TrimSpace(raw)
	s = strings.TrimPrefix(s, "\ufeff")
	if s == "" {
		return nil, errors.New("empty model output")
	}
	s = strings.TrimSpace(s)

	// Fast path: the whole output is already a JSON object.
	if strings.HasPrefix(s, "{") && json.Valid([]byte(s)) {
		if end, ok := findMatchingBrace(s, 0); ok && strings.TrimSpace(s[:end]) == s {
			return []byte(strings.TrimSpace(s[:end])), nil
		}
	}

	// Try fenced blocks first.
	if blocks := extractFencedBlocks(s); len(blocks) > 0 {
		for _, block := range blocks {
			if obj, ok := firstValidJSONObject(block); ok {
				return obj, nil
			}
		}
	}

	// Fallback: scan for the first valid balanced JSON object in raw text.
	if obj, ok := firstValidJSONObject(s); ok {
		return obj, nil
	}
	return nil, errors.New("no valid JSON object found")
}

func extractFencedBlocks(s string) []string {
	blocks := make([]string, 0, 2)
	rest := s
	for {
		idx := strings.Index(rest, "```")
		if idx < 0 {
			break
		}
		rest = rest[idx+3:]
		// Skip the remainder of the opening fence line (e.g. "json" / "JSON").
		if nl := strings.IndexByte(rest, '\n'); nl >= 0 {
			rest = rest[nl+1:]
		} else {
			break
		}
		end := strings.Index(rest, "```")
		if end < 0 {
			blocks = append(blocks, rest)
			break
		}
		blocks = append(blocks, rest[:end])
		rest = rest[end+3:]
		if len(blocks) >= 4 {
			break
		}
	}
	return blocks
}

func firstValidJSONObject(s string) ([]byte, bool) {
	const maxAttempts = 32
	attempts := 0
	for start := 0; start < len(s) && attempts < maxAttempts; {
		rel := strings.IndexByte(s[start:], '{')
		if rel < 0 {
			break
		}
		i := start + rel
		attempts++
		end, ok := findMatchingBrace(s, i)
		if !ok {
			// The first opening brace never balances: output is truncated, do not
			// descend into inner fragments and pretend they are complete objects.
			return nil, false
		}
		candidate := strings.TrimSpace(s[i:end])
		if strings.HasPrefix(candidate, "{") && json.Valid([]byte(candidate)) {
			var obj map[string]json.RawMessage
			if json.Unmarshal([]byte(candidate), &obj) == nil && obj != nil {
				return []byte(candidate), true
			}
		}
		start = i + 1
	}
	return nil, false
}

// findMatchingBrace scans from start (which must point at '{') and returns the
// exclusive end index of the balanced object, ignoring braces inside strings.
func findMatchingBrace(s string, start int) (int, bool) {
	if start < 0 || start >= len(s) || s[start] != '{' {
		return 0, false
	}
	depth := 0
	inString := false
	escaped := false
	for i := start; i < len(s); i++ {
		c := s[i]
		if inString {
			switch {
			case escaped:
				escaped = false
			case c == '\\':
				escaped = true
			case c == '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				return i + 1, true
			}
			if depth < 0 {
				return 0, false
			}
		}
	}
	return 0, false
}

func completionsURL(baseURL string) (string, error) {
	raw := strings.TrimSpace(baseURL)
	if raw == "" {
		return "", errors.New("empty base url")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return "", errors.New("invalid base url")
	}
	path := strings.TrimRight(u.Path, "/")
	if !strings.HasSuffix(path, "/chat/completions") {
		path += "/chat/completions"
	}
	u.Path = path
	u.RawQuery = ""
	u.Fragment = ""
	return u.String(), nil
}

func classifyTransportError(ctx context.Context, err error) *Error {
	if ctx.Err() != nil {
		return ctxError(ctx)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: "UPSTREAM_TIMEOUT", Message: "上游模型响应超时", Err: err}
	}
	return &Error{Code: "UPSTREAM_UNREACHABLE", Message: "无法连接上游模型服务", Err: err}
}

func ctxError(ctx context.Context) *Error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return &Error{Code: "UPSTREAM_TIMEOUT", Message: "上游模型响应超时", Err: ctx.Err()}
	}
	return &Error{Code: "CONTEXT_CANCELED", Message: "请求已取消", Err: ctx.Err()}
}

func statusError(status int) *Error {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return &Error{Code: "UPSTREAM_AUTH", StatusCode: status, Message: "上游模型鉴权失败"}
	case http.StatusTooManyRequests:
		return &Error{Code: "UPSTREAM_RATE_LIMIT", StatusCode: status, Message: "上游模型请求过于频繁"}
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return &Error{Code: "UPSTREAM_TIMEOUT", StatusCode: status, Message: "上游模型响应超时"}
	default:
		if status >= 500 {
			return &Error{Code: "UPSTREAM_ERROR", StatusCode: status, Message: "上游模型服务异常"}
		}
		return &Error{Code: "UPSTREAM_ERROR", StatusCode: status, Message: "上游模型调用失败"}
	}
}

// clampFloat clamps v into [min,max], guarding against NaN/Inf.
func clampFloat(v, min, max float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return min
	}
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func roundTo(v float64, places int) float64 {
	p := math.Pow10(places)
	return math.Round(v*p) / p
}

func truncateRunes(s string, max int) string {
	if max <= 0 {
		return ""
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	return string(runes[:max])
}

func trimStringSlice(items []string, maxItems, maxItemRunes int) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		trimmed := strings.TrimSpace(item)
		if trimmed == "" {
			continue
		}
		out = append(out, truncateRunes(trimmed, maxItemRunes))
		if len(out) >= maxItems {
			break
		}
	}
	return out
}
