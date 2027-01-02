// 模块职责：模型品牌注册表（图标 key / 展示名 / 关键词）与模型名模糊匹配、花费格式化。
// 渲染模式：SSR / SPA 通用（纯函数，无运行时环境依赖）。
// 关键数据流：后端 / UCAS 的原始 model_name → findModelBrand 关键词匹配 → 图标与展示名 → 卡片 / 榜单 UI。
// ==================== 1. 品牌注册表（图标 key 与关键词） ====================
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

// 注意：数组顺序即模糊匹配优先级——findModelBrand 命中第一个关键词即返回，
// 因此关键词更具体的品牌应排在含宽泛关键词的条目之前，避免被抢先匹配。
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

// ==================== 2. 品牌查找与模糊匹配 ====================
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
  // 归一化：转小写并去掉全部空白，提高大小写 / 空格变体的命中率
  const normalized = modelName.toLowerCase().replace(/\s+/g, '')
  if (!normalized) return null

  // 子串包含匹配（而非全等），兼容「厂商前缀/模型名」形式的全名
  for (const item of MODEL_BRANDS) {
    for (const keyword of item.keywords) {
      if (normalized.includes(keyword)) return item
    }
  }
  return null
}

// 未知模型回退到注册表首个品牌，保证 UI 始终有可用图标（不返回 null）。
export function resolveModelBrand(modelName?: string | null): ModelBrand {
  return findModelBrand(modelName) || MODEL_BRANDS[0]
}

export function getModelIconUrl(modelName?: string | null): string {
  return resolveModelBrand(modelName).iconUrl
}

export function getModelBrandLabel(modelName?: string | null): string {
  return resolveModelBrand(modelName).label
}

// ==================== 3. 展示名与花费格式化 ====================
// 单次调用花费常低于 1 分钱，保留 3 位小数避免显示成 ¥0.00；非法值返回空串由调用方隐藏。
export function formatCostCny(value?: number | null): string {
  if (value === null || value === undefined || Number.isNaN(Number(value))) return ''
  const amount = Number(value)
  if (!Number.isFinite(amount)) return ''
  return `¥${amount.toFixed(3)}`
}

// 把 API 模型 ID（含日期快照别名）映射为统一的产品展示名，保证同一模型的不同快照展示一致。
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
  // 先按全名查覆盖表，再剥掉「厂商/」前缀后重查一次
  const slashIdx = raw.lastIndexOf('/')
  const stripped = slashIdx >= 0 ? raw.slice(slashIdx + 1) : raw
  if (MODEL_DISPLAY_OVERRIDES[stripped.toLowerCase()]) {
    return MODEL_DISPLAY_OVERRIDES[stripped.toLowerCase()]
  }
  // 兜底：去掉结尾的日期快照后缀（-20YYMMDD / -YYMMDD），只保留模型系列名
  return stripped.replace(/-20\d{6}$/, '').replace(/-\d{6}$/, '')
}

export function buildModelTooltip(modelName?: string | null, cost?: number | null): string {
  const name = (modelName || '').trim() || '未知模型'
  const costText = cost === null || cost === undefined ? '' : formatCostCny(cost)
  return costText ? `${name} · 单次花费 ${costText}` : name
}
