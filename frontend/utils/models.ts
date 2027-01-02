export const MODEL_ICON_KEYS = [
  'deepseek',
  'qwen',
  'doubao',
  'kimi',
  'zhipu',
  'wenxin',
  'hunyuan',
  'minimax',
  'stepfun',
  'baichuan',
  'spark',
  'openai',
  'claude',
  'qoder',
  'trae',
  'workbuddy',
  'cursor',
  'custom'
] as const

export type ModelIconKey = (typeof MODEL_ICON_KEYS)[number]

export interface ModelBrand {
  key: ModelIconKey
  label: string
  iconUrl: string
  keywords: string[]
}

function brand(key: ModelIconKey, label: string, keywords: string[]): ModelBrand {
  return {
    key,
    label,
    iconUrl: `/icons/models/${key}.svg`,
    keywords
  }
}

export const MODEL_BRANDS: ModelBrand[] = [
  brand('deepseek', 'DeepSeek', ['deepseek', 'deep-seek', '深度求索']),
  brand('qwen', '通义千问', ['qwen', 'tongyi', '通义', '千问']),
  brand('doubao', '豆包', ['doubao', '豆包', 'skylark']),
  brand('kimi', 'Kimi', ['kimi', 'moonshot', '月之暗面']),
  brand('zhipu', '智谱 GLM', ['zhipu', 'glm', '智谱', 'chatglm']),
  brand('wenxin', '文心一言', ['wenxin', 'ernie', '文心', '千帆']),
  brand('hunyuan', '腾讯混元', ['hunyuan', '混元', 'tencent']),
  brand('minimax', 'MiniMax', ['minimax', 'abab']),
  brand('stepfun', '阶跃星辰', ['stepfun', 'step-', '阶跃', '跃问']),
  brand('baichuan', '百川智能', ['baichuan', '百川']),
  brand('spark', '讯飞星火', ['spark', 'xinghuo', '星火', '讯飞']),
  brand('openai', 'OpenAI / ChatGPT', ['gpt-', 'gpt-4o', 'openai', 'chatgpt', 'o1', 'o3']),
  brand('claude', 'Claude', ['claude', 'anthropic', 'sonnet', 'opus', 'haiku']),
  brand('qoder', 'Qoder', ['qoder', 'qoderwork']),
  brand('trae', 'Trae', ['trae']),
  brand('workbuddy', 'WorkBuddy', ['workbuddy', 'codebuddy']),
  brand('cursor', 'Cursor', ['cursor']),
  brand('custom', '自备模型', ['custom', 'byok', '自备模型'])
]

const brandByKey = new Map<ModelIconKey, ModelBrand>(MODEL_BRANDS.map((item) => [item.key, item]))

export function getModelBrandByKey(key: string): ModelBrand | undefined {
  return brandByKey.get(key as ModelIconKey)
}

/**
 * Fuzzy-matches a model name (e.g. "deepseek-ai/DeepSeek-V3", "Qwen-Max")
 * to one of the official model icon brands. Returns null when unknown.
 */
export function findModelBrand(modelName?: string | null): ModelBrand | null {
  if (!modelName) return null
  const normalized = modelName.toLowerCase().replace(/\s+/g, '')
  if (!normalized) return null

  for (const item of MODEL_BRANDS) {
    for (const keyword of item.keywords) {
      if (normalized.includes(keyword)) return item
    }
  }
  return null
}

export function resolveModelBrand(modelName?: string | null): ModelBrand {
  return findModelBrand(modelName) || MODEL_BRANDS[0]
}

export function getModelIconUrl(modelName?: string | null): string {
  return resolveModelBrand(modelName).iconUrl
}

export function getModelBrandLabel(modelName?: string | null): string {
  return resolveModelBrand(modelName).label
}

export function formatCostCny(value?: number | null): string {
  if (value === null || value === undefined || Number.isNaN(Number(value))) return ''
  const amount = Number(value)
  if (!Number.isFinite(amount)) return ''
  return `¥${amount.toFixed(3)}`
}

const MODEL_DISPLAY_OVERRIDES: Record<string, string> = {
  'deepseek-ai/deepseek-v3': 'DeepSeek-V3',
  'deepseek-v3': 'DeepSeek-V3',
  'deepseek-chat': 'DeepSeek-V3',
  'deepseek-reasoner': 'DeepSeek-R1',
  'deepseek-r1': 'DeepSeek-R1',
  'deepseek-ai/deepseek-r1': 'DeepSeek-R1',
  'qwen-max': 'Qwen-Max',
  'qwen-max-latest': 'Qwen-Max',
  'qwen-plus': 'Qwen-Plus',
  'qwen-turbo': 'Qwen-Turbo',
  'doubao-1-5-pro-32k-250115': 'Doubao-1.5-Pro',
  'doubao-1.5-pro': 'Doubao-1.5-Pro',
  'doubao-pro-32k': 'Doubao-Pro',
  'claude-3-7-sonnet': 'Claude 3.7 Sonnet',
  'claude-3-7-sonnet-20250219': 'Claude 3.7 Sonnet',
  'claude-3-5-sonnet': 'Claude 3.5 Sonnet',
  'claude-3-5-sonnet-20241022': 'Claude 3.5 Sonnet',
  'gpt-4o': 'GPT-4o',
  'gpt-4o-mini': 'GPT-4o Mini',
  'kimi-k1.5': 'Kimi k1.5',
  'kimi-k2': 'Kimi k2',
  'moonshot-v1-8k': 'Moonshot v1',
  'glm-4-plus': 'GLM-4-Plus',
  'glm-4': 'GLM-4',
  'ernie-4.0-8k': '文心 4.0',
  'custom-model': '自备模型',
  'byok': '自备模型'
}

export function formatModelDisplayName(modelName?: string | null): string {
  const raw = (modelName || '').trim()
  if (!raw) return '未知模型'
  const lower = raw.toLowerCase()
  if (MODEL_DISPLAY_OVERRIDES[lower]) return MODEL_DISPLAY_OVERRIDES[lower]
  const slashIdx = raw.lastIndexOf('/')
  const stripped = slashIdx >= 0 ? raw.slice(slashIdx + 1) : raw
  if (MODEL_DISPLAY_OVERRIDES[stripped.toLowerCase()]) {
    return MODEL_DISPLAY_OVERRIDES[stripped.toLowerCase()]
  }
  return stripped.replace(/-20\d{6}$/, '').replace(/-\d{6}$/, '')
}

export function buildModelTooltip(modelName?: string | null, cost?: number | null): string {
  const name = (modelName || '').trim() || '未知模型'
  const costText = cost === null || cost === undefined ? '' : formatCostCny(cost)
  return costText ? `${name} · 单次花费 ${costText}` : name
}
