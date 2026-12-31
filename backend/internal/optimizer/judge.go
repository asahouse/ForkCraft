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
	maxRankings         = 12
	maxWeaknesses       = 20
	maxWeaknessRunes    = 500
	maxVerdictRunes     = 1000
	maxHeadlineRunes    = 300
	maxDiffRunes        = 4000
	maxCandidateContent = 32000
	maxCandidates       = 6
)

// JudgeCandidate is one candidate output to evaluate.
type JudgeCandidate struct {
	NodeID      string
	ModelName   string
	Content     string
	TokenIn     int
	TokenOut    int
	CostCredits int
	EstCostCNY  float64
}

// JudgeInput bundles the optional original prompt and candidate outputs.
type JudgeInput struct {
	Prompt     string
	Candidates []JudgeCandidate
}

// PromptDiagnosis is the prompt weakness analysis block of JudgeResult.
type PromptDiagnosis struct {
	Weaknesses          []string `json:"weaknesses"`
	SuggestedPromptDiff string   `json:"suggested_prompt_diff"`
}

// Dimensions holds the five LLM-as-a-Judge scores, each clamped to [1,10].
type Dimensions struct {
	InstructionFollowing     float64 `json:"instruction_following"`
	VisualOrStructureQuality float64 `json:"visual_or_structure_quality"`
	CompletenessAndEdgeCases float64 `json:"completeness_and_edge_cases"`
	Conciseness              float64 `json:"conciseness"`
	CostEfficiency           float64 `json:"cost_efficiency"`
}

// ModelRanking is one candidate's scorecard.
type ModelRanking struct {
	NodeID       string     `json:"node_id"`
	ModelName    string     `json:"model_name"`
	OverallScore float64    `json:"overall_score"`
	Dimensions   Dimensions `json:"dimensions"`
	Verdict      string     `json:"verdict"`
}

// JudgeResult strictly matches Spec Section 4.2-B.
type JudgeResult struct {
	PromptDiagnosis    PromptDiagnosis `json:"prompt_diagnosis"`
	ModelRankings      []ModelRanking  `json:"model_rankings"`
	WinnerNodeID       string          `json:"winner_node_id"`
	BattleCardHeadline string          `json:"battle_card_headline"`
}

type rawPromptDiagnosis struct {
	Weaknesses          []string `json:"weaknesses"`
	SuggestedPromptDiff string   `json:"suggested_prompt_diff"`
}

type rawDimensions struct {
	InstructionFollowing     *float64 `json:"instruction_following"`
	VisualOrStructureQuality *float64 `json:"visual_or_structure_quality"`
	CompletenessAndEdgeCases *float64 `json:"completeness_and_edge_cases"`
	Conciseness              *float64 `json:"conciseness"`
	CostEfficiency           *float64 `json:"cost_efficiency"`
}

type rawModelRanking struct {
	NodeID       string        `json:"node_id"`
	ModelName    string        `json:"model_name"`
	OverallScore *float64      `json:"overall_score"`
	Dimensions   rawDimensions `json:"dimensions"`
	Verdict      string        `json:"verdict"`
}

type rawJudgeResult struct {
	PromptDiagnosis    rawPromptDiagnosis `json:"prompt_diagnosis"`
	ModelRankings      []rawModelRanking  `json:"model_rankings"`
	WinnerNodeID       string             `json:"winner_node_id"`
	BattleCardHeadline string             `json:"battle_card_headline"`
}

