import { describe, expect, it } from 'vitest'
import {
  MODEL_BRANDS,
  MODEL_ICON_KEYS,
  buildModelTooltip,
  findModelBrand,
  formatCostCny,
  formatModelDisplayName,
  getModelIconUrl,
  resolveModelBrand
} from '../models'

describe('models — official icon mapping', () => {
  it('exposes all 18 official SVG icons', () => {
    expect(MODEL_ICON_KEYS).toHaveLength(18)
    expect(MODEL_BRANDS).toHaveLength(18)
    for (const brand of MODEL_BRANDS) {
      expect(brand.iconUrl).toBe(`/icons/models/${brand.key}.svg`)
    }
    expect(MODEL_BRANDS.map((item) => item.key)).toEqual([...MODEL_ICON_KEYS])
  })

  it('fuzzy matches provider prefixes, hyphenated names and Chinese aliases', () => {
    expect(findModelBrand('deepseek-ai/DeepSeek-V3')?.key).toBe('deepseek')
    expect(findModelBrand('Qwen-Max')?.key).toBe('qwen')
    expect(findModelBrand('doubao-1.5-pro')?.key).toBe('doubao')
    expect(findModelBrand('moonshot-v1-32k')?.key).toBe('kimi')
    expect(findModelBrand('chatglm-4-plus')?.key).toBe('zhipu')
    expect(findModelBrand('ernie-4.5-turbo')?.key).toBe('wenxin')
    expect(findModelBrand('hunyuan-turbos')?.key).toBe('hunyuan')
    expect(findModelBrand('MiniMax-Text-01')?.key).toBe('minimax')
    expect(findModelBrand('Step-2')?.key).toBe('stepfun')
    expect(findModelBrand('Baichuan4')?.key).toBe('baichuan')
    expect(findModelBrand('Spark Max')?.key).toBe('spark')
    expect(findModelBrand('通义千问')?.key).toBe('qwen')
    expect(findModelBrand('星火大模型')?.key).toBe('spark')
    expect(findModelBrand('Qoder-CN')?.key).toBe('qoder')
    expect(findModelBrand('Trae-CN')?.key).toBe('trae')
    expect(findModelBrand('WorkBuddy')?.key).toBe('workbuddy')
    expect(findModelBrand('codebuddy-v2')?.key).toBe('workbuddy')
    expect(findModelBrand('cursor-small')?.key).toBe('cursor')
  })

  it('resolves OpenAI, Claude and custom/BYOK models to their own distinct icons', () => {
    expect(resolveModelBrand('gpt-4o').iconUrl).toBe('/icons/models/openai.svg')
    expect(resolveModelBrand('gpt-4o-mini').iconUrl).toBe('/icons/models/openai.svg')
    expect(resolveModelBrand('o3-mini').iconUrl).toBe('/icons/models/openai.svg')
    expect(resolveModelBrand('ChatGPT').iconUrl).toBe('/icons/models/openai.svg')
    expect(resolveModelBrand('claude-3-7-sonnet').iconUrl).toBe('/icons/models/claude.svg')
    expect(resolveModelBrand('claude-opus-4').iconUrl).toBe('/icons/models/claude.svg')
    expect(resolveModelBrand('custom-model').iconUrl).toBe('/icons/models/custom.svg')
    expect(resolveModelBrand('byok').iconUrl).toBe('/icons/models/custom.svg')
    expect(resolveModelBrand('自备模型').iconUrl).toBe('/icons/models/custom.svg')
    const urls = ['gpt-4o', 'claude-3-7-sonnet', 'custom-model'].map((name) => getModelIconUrl(name))
    expect(urls.every((url) => url !== '/icons/models/deepseek.svg')).toBe(true)
    expect(new Set(urls).size).toBe(3)
  })

  it('falls back to the first brand for unknown names', () => {
    expect(findModelBrand('unknown-model')).toBeNull()
    expect(findModelBrand('')).toBeNull()
    expect(findModelBrand(null)).toBeNull()
    expect(resolveModelBrand('unknown-model').key).toBe('deepseek')
    expect(getModelIconUrl('qwen-plus')).toBe('/icons/models/qwen.svg')
  })
})

describe('models — cost formatting and tooltip', () => {
  it('formats CNY cost to three decimals', () => {
    expect(formatCostCny(0.015)).toBe('¥0.015')
    expect(formatCostCny(0)).toBe('¥0.000')
    expect(formatCostCny(null)).toBe('')
    expect(formatCostCny(Number.NaN)).toBe('')
  })

  it('includes full model name and cost in tooltip', () => {
    expect(buildModelTooltip('DeepSeek-V3', 0.015)).toBe('DeepSeek-V3 · 单次花费 ¥0.015')
    expect(buildModelTooltip('Qwen-Max')).toBe('Qwen-Max')
    expect(buildModelTooltip('')).toBe('未知模型')
  })

  it('formats raw provider slugs into clean human-readable display names', () => {
    expect(formatModelDisplayName('deepseek-ai/DeepSeek-V3')).toBe('DeepSeek-V3')
    expect(formatModelDisplayName('deepseek-chat')).toBe('DeepSeek-V3')
    expect(formatModelDisplayName('doubao-1-5-pro-32k-250115')).toBe('Doubao-1.5-Pro')
    expect(formatModelDisplayName('claude-3-7-sonnet')).toBe('Claude 3.7 Sonnet')
    expect(formatModelDisplayName('qwen-max')).toBe('Qwen-Max')
    expect(formatModelDisplayName('custom-model')).toBe('自备模型')
    expect(formatModelDisplayName('')).toBe('未知模型')
  })
})
