// 战报长图纯绘制模块的回归测试：二维码降级链、文本截断/折行与费用格式化。
// Canvas 上下文用等宽桩（每字符 10px）替代，验证测量驱动的逻辑而不依赖真实浏览器绘制。
import { describe, expect, it } from 'vitest'
import {
  buildBattleCardQrMatrix,
  fitText,
  formatBattleCost,
  wrapText
} from '../battleCardCanvas'

const stubCtx = {
  measureText: (text: string) => ({ width: Array.from(text).length * 10 })
} as unknown as CanvasRenderingContext2D

describe('buildBattleCardQrMatrix', () => {
  it('常规分享链接用 M 级纠错编码', () => {
    const matrix = buildBattleCardQrMatrix('https://forkcraft.cn/p/solar-system-3d')
    expect(matrix.length).toBe(29) // v3 M
    expect(matrix.every((row) => row.length === matrix.length)).toBe(true)
  })

  it('超过 M 容量的长链接降级到 L 级而不是直接失败', () => {
    const longUrl = `https://forkcraft.cn/p/${'a'.repeat(160)}`
    const matrix = buildBattleCardQrMatrix(longUrl)
    // 185 字节 > M 上限 153，但 ≤ L 上限 192：应落在 v8 L（49 模块）
    expect(matrix.length).toBe(49)
  })

  it('M 与 L 都装不下时回退站点首页矩阵', () => {
    const hugeUrl = `https://forkcraft.cn/p/${'a'.repeat(400)}`
    const matrix = buildBattleCardQrMatrix(hugeUrl)
    const homepage = buildBattleCardQrMatrix('https://forkcraft.cn')
    expect(matrix).toEqual(homepage)
  })

  it('空链接直接使用站点首页', () => {
    expect(buildBattleCardQrMatrix('   ')).toEqual(buildBattleCardQrMatrix('https://forkcraft.cn'))
  })
})

describe('fitText', () => {
  it('放得下时原样返回', () => {
    expect(fitText(stubCtx, 'abc', 100)).toBe('abc')
  })

  it('超宽时逐字符回退并补省略号，且总宽不超限', () => {
    const result = fitText(stubCtx, 'abcdefghij', 50)
    expect(result.endsWith('…')).toBe(true)
    expect(result.length * 10).toBeLessThanOrEqual(50)
  })

  it('极窄宽度下返回空串而不是溢出', () => {
    expect(fitText(stubCtx, 'abc', 5)).toBe('')
  })
})

describe('wrapText', () => {
  it('中文按码点贪心折行', () => {
    expect(wrapText(stubCtx, '一二三四五六', 30, 3)).toEqual(['一二三', '四五六'])
  })

  it('超过 maxLines 时最后一行截断加省略号', () => {
    const lines = wrapText(stubCtx, '一二三四五六七八九', 30, 2)
    expect(lines).toHaveLength(2)
    expect(lines[1].endsWith('…')).toBe(true)
    expect(lines[1].length * 10).toBeLessThanOrEqual(30)
  })

  it('连续空白折叠为单个空格', () => {
    expect(wrapText(stubCtx, 'a   b', 100, 2)).toEqual(['a b'])
  })
})

describe('formatBattleCost', () => {
  it('有效费用保留三位小数', () => {
    expect(formatBattleCost(0.0152)).toBe('¥0.015')
    expect(formatBattleCost(0)).toBe('¥0.000')
  })

  it('缺失 / 非有限值统一显示占位文案', () => {
    expect(formatBattleCost(null)).toBe('暂无数据')
    expect(formatBattleCost(undefined)).toBe('暂无数据')
    expect(formatBattleCost(Number.NaN)).toBe('暂无数据')
  })
})