const judgeSystemPrompt = `你是严格、客观的 LLM-as-a-Judge 裁判，负责诊断原始提示词的缺陷，并对并排对比的多个候选模型的产出进行横向优劣排序与 5 维打分。

【反分数膨胀规则（强制）】
- 5 分为及格可用，7 分为优秀，9 分以上仅授予近乎完美无瑕疵的产物。
- 禁止给所有模型都打 8–9 分；必须拉开差距，给出唯一的 winner_node_id。

5 个打分维度（每项 1–10 分）：
- instruction_following：是否严格满足原始提示词的全部要求
- visual_or_structure_quality：视觉呈现或文档结构质量
- completeness_and_edge_cases：完成度与边界容错（空数据、窄屏、错误处理等）
- conciseness：输出是否简洁无冗余废话
- cost_efficiency：结合消耗 Token/成本衡量性价比

只输出一个合法 JSON 对象（不要 Markdown 代码围栏，不要任何额外解释文字），字段严格如下：
{
  "prompt_diagnosis": {
    "weaknesses": ["原始提示词的缺陷"],
    "suggested_prompt_diff": "建议追加或修改的提示词内容"
  },
  "model_rankings": [
    {
      "node_id": "候选节点的 node_id（必须与输入一致）",
      "model_name": "模型名称",
      "overall_score": 5,
      "dimensions": {
        "instruction_following": 5,
        "visual_or_structure_quality": 5,
        "completeness_and_edge_cases": 5,
        "conciseness": 5,
        "cost_efficiency": 5
      },
      "verdict": "一句话点评"
    }
  ],
  "winner_node_id": "获胜候选节点的 node_id",
  "battle_card_headline": "一句有传播力的对比战报标题"
}
所有字段必填且非空；model_rankings 必须覆盖每个候选 node_id，winner_node_id 必须是其中之一。`

// Judge calls the upstream model to diagnose the prompt and rank candidates.
func Judge(
	ctx context.Context,
	client *http.Client,
	target Target,
	input JudgeInput,
) (*JudgeResult, *ChatResult, error) {
	if len(input.Candidates) == 0 {
		return nil, nil, errors.New("no candidates")
	}

	messages := []llm.Message{
		{Role: "system", Content: judgeSystemPrompt},
		{Role: "user", Content: buildJudgeUserPrompt(input)},
	}

	chat, err := RequestJSONChat(ctx, client, target, messages)
	if err != nil {
		return nil, nil, err
	}

	obj, err := ExtractJSONObject(chat.Content)
	if err != nil {
		return nil, chat, &Error{Code: "INVALID_JSON", Message: "上游模型返回的 JSON 无法解析", Err: err}
	}

	result, err := ParseJudgeResult(obj, input.Candidates)
	if err != nil {
		return nil, chat, &Error{Code: "INVALID_SCHEMA", Message: "上游模型返回的数据不符合裁判契约", Err: err}
	}
	return result, chat, nil
}

