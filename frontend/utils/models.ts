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

export function buildModelTooltip(modelName?: string | null, cost?: number | null): string {
  const name = (modelName || '').trim() || '未知模型'
  const costText = cost === null || cost === undefined ? '' : formatCostCny(cost)
  return costText ? `${name} · 单次花费 ${costText}` : name
}
