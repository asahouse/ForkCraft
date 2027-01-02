import { describe, expect, it } from 'vitest'
import {
  EVAL_DIMENSIONS,
  clampEvalScore,
  extractEvalScorecards,
  parseEvalScorecard
} from '../evalScores'

const FULL_DIMENSIONS = {
  instruction_following: 9,
  visual_or_structure_quality: 8.5,
  completeness_and_edge_cases: 8,
  conciseness: 7.5,
  cost_efficiency: 9.5
}

describe('evalScores — clampEvalScore', () => {
  it('clamps into 0..10', () => {
    expect(clampEvalScore(-3)).toBe(0)
    expect(clampEvalScore(12.5)).toBe(10)
    expect(clampEvalScore(0)).toBe(0)
    expect(clampEvalScore(10)).toBe(10)
    expect(clampEvalScore(7.25)).toBe(7.25)
  })

  it('accepts numeric strings and rejects garbage', () => {
    expect(clampEvalScore('8.5')).toBe(8.5)
    expect(clampEvalScore(' 9 ')).toBe(9)
    expect(clampEvalScore('abc')).toBeNull()
    expect(clampEvalScore('')).toBeNull()
    expect(clampEvalScore(NaN)).toBeNull()
    expect(clampEvalScore(Infinity)).toBeNull()
    expect(clampEvalScore(null)).toBeNull()
    expect(clampEvalScore(undefined)).toBeNull()
    expect(clampEvalScore({})).toBeNull()
    expect(clampEvalScore(true)).toBeNull()
  })
})

describe('evalScores — parseEvalScorecard', () => {
  it('parses the nested judge payload shape', () => {
    const card = parseEvalScorecard({
      node_id: 'n1',
      model_name: 'qwen-max',
      overall_score: 8.6,
      dimensions: FULL_DIMENSIONS,
      verdict: ' 结构清晰，覆盖主要边界。 '
    })
    expect(card).not.toBeNull()
    expect(card!.overallScore).toBe(8.6)
    expect(card!.verdict).toBe('结构清晰，覆盖主要边界。')
    expect(card!.dimensions.map((d) => d.key)).toEqual(EVAL_DIMENSIONS.map((d) => d.key))
    expect(card!.dimensions.map((d) => d.label)).toEqual([
      '指令遵循',
      '视觉/结构',
      '完成度/边界',
      '简洁度',
      '成本效率'
    ])
    expect(card!.dimensions.map((d) => d.score)).toEqual([9, 8.5, 8, 7.5, 9.5])
  })

  it('parses flat numeric dimension keys', () => {
    const card = parseEvalScorecard({ overall_score: 7.2, ...FULL_DIMENSIONS })
    expect(card).not.toBeNull()
    expect(card!.overallScore).toBe(7.2)
    expect(card!.dimensions).toHaveLength(5)
    expect(card!.verdict).toBe('')
  })

  it('prefers nested dimensions over conflicting flat keys', () => {
    const card = parseEvalScorecard({
      dimensions: FULL_DIMENSIONS,
      instruction_following: 1
    })
    expect(card!.dimensions[0].score).toBe(9)
  })

  it('falls back to flat keys when nested object lacks a dimension', () => {
    const card = parseEvalScorecard({
      dimensions: { instruction_following: 9 },
      conciseness: 6
    })
    expect(card!.dimensions.map((d) => d.key)).toEqual(['instruction_following', 'conciseness'])
  })

  it('clamps out-of-range scores and derives overall from mean when missing', () => {
    const card = parseEvalScorecard({
      dimensions: { instruction_following: 15, conciseness: -2, cost_efficiency: 8 }
    })
    expect(card!.dimensions.map((d) => d.score)).toEqual([10, 0, 8])
    expect(card!.overallScore).toBe(6)
  })

  it('clamps a provided overall_score too', () => {
    const card = parseEvalScorecard({ overall_score: 99, dimensions: FULL_DIMENSIONS })
    expect(card!.overallScore).toBe(10)
  })

  it('returns null for empty, malformed or score-less payloads', () => {
    expect(parseEvalScorecard(null)).toBeNull()
    expect(parseEvalScorecard(undefined)).toBeNull()
    expect(parseEvalScorecard({})).toBeNull()
    expect(parseEvalScorecard({ verdict: '只有评语' })).toBeNull()
    expect(parseEvalScorecard({ dimensions: { instruction_following: '高' } })).toBeNull()
    expect(parseEvalScorecard({ overall_score: 9 })).toBeNull()
  })

  it('ignores non-string verdicts', () => {
    const card = parseEvalScorecard({ dimensions: FULL_DIMENSIONS, verdict: 42 })
    expect(card!.verdict).toBe('')
  })
})

describe('evalScores — extractEvalScorecards', () => {
  const nodes = [
    { id: 'user-1', eval_scores: null },
    {
      id: 'n-low',
      model_name: 'moonshot-v1-32k',
      eval_scores: { overall_score: 6.4, dimensions: FULL_DIMENSIONS, verdict: '可用但细节欠打磨。' }
    },
    {
      id: 'n-high',
      model_name: 'deepseek-ai/DeepSeek-V3',
      eval_scores: {
        model_name: 'qwen-max',
        overall_score: 8.6,
        dimensions: FULL_DIMENSIONS,
        verdict: '整体最佳。'
      }
    },
    { id: 'n-bad', model_name: 'x', eval_scores: { verdict: '无分数' } },
    { id: 'n-none', model_name: 'y' }
  ]

  it('extracts only scored nodes, sorted by overall score descending', () => {
    const cards = extractEvalScorecards(nodes)
    expect(cards.map((c) => c.nodeId)).toEqual(['n-high', 'n-low'])
    expect(cards[0].overallScore).toBe(8.6)
    expect(cards[1].overallScore).toBe(6.4)
  })

  it('prefers payload model_name, falls back to node model_name then 未知模型', () => {
    const cards = extractEvalScorecards(nodes)
    expect(cards[0].modelName).toBe('qwen-max')
    expect(cards[1].modelName).toBe('moonshot-v1-32k')
    const anonymous = extractEvalScorecards([{ id: 'a', eval_scores: { dimensions: FULL_DIMENSIONS } }])
    expect(anonymous[0].modelName).toBe('未知模型')
  })

  it('tolerates null / undefined / empty inputs', () => {
    expect(extractEvalScorecards(null)).toEqual([])
    expect(extractEvalScorecards(undefined)).toEqual([])
    expect(extractEvalScorecards([])).toEqual([])
  })

  it('keeps flat-key payloads working end to end', () => {
    const cards = extractEvalScorecards([
      { id: 'flat', model_name: 'glm-4-plus', eval_scores: { ...FULL_DIMENSIONS, verdict: 'ok' } }
    ])
    expect(cards).toHaveLength(1)
    expect(cards[0].dimensions).toHaveLength(5)
    expect(cards[0].overallScore).toBe(8.5)
  })
})