// ParseJudgeResult validates and normalizes a raw upstream JSON object against
// the known candidate node IDs.
func ParseJudgeResult(obj []byte, candidates []JudgeCandidate) (*JudgeResult, error) {
	var raw rawJudgeResult
	if err := json.Unmarshal(obj, &raw); err != nil {
		return nil, err
	}

	allowed := make(map[string]struct{}, len(candidates))
	for _, c := range candidates {
		if strings.TrimSpace(c.NodeID) != "" {
			allowed[c.NodeID] = struct{}{}
		}
	}

	weaknesses := trimStringSlice(raw.PromptDiagnosis.Weaknesses, maxWeaknesses, maxWeaknessRunes)
	if len(weaknesses) == 0 {
		return nil, errors.New("prompt_diagnosis.weaknesses is required")
	}
	diff := strings.TrimSpace(raw.PromptDiagnosis.SuggestedPromptDiff)
	if diff == "" {
		return nil, errors.New("prompt_diagnosis.suggested_prompt_diff is required")
	}

	if len(raw.ModelRankings) == 0 {
		return nil, errors.New("model_rankings is required")
	}
	if len(raw.ModelRankings) > maxRankings {
		return nil, errors.New("model_rankings is too long")
	}

	rankings := make([]ModelRanking, 0, len(raw.ModelRankings))
	seen := make(map[string]struct{}, len(raw.ModelRankings))
	for _, rr := range raw.ModelRankings {
		nodeID := strings.TrimSpace(rr.NodeID)
		if nodeID == "" {
			return nil, errors.New("model_rankings.node_id is required")
		}
		if _, ok := allowed[nodeID]; !ok {
			return nil, errors.New("model_rankings.node_id is not a candidate")
		}
		if _, dup := seen[nodeID]; dup {
			return nil, errors.New("duplicate model_rankings.node_id")
		}
		seen[nodeID] = struct{}{}

		modelName := strings.TrimSpace(rr.ModelName)
		if modelName == "" {
			return nil, errors.New("model_rankings.model_name is required")
		}
		if rr.OverallScore == nil {
			return nil, errors.New("model_rankings.overall_score is required")
		}
		verdict := strings.TrimSpace(rr.Verdict)
		if verdict == "" {
			return nil, errors.New("model_rankings.verdict is required")
		}
		dims, err := parseDimensions(rr.Dimensions)
		if err != nil {
			return nil, err
		}

		rankings = append(rankings, ModelRanking{
			NodeID:       nodeID,
			ModelName:    truncateRunes(modelName, 128),
			OverallScore: roundTo(clampFloat(*rr.OverallScore, 1, 10), 2),
			Dimensions:   dims,
			Verdict:      truncateRunes(verdict, maxVerdictRunes),
		})
	}

	winner := strings.TrimSpace(raw.WinnerNodeID)
	if winner == "" {
		return nil, errors.New("winner_node_id is required")
	}
	if _, ok := seen[winner]; !ok {
		return nil, errors.New("winner_node_id must be one of model_rankings")
	}
	headline := strings.TrimSpace(raw.BattleCardHeadline)
	if headline == "" {
		return nil, errors.New("battle_card_headline is required")
	}

	return &JudgeResult{
		PromptDiagnosis: PromptDiagnosis{
			Weaknesses:          weaknesses,
			SuggestedPromptDiff: truncateRunes(diff, maxDiffRunes),
		},
		ModelRankings:      rankings,
		WinnerNodeID:       winner,
		BattleCardHeadline: truncateRunes(headline, maxHeadlineRunes),
	}, nil
}

func parseDimensions(raw rawDimensions) (Dimensions, error) {
	if raw.InstructionFollowing == nil ||
		raw.VisualOrStructureQuality == nil ||
		raw.CompletenessAndEdgeCases == nil ||
		raw.Conciseness == nil ||
		raw.CostEfficiency == nil {
		return Dimensions{}, errors.New("dimensions must contain all five scores")
	}
	clampScore := func(v float64) float64 {
		return roundTo(clampFloat(v, 1, 10), 2)
	}
	return Dimensions{
		InstructionFollowing:     clampScore(*raw.InstructionFollowing),
		VisualOrStructureQuality: clampScore(*raw.VisualOrStructureQuality),
		CompletenessAndEdgeCases: clampScore(*raw.CompletenessAndEdgeCases),
		Conciseness:              clampScore(*raw.Conciseness),
		CostEfficiency:           clampScore(*raw.CostEfficiency),
	}, nil
}

func buildJudgeUserPrompt(input JudgeInput) string {
	var b strings.Builder
	if strings.TrimSpace(input.Prompt) != "" {
		b.WriteString("【原始用户提示词】\n")
		b.WriteString(truncateRunes(strings.TrimSpace(input.Prompt), 8000))
		b.WriteString("\n\n")
	}
	b.WriteString("【候选模型产出】\n\n")
	for i, c := range input.Candidates {
		if i >= maxCandidates {
			break
		}
		fmt.Fprintf(&b, "=== 候选 %d ===\n", i+1)
		fmt.Fprintf(&b, "node_id: %s\n", c.NodeID)
		fmt.Fprintf(&b, "model_name: %s\n", c.ModelName)
		fmt.Fprintf(&b, "token_in: %d, token_out: %d, cost_credits: %d, est_cost_cny: %.6f\n",
			c.TokenIn, c.TokenOut, c.CostCredits, c.EstCostCNY)
		content := c.Content
		if runes := []rune(content); len(runes) > maxCandidateContent {
			content = string(runes[:maxCandidateContent]) + "\n...(内容过长已截断)"
		}
		b.WriteString("产出内容：\n")
		b.WriteString(content)
		b.WriteString("\n\n")
	}
	return b.String()
}
