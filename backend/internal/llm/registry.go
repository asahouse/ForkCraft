// Package llm provides the multi-provider model registry and an
// OpenAI-compatible streaming client for ForkCraft's concurrent replay gateway.
package llm

import (
	"math"
	"os"
	"strings"
	"unicode"
)

const (
	ProviderSiliconFlow   = "siliconflow"
	ProviderAliyunBailian = "aliyun_bailian"
	ProviderVolcengine    = "volcengine"
	ProviderBYOK          = "byok"

	// DefaultFilingNo is a readable placeholder used until real official model
	// filing numbers are verified and filled into the registry.
	DefaultFilingNo = "备案号待补充"

	DefaultInputCNYPerMillion  = 2.0
	DefaultOutputCNYPerMillion = 8.0

	// CreditsPerCNY reflects 100 credits = ¥1.00.
	CreditsPerCNY = 100.0
	// CreditMarkup is the platform premium multiplier applied to raw model cost.
	CreditMarkup = 1.30
)

type modelPricing struct {
	inputCNYPerMillion  float64
	outputCNYPerMillion float64
	filingNo            string
}

type providerSpec struct {
	name           string
	defaultBaseURL string
	baseURLEnvs    []string
	apiKeyEnvs     []string
	models         map[string]modelPricing
}

var providers = map[string]providerSpec{
	ProviderSiliconFlow: {
		name:           ProviderSiliconFlow,
		defaultBaseURL: "https://api.siliconflow.cn/v1",
		baseURLEnvs:    []string{"SILICONFLOW_BASE_URL", "LLM_SILICONFLOW_BASE_URL"},
		apiKeyEnvs:     []string{"SILICONFLOW_API_KEY"},
		models: map[string]modelPricing{
			"deepseek-ai/DeepSeek-V3":         {inputCNYPerMillion: 2.0, outputCNYPerMillion: 8.0, filingNo: DefaultFilingNo},
			"deepseek-ai/DeepSeek-R1":         {inputCNYPerMillion: 4.0, outputCNYPerMillion: 16.0, filingNo: DefaultFilingNo},
			"Qwen/Qwen2.5-72B-Instruct":       {inputCNYPerMillion: 4.2, outputCNYPerMillion: 4.2, filingNo: DefaultFilingNo},
			"Qwen/Qwen2.5-Coder-32B-Instruct": {inputCNYPerMillion: 1.2, outputCNYPerMillion: 1.2, filingNo: DefaultFilingNo},
			"moonshotai/Kimi-K2-Instruct":     {inputCNYPerMillion: 4.0, outputCNYPerMillion: 16.0, filingNo: DefaultFilingNo},
		},
	},
	ProviderAliyunBailian: {
		name:           ProviderAliyunBailian,
		defaultBaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		baseURLEnvs:    []string{"DASHSCOPE_BASE_URL", "ALIYUN_BAILIAN_BASE_URL", "LLM_ALIYUN_BAILIAN_BASE_URL"},
		apiKeyEnvs:     []string{"DASHSCOPE_API_KEY", "ALIYUN_BAILIAN_API_KEY", "ALIYUN_API_KEY"},
		models: map[string]modelPricing{
			"qwen-max":        {inputCNYPerMillion: 2.4, outputCNYPerMillion: 9.6, filingNo: DefaultFilingNo},
			"qwen-plus":       {inputCNYPerMillion: 0.8, outputCNYPerMillion: 2.0, filingNo: DefaultFilingNo},
			"qwen-turbo":      {inputCNYPerMillion: 0.3, outputCNYPerMillion: 0.6, filingNo: DefaultFilingNo},
			"qwen-coder-plus": {inputCNYPerMillion: 1.0, outputCNYPerMillion: 4.0, filingNo: DefaultFilingNo},
			"deepseek-v3":     {inputCNYPerMillion: 2.0, outputCNYPerMillion: 8.0, filingNo: DefaultFilingNo},
		},
	},
	ProviderVolcengine: {
		name:           ProviderVolcengine,
		defaultBaseURL: "https://ark.cn-beijing.volces.com/api/v3",
		baseURLEnvs:    []string{"ARK_BASE_URL", "VOLCENGINE_BASE_URL", "LLM_VOLCENGINE_BASE_URL"},
		apiKeyEnvs:     []string{"ARK_API_KEY", "VOLCENGINE_API_KEY"},
		models: map[string]modelPricing{
			"doubao-1-5-pro-32k-250115":  {inputCNYPerMillion: 0.8, outputCNYPerMillion: 2.0, filingNo: DefaultFilingNo},
			"doubao-1-5-lite-32k-250115": {inputCNYPerMillion: 0.3, outputCNYPerMillion: 0.6, filingNo: DefaultFilingNo},
			"deepseek-v3-250324":         {inputCNYPerMillion: 2.0, outputCNYPerMillion: 8.0, filingNo: DefaultFilingNo},
			"deepseek-r1-250120":         {inputCNYPerMillion: 4.0, outputCNYPerMillion: 16.0, filingNo: DefaultFilingNo},
		},
	},
}

