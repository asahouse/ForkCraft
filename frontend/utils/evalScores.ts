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

export const EVAL_DIMENSIONS: { key: string; label: string }[] = [
  { key: 'instruction_following', label: '指令遵循' },
  { key: 'visual_or_structure_quality', label: '视觉/结构' },
  { key: 'completeness_and_edge_cases', label: '完成度/边界' },
  { key: 'conciseness', label: '简洁度' },
  { key: 'cost_efficiency', label: '成本效率' }
]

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

  const nested = isRecord(raw.dimensions) ? raw.dimensions : null
  const dimensions: EvalDimensionScore[] = []
  for (const dim of EVAL_DIMENSIONS) {
    const source = nested && dim.key in nested ? nested : raw
    const score = clampEvalScore(source[dim.key])
    if (score !== null) {
      dimensions.push({ key: dim.key, label: dim.label, score })
    }
  }
  if (!dimensions.length) return null

  const overallRaw = clampEvalScore(raw.overall_score)
  const overallScore =
    overallRaw !== null
      ? overallRaw
      : dimensions.reduce((sum, dim) => sum + dim.score, 0) / dimensions.length

  const verdict = typeof raw.verdict === 'string' ? raw.verdict.trim() : ''

  return { overallScore, dimensions, verdict }
}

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