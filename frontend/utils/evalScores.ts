// 模块职责：裁判模型评分（eval_scores）的宽容解析、0–10 归一化与榜单排序。
// 渲染模式：SSR / SPA 通用（纯函数）。
// 关键数据流：Go 后端裁判写入 node.eval_scores JSON → parseEvalScorecard → extractEvalScorecards 按总分降序 → 对比榜单。
export interface EvalScoreNode {
  id: string
  model_name?: string
  eval_scores?: Record<string, unknown> | null
}

export interface EvalDimensionScore {
  key: string
  label: string
  score: number
}

export interface EvalScorecard {
  nodeId: string
  modelName: string
  overallScore: number
  dimensions: EvalDimensionScore[]
  verdict: string
}

// 固定的五个评分维度，key 与后端裁判提示词约定一致；未约定的 key 会被忽略。
export const EVAL_DIMENSIONS: { key: string; label: string }[] = [
  { key: 'instruction_following', label: '指令遵循' },
  { key: 'visual_or_structure_quality', label: '视觉/结构' },
  { key: 'completeness_and_edge_cases', label: '完成度/边界' },
  { key: 'conciseness', label: '简洁度' },
  { key: 'cost_efficiency', label: '成本效率' }
]

// 裁判 LLM 可能把分数输出成字符串（如 "8.5"），此处宽容转换；NaN / Infinity / 空串一律拒绝。
function toFiniteNumber(value: unknown): number | null {
  if (typeof value === 'number') {
    return Number.isFinite(value) ? value : null
  }
  if (typeof value === 'string' && value.trim() !== '') {
    const parsed = Number(value)
    return Number.isFinite(parsed) ? parsed : null
  }
  return null
}

// 把任意分数夹到 [0, 10]，防御裁判越界或异常输出污染图表与排序。
export function clampEvalScore(value: unknown): number | null {
  const num = toFiniteNumber(value)
  if (num === null) return null
  return Math.min(10, Math.max(0, num))
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

export function parseEvalScorecard(raw: Record<string, unknown> | null | undefined): Omit<EvalScorecard, 'nodeId' | 'modelName'> | null {
  if (!isRecord(raw)) return null

  // 兼容两种结构：分数嵌套在 dimensions 子对象里，或直接平铺在顶层（不同裁判输出习惯）
  const nested = isRecord(raw.dimensions) ? raw.dimensions : null
  const dimensions: EvalDimensionScore[] = []
  for (const dim of EVAL_DIMENSIONS) {
    const source = nested && dim.key in nested ? nested : raw
    const score = clampEvalScore(source[dim.key])
    if (score !== null) {
      dimensions.push({ key: dim.key, label: dim.label, score })
    }
  }
  // 一个有效维度都没有时视为「无评分卡」，UI 显示未评分状态而非 0 分
  if (!dimensions.length) return null

  // overall_score 缺失 / 非法时回退为有效维度的算术平均，保证榜单始终可排序
  const overallRaw = clampEvalScore(raw.overall_score)
  const overallScore =
    overallRaw !== null
      ? overallRaw
      : dimensions.reduce((sum, dim) => sum + dim.score, 0) / dimensions.length

  const verdict = typeof raw.verdict === 'string' ? raw.verdict.trim() : ''

  return { overallScore, dimensions, verdict }
}

// 模型名优先取评分结果内自报的 model_name（裁判视角），其次取节点自身的 model_name；
// 无评分的节点直接跳过，最终按总分降序供榜单渲染。
export function extractEvalScorecards(nodes: EvalScoreNode[] | null | undefined): EvalScorecard[] {
  if (!Array.isArray(nodes)) return []
  const cards: EvalScorecard[] = []
  for (const node of nodes) {
    if (!node || !isRecord(node.eval_scores)) continue
    const parsed = parseEvalScorecard(node.eval_scores)
    if (!parsed) continue
    const modelName =
      (typeof node.eval_scores.model_name === 'string' && node.eval_scores.model_name.trim()) ||
      (node.model_name || '').trim() ||
      '未知模型'
    cards.push({ nodeId: node.id, modelName, ...parsed })
  }
  return cards.sort((a, b) => b.overallScore - a.overallScore)
}