// ModelInfo carries resolved pricing and filing metadata for one model.
type ModelInfo struct {
	Provider            string
	ModelName           string
	InputCNYPerMillion  float64
	OutputCNYPerMillion float64
	FilingNo            string
}

// KnownProvider reports whether provider is a supported upstream platform.
func KnownProvider(provider string) bool {
	_, ok := providers[strings.ToLower(strings.TrimSpace(provider))]
	return ok
}

// IsReplayProvider reports whether provider is allowed in replay targets
// (the three platform aggregators plus user BYOK).
func IsReplayProvider(provider string) bool {
	p := strings.ToLower(strings.TrimSpace(provider))
	return p == ProviderBYOK || KnownProvider(p)
}

// ResolveBaseURL returns the provider default Base URL overridden by the first
// non-empty environment variable in the provider's override list.
func ResolveBaseURL(provider string) string {
	spec, ok := providers[strings.ToLower(strings.TrimSpace(provider))]
	if !ok {
		return ""
	}
	for _, env := range spec.baseURLEnvs {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			return v
		}
	}
	return spec.defaultBaseURL
}

// EnvAPIKey returns the platform API key configured via environment variables.
func EnvAPIKey(provider string) string {
	spec, ok := providers[strings.ToLower(strings.TrimSpace(provider))]
	if !ok {
		return ""
	}
	for _, env := range spec.apiKeyEnvs {
		if v := strings.TrimSpace(os.Getenv(env)); v != "" {
			return v
		}
	}
	return ""
}

// Lookup returns pricing and filing metadata for a model, falling back to
// default pricing and a readable filing placeholder for unknown models.
func Lookup(provider, modelName string) ModelInfo {
	p := strings.ToLower(strings.TrimSpace(provider))
	m := strings.TrimSpace(modelName)

	info := ModelInfo{
		Provider:            p,
		ModelName:           m,
		InputCNYPerMillion:  DefaultInputCNYPerMillion,
		OutputCNYPerMillion: DefaultOutputCNYPerMillion,
		FilingNo:            DefaultFilingNo,
	}
	if p == ProviderBYOK {
		info.FilingNo = "BYOK-用户自备模型(无平台备案号)"
		return info
	}
	spec, ok := providers[p]
	if !ok {
		return info
	}
	if pricing, ok := spec.models[m]; ok {
		info.InputCNYPerMillion = pricing.inputCNYPerMillion
		info.OutputCNYPerMillion = pricing.outputCNYPerMillion
		info.FilingNo = pricing.filingNo
		return info
	}
	lower := strings.ToLower(m)
	for name, pricing := range spec.models {
		if strings.ToLower(name) == lower {
			info.ModelName = name
			info.InputCNYPerMillion = pricing.inputCNYPerMillion
			info.OutputCNYPerMillion = pricing.outputCNYPerMillion
			info.FilingNo = pricing.filingNo
			return info
		}
	}
	return info
}

// EstimateTokens provides a dependency-free token estimate used when upstream
// providers omit usage in streamed responses. CJK runes count ~0.6 tokens and
// other runes ~0.25 tokens (4 chars/token for Latin text).
func EstimateTokens(text string) int {
	if strings.TrimSpace(text) == "" {
		return 0
	}
	var cjk, other int
	for _, r := range text {
		if isCJK(r) {
			cjk++
		} else if !unicode.IsSpace(r) {
			other++
		}
	}
	est := int(math.Ceil(float64(cjk)*0.6 + float64(other)*0.25))
	if est < 1 {
		est = 1
	}
	return est
}

func isCJK(r rune) bool {
	return (r >= 0x4E00 && r <= 0x9FFF) ||
		(r >= 0x3400 && r <= 0x4DBF) ||
		(r >= 0x3000 && r <= 0x303F) ||
		(r >= 0xFF00 && r <= 0xFFEF) ||
		(r >= 0x20000 && r <= 0x2A6DF)
}

// CalcCostCNY computes the raw upstream cost in CNY from token usage.
func CalcCostCNY(info ModelInfo, tokenIn, tokenOut int) float64 {
	if tokenIn < 0 {
		tokenIn = 0
	}
	if tokenOut < 0 {
		tokenOut = 0
	}
	cost := (float64(tokenIn)*info.InputCNYPerMillion + float64(tokenOut)*info.OutputCNYPerMillion) / 1_000_000.0
	return math.Round(cost*1_000_000) / 1_000_000
}

// CalcCostCredits converts estimated CNY cost to integer credits
// (100 credits = ¥1.00) with the 1.30x premium applied and ceil rounding.
// Zero output cost yields zero credits; any positive cost yields at least 1.
func CalcCostCredits(estCostCNY float64) int {
	if estCostCNY <= 0 || math.IsNaN(estCostCNY) || math.IsInf(estCostCNY, 0) {
		return 0
	}
	credits := int(math.Ceil(estCostCNY * CreditsPerCNY * CreditMarkup))
	if credits < 1 {
		credits = 1
	}
	return credits
}
