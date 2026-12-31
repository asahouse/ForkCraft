package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const maxSSEScanBytes = 1 << 20

type Message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type StreamCallbacks struct {
	OnReasoning func(delta string)
	OnContent   func(delta string)
}

type StreamResult struct {
	Content       string
	Reasoning     string
	TokenIn       int
	TokenOut      int
	UsageReported bool
	TTFT          time.Duration
	Latency       time.Duration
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

// ErrorCode extracts the stable error code from an *Error; unknown errors map
// to UPSTREAM_ERROR.
func ErrorCode(err error) string {
	var llmErr *Error
	if errors.As(err, &llmErr) && llmErr.Code != "" {
		return llmErr.Code
	}
	return "UPSTREAM_ERROR"
}

type Client struct {
	HTTPClient *http.Client
}

func NewClient() *Client {
	return &Client{HTTPClient: &http.Client{}}
}

func (c *Client) httpClient() *http.Client {
	if c != nil && c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type chatCompletionRequest struct {
	Model         string        `json:"model"`
	Messages      []Message     `json:"messages"`
	Stream        bool          `json:"stream"`
	StreamOptions streamOptions `json:"stream_options"`
}

type streamChunk struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			Reasoning        string `json:"reasoning"`
		} `json:"delta"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
}

// StreamChat calls an OpenAI-compatible /chat/completions endpoint with
// stream:true and stream_options.include_usage:true, invoking callbacks for each
// delta and returning accumulated content, reasoning and token usage.
// Canceling ctx aborts the upstream request and closes the response body.
func (c *Client) StreamChat(
	ctx context.Context,
	baseURL, apiKey, model string,
	messages []Message,
	cb StreamCallbacks,
) (*StreamResult, error) {
	endpoint, err := completionsURL(baseURL)
	if err != nil {
		return nil, &Error{Code: "INVALID_BASE_URL", Message: "无效的上游接口地址", Err: err}
	}

	payload, err := json.Marshal(chatCompletionRequest{
		Model:         model,
		Messages:      messages,
		Stream:        true,
		StreamOptions: streamOptions{IncludeUsage: true},
	})
	if err != nil {
		return nil, &Error{Code: "UPSTREAM_ERROR", Message: "请求编码失败", Err: err}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return nil, &Error{Code: "INVALID_BASE_URL", Message: "无效的上游接口地址", Err: err}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	start := time.Now()
	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, classifyTransportError(ctx, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, statusError(resp.StatusCode)
	}

	stopWatch := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			_ = resp.Body.Close()
		case <-stopWatch:
		}
	}()
	defer close(stopWatch)

	scanner := bufio.NewScanner(resp.Body)
	scanner.Buffer(make([]byte, 0, 64*1024), maxSSEScanBytes)

	var (
		contentBuf   strings.Builder
		reasoningBuf strings.Builder
		usageSeen    bool
		firstDelta   bool
		result       = &StreamResult{}
	)

	for scanner.Scan() {
		line := strings.TrimSpace(strings.TrimRight(scanner.Text(), "\r"))
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}

		var chunk streamChunk
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}

		if len(chunk.Choices) > 0 {
			delta := chunk.Choices[0].Delta
			reasoning := delta.ReasoningContent
			if reasoning == "" {
				reasoning = delta.Reasoning
			}
			if reasoning != "" {
				if !firstDelta {
					firstDelta = true
					result.TTFT = time.Since(start)
				}
				reasoningBuf.WriteString(reasoning)
				if cb.OnReasoning != nil {
					cb.OnReasoning(reasoning)
				}
			}
			if delta.Content != "" {
				if !firstDelta {
					firstDelta = true
					result.TTFT = time.Since(start)
				}
				contentBuf.WriteString(delta.Content)
				if cb.OnContent != nil {
					cb.OnContent(delta.Content)
				}
			}
		}
		if chunk.Usage != nil {
			usageSeen = true
			result.TokenIn = chunk.Usage.PromptTokens
			result.TokenOut = chunk.Usage.CompletionTokens
		}
	}

	if ctx.Err() != nil {
		return nil, ctxError(ctx)
	}
	if err := scanner.Err(); err != nil {
		return nil, &Error{Code: "UPSTREAM_STREAM", Message: "上游模型流式传输中断", Err: err}
	}

	result.Content = contentBuf.String()
	result.Reasoning = reasoningBuf.String()

	if !usageSeen || (result.TokenIn == 0 && result.TokenOut == 0) {
		var promptText strings.Builder
		for _, m := range messages {
			promptText.WriteString(m.Content)
			promptText.WriteByte('\n')
		}
		result.TokenIn = EstimateTokens(promptText.String())
		result.TokenOut = EstimateTokens(result.Content + result.Reasoning)
		result.UsageReported = false
	} else {
		result.UsageReported = true
	}
	result.Latency = time.Since(start)
	return result, nil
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
