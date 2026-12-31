package optimizer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"forkcraft/backend/internal/llm"
)

const (
	maxRemovedNoiseItems = 20
	maxConstraintsItems  = 30
	maxNoiseItemRunes    = 500
	maxConstraintRunes   = 300
	maxHistoryTurnRunes  = 40000
	maxHistoryTotalRunes = 200000
)

// DialogueTurn is one message from the conversation history to compress.
type DialogueTurn struct {
	NodeID  string
	Role    string
	Content string
}

// CompressResult strictly matches Spec Section 4.2-A.
type CompressResult struct {
	OptimizedSystemPrompt   string   `json:"optimized_system_prompt"`
	OptimizedUserPrompt     string   `json:"optimized_user_prompt"`
	RemovedNoiseSummary     []string `json:"removed_noise_summary"`
	EstimatedTokenSavingPct float64  `json:"estimated_token_saving_pct"`
	KeyConstraintsPreserved []string `json:"key_constraints_preserved"`
}

type rawCompressResult struct {
	OptimizedSystemPrompt   string   `json:"optimized_system_prompt"`
	OptimizedUserPrompt     string   `json:"optimized_user_prompt"`
	RemovedNoiseSummary     []string `json:"removed_noise_summary"`
	EstimatedTokenSavingPct *float64 `json:"estimated_token_saving_pct"`
	KeyConstraintsPreserved []string `json:"key_constraints_preserved"`
}

const compressSystemPrompt = `你是资深上下文工程师（Context Engineer）。给定一段包含多轮试错、纠错、补充需求的 AI 对话历史（最终产出为一个交互式 HTML 或结构化研报），请彻底剔除中间报错弯路、寒暄和已被推翻的旧需求，将所有最终生效的视觉风格、交互逻辑、技术栈约束、边界容错提炼为可直接 1 轮直出最终同等质量产物的 System Prompt + User Prompt。

硬性规则：
1. 彻底剔除中间报错排查、寒暄客套、重复确认以及后续已被推翻的旧需求；只保留最终生效的约束。
2. 若多轮需求存在冲突，以最后一轮生效的明确需求为准，并在 removed_noise_summary 中说明合并了哪些冲突。
3. optimized_system_prompt 与 optimized_user_prompt 必须可直接发给模型一轮复现最终产物，内容具体、可执行、无历史噪音。
4. estimated_token_saving_pct 必须是 0 到 100 之间的数字，表示相对原始对话预估节省的 Token 百分比。
5. 所有字段均为必填项且非空；removed_noise_summary 与 key_constraints_preserved 必须是字符串数组。

只输出一个合法 JSON 对象（不要 Markdown 代码围栏，不要任何额外解释文字），字段严格如下：
{
  "optimized_system_prompt": "优化后的 System Prompt",
  "optimized_user_prompt": "优化后的 User Prompt",
  "removed_noise_summary": ["剔除了哪些噪音与旧需求"],
  "estimated_token_saving_pct": 0,
  "key_constraints_preserved": ["必须保留的关键约束"]
}`

// Compress calls the upstream model to compress a multi-turn dialogue into a
// one-shot prompt pair. The upstream JSON is validated and clamped.
func Compress(
	ctx context.Context,
	client *http.Client,
	target Target,
	turns []DialogueTurn,
) (*CompressResult, *ChatResult, error) {
	if len(turns) == 0 {
		return nil, nil, errors.New("empty dialogue history")
	}

	messages := []llm.Message{
		{Role: "system", Content: compressSystemPrompt},
		{Role: "user", Content: "以下是需要压缩的完整对话历史：\n\n" + buildHistoryText(turns)},
	}

	chat, err := RequestJSONChat(ctx, client, target, messages)
	if err != nil {
		return nil, nil, err
	}

	obj, err := ExtractJSONObject(chat.Content)
	if err != nil {
		return nil, chat, &Error{Code: "INVALID_JSON", Message: "上游模型返回的 JSON 无法解析", Err: err}
	}

	result, err := ParseCompressResult(obj)
	if err != nil {
		return nil, chat, &Error{Code: "INVALID_SCHEMA", Message: "上游模型返回的数据不符合压缩契约", Err: err}
	}
	return result, chat, nil
}

// ParseCompressResult validates and normalizes a raw upstream JSON object.
func ParseCompressResult(obj []byte) (*CompressResult, error) {
	var raw rawCompressResult
	if err := json.Unmarshal(obj, &raw); err != nil {
		return nil, err
	}

	systemPrompt := strings.TrimSpace(raw.OptimizedSystemPrompt)
	if systemPrompt == "" {
		return nil, errors.New("optimized_system_prompt is required")
	}
	userPrompt := strings.TrimSpace(raw.OptimizedUserPrompt)
	if userPrompt == "" {
		return nil, errors.New("optimized_user_prompt is required")
	}
	if raw.EstimatedTokenSavingPct == nil {
		return nil, errors.New("estimated_token_saving_pct is required")
	}
	noise := trimStringSlice(raw.RemovedNoiseSummary, maxRemovedNoiseItems, maxNoiseItemRunes)
	if len(noise) == 0 {
		return nil, errors.New("removed_noise_summary is required")
	}
	constraints := trimStringSlice(raw.KeyConstraintsPreserved, maxConstraintsItems, maxConstraintRunes)
	if len(constraints) == 0 {
		return nil, errors.New("key_constraints_preserved is required")
	}

	return &CompressResult{
		OptimizedSystemPrompt:   truncateRunes(systemPrompt, MaxPromptOutputRunes),
		OptimizedUserPrompt:     truncateRunes(userPrompt, MaxPromptOutputRunes),
		RemovedNoiseSummary:     noise,
		EstimatedTokenSavingPct: roundTo(clampFloat(*raw.EstimatedTokenSavingPct, 0, 100), 2),
		KeyConstraintsPreserved: constraints,
	}, nil
}

func buildHistoryText(turns []DialogueTurn) string {
	var b strings.Builder
	total := 0
	for i, turn := range turns {
		if total >= maxHistoryTotalRunes {
			b.WriteString("...(历史对话过长，其余内容已省略)\n")
			break
		}
		role := roleLabel(turn.Role)
		content := turn.Content
		if total+len([]rune(content)) > maxHistoryTotalRunes {
			content = truncateRunes(content, maxHistoryTotalRunes-total)
		}
		content = truncateRunes(content, maxHistoryTurnRunes)
		total += len([]rune(content))
		fmt.Fprintf(&b, "=== 第 %d 轮 [%s] ===\n%s\n\n", i+1, role, content)
	}
	return b.String()
}

func roleLabel(role string) string {
	switch strings.ToLower(strings.TrimSpace(role)) {
	case "system":
		return "System"
	case "assistant":
		return "Assistant"
	default:
		return "User"
	}
}
