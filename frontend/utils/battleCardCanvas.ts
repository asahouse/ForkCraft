// 模块职责：对比战报长图的纯 Canvas 2D 绘制管线——数据契约类型、色板/字体常量、
//   文本测量工具（截断/折行）、品牌头/二维码/模型卡分层绘制，以及 3:4 与 16:9 两种整版布局。
// 渲染模式：纯函数模块（SSR / SPA / vitest 通用）——只接收调用方传入的 CanvasRenderingContext2D
//   与数据快照，不访问 window/document/Vue 响应式状态，可在 Node 测试中以桩 ctx 验证。
// 关键数据流：BattleCardExporter.vue 把 props 派生成 BattleCardRenderInput（标题/模型/链接/日期/二维码矩阵）
//   → drawVerticalCard / drawHorizontalCard 按固定像素坐标分层绘制 → 组件负责 toBlob 导出 PNG。
// 安全边界：全程本地绘制，不加载任何外部图片/字体（系统字体栈），画布永不被跨域内容污染，
//   toBlob/toDataURL 不会被浏览器拒绝；二维码矩阵由本地 qrcode 纯函数生成，超长链接逐级降级。

import { generateQrMatrix } from './qrcode'

// ==================== 1. 数据契约与常量 ====================
// 5 维评分字段与后端 AI 裁判评分契约对齐（snake_case）；全部可空——未评分时导出图展示占位文案而非 0 分。
export interface BattleCardDimensions {
  instruction_following?: number | null
  visual_or_structure_quality?: number | null
  completeness_and_edge_cases?: number | null
  conciseness?: number | null
  cost_efficiency?: number | null
}

export interface BattleCardModel {
  model_name: string
  cost_cny?: number | null
  overall_score?: number | null
  dimensions?: BattleCardDimensions | Record<string, number> | null
}

export type BattleCardFormat = '3:4' | '16:9'

// 一次绘制所需的完整数据快照：组件把响应式 props 拍平后传入，绘制过程零副作用依赖。
export interface BattleCardRenderInput {
  title: string
  models: BattleCardModel[]
  shareUrl: string
  dateLabel: string
  qrMatrix: boolean[][]
}

export const BATTLE_CARD_DIMENSIONS: Array<{ key: keyof BattleCardDimensions; label: string }> = [
  { key: 'instruction_following', label: '指令遵循' },
  { key: 'visual_or_structure_quality', label: '视觉/结构' },
  { key: 'completeness_and_edge_cases', label: '完成度/边界' },
  { key: 'conciseness', label: '简洁度' },
  { key: 'cost_efficiency', label: '成本效率' }
]

// 导出画布专用色板：取值与站点设计令牌一致，保证战报图与站内视觉同源。
const COLORS = {
  bg: '#F7F6F3',
  surface: '#FFFFFF',
  border: '#E6E4DD',
  borderStrong: '#DCDAD4',
  ink: '#18181B',
  inkSub: '#52525B',
  inkMuted: '#8A8A93',
  brand: '#E5484D',
  track: '#F2F1ED'
}

// 字体策略：只用系统字体栈（中文回退苹方/微软雅黑），不加载任何外部字体文件——
// 既避免字体异步就绪导致 measureText 测量与最终绘制不一致，也保证画布无外部资源、永不被跨域内容污染。
const SANS_FONT =
  "-apple-system, BlinkMacSystemFont, 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Segoe UI', Roboto, sans-serif"
const MONO_FONT = "ui-monospace, SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace"

// ==================== 2. 数值格式化与二维码降级 ====================
function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function clampScore(value: number): number {
  return Math.min(10, Math.max(0, value))
}

export function formatBattleCost(value: number | null | undefined): string {
  if (!isFiniteNumber(value)) return '暂无数据'
  return `¥${value.toFixed(3)}`
}

function formatScore(value: number): string {
  return Number.isInteger(value) ? String(value) : value.toFixed(1)
}

// 二维码降级链：分享链接 M 级纠错 → 超长时降到 L 级容量 → 仍超限则回退站点首页。
// 保证任意长度链接都能产出一张真实可扫描的矩阵，而不是绘制失败。
export function buildBattleCardQrMatrix(shareUrl: string): boolean[][] {
  const url = (shareUrl || '').trim() || 'https://forkcraft.cn'
  try {
    return generateQrMatrix(url, 'M')
  } catch {
    try {
      return generateQrMatrix(url, 'L')
    } catch {
      return generateQrMatrix('https://forkcraft.cn', 'M')
    }
  }
}

// ==================== 3. Canvas 绘图工具 ====================
// 手绘圆角矩形（arcTo 四角拼接），不依赖较新的 ctx.roundRect API，兼容旧浏览器；
// 半径先钳制到宽高一半以内，防止小尺寸卡片上圆角溢出变形。
function roundRect(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  r: number
) {
  const radius = Math.max(0, Math.min(r, w / 2, h / 2))
  ctx.beginPath()
  ctx.moveTo(x + radius, y)
  ctx.arcTo(x + w, y, x + w, y + h, radius)
  ctx.arcTo(x + w, y + h, x, y + h, radius)
  ctx.arcTo(x, y + h, x, y, radius)
  ctx.arcTo(x, y, x + w, y, radius)
  ctx.closePath()
}

// 单行截断：以 measureText 实测像素宽度为准逐字符回退，超宽时补省略号（含省略号后仍须放得下）。
export function fitText(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  let value = String(text || '')
  if (ctx.measureText(value).width <= maxWidth) return value
  while (value.length > 0 && ctx.measureText(`${value}…`).width > maxWidth) {
    value = value.slice(0, -1)
  }
  return value ? `${value}…` : ''
}

// 多行折行：中文没有空格分词，只能按码点（Array.from）逐字符贪心累加、实测宽度换行；
// 超过 maxLines 时对最后一行做截断加省略号，保证标题/模型名永不溢出卡片。
export function wrapText(
  ctx: CanvasRenderingContext2D,
  text: string,
  maxWidth: number,
  maxLines: number
): string[] {
  const chars = Array.from(String(text || '').replace(/\s+/g, ' ').trim())
  const lines: string[] = []
  let current = ''
  let index = 0
  while (index < chars.length) {
    const ch = chars[index]
    if (current && ctx.measureText(current + ch).width > maxWidth) {
      lines.push(current)
      current = ''
      if (lines.length >= maxLines) {
        let last = lines[maxLines - 1]
        while (last.length > 0 && ctx.measureText(`${last}…`).width > maxWidth) {
          last = last.slice(0, -1)
        }
        lines[maxLines - 1] = `${last}…`
        return lines
      }
      continue
    }
    current += ch
    index += 1
  }
  if (current) lines.push(current)
  return lines.slice(0, maxLines)
}

// ==================== 4. 分层绘制（品牌头 / 二维码 / 模型卡） ====================
// 品牌角标：圆角方块 + 居中字母 F。save/restore 包裹，避免字体/对齐设置泄漏给后续绘制。
function drawBrandMark(ctx: CanvasRenderingContext2D, x: number, y: number, size: number) {
  ctx.save()
  ctx.fillStyle = COLORS.brand
  roundRect(ctx, x, y, size, size, size * 0.22)
  ctx.fill()
  ctx.fillStyle = '#FFFFFF'
  ctx.font = `800 ${Math.round(size * 0.58)}px ${SANS_FONT}`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText('F', x + size / 2, y + size / 2 + 1)
  ctx.restore()
}

function drawBrandHeader(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  width: number,
  tag: string
) {
  const markSize = 46
  drawBrandMark(ctx, x, y, markSize)

  ctx.save()
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.ink
  ctx.font = `800 30px ${SANS_FONT}`
  ctx.fillText('ForkCraft 复刻工坊', x + markSize + 14, y - 2)
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 17px ${SANS_FONT}`
  ctx.fillText('AI 多模型并发对比战报', x + markSize + 14, y + 30)

  ctx.font = `600 17px ${SANS_FONT}`
  const tagWidth = ctx.measureText(tag).width + 44
  const tagX = x + width - tagWidth
  ctx.fillStyle = COLORS.surface
  roundRect(ctx, tagX, y + 4, tagWidth, 36, 18)
  ctx.fill()
  ctx.strokeStyle = COLORS.border
  ctx.lineWidth = 2
  ctx.stroke()
  ctx.fillStyle = COLORS.brand
  ctx.beginPath()
  ctx.arc(tagX + 18, y + 22, 5, 0, Math.PI * 2)
  ctx.fill()
  ctx.fillStyle = COLORS.inkSub
  ctx.textBaseline = 'middle'
  ctx.fillText(tag, tagX + 30, y + 23)
  ctx.restore()
}

// 二维码绘制要点：四周留 4 模块静区 + 模块按整数倍像素缩放（Math.floor），
// 避免非整数缩放产生插值模糊，保证手机摄像头可真实识别；下方附一行说明文案。
function drawQrCode(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  size: number,
  matrix: boolean[][]
) {
  ctx.save()
  ctx.fillStyle = COLORS.surface
  roundRect(ctx, x, y, size, size, 14)
  ctx.fill()
  ctx.strokeStyle = COLORS.borderStrong
  ctx.lineWidth = 2
  ctx.stroke()

  const modules = matrix.length
  const pad = Math.max(6, Math.round(size * 0.045))
  const captionFont = Math.max(10, Math.round(size * 0.072))
  const captionH = captionFont + 8
  // 4 模块静区 + 整数倍模块缩放，保证边缘锐利、手机可真实扫描
  const cells = modules + 8
  const available = size - pad * 2 - captionH
  const scale = Math.max(1, Math.floor(available / cells))
  const totalPx = cells * scale
  const originX = x + Math.round((size - totalPx) / 2)
  const originY = y + pad + Math.max(0, Math.round((available - totalPx) / 2))

  // 静区（纯白）
  ctx.fillStyle = '#FFFFFF'
  ctx.fillRect(originX, originY, totalPx, totalPx)

  const qx = originX + scale * 4
  const qy = originY + scale * 4
  ctx.fillStyle = COLORS.ink
  for (let row = 0; row < modules; row += 1) {
    for (let col = 0; col < modules; col += 1) {
      if (matrix[row][col]) {
        ctx.fillRect(qx + col * scale, qy + row * scale, scale, scale)
      }
    }
  }

  ctx.fillStyle = COLORS.inkMuted
  ctx.font = `500 ${captionFont}px ${SANS_FONT}`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText(
    fitText(ctx, '扫码查看完整对话与作品', size - pad * 2),
    x + size / 2,
    y + size - pad - captionH / 2 + 2
  )
  ctx.restore()
}

// 单张模型卡的自适应布局：宽度 <430px 视为窄卡（横版三列场景），名称/花费改上下堆叠；
// 先算出名称、花费、分隔线、综合评分等固定块高度，再把剩余空间均分给各评分行（钳制行高上下限），
// 最后整体垂直居中——任意卡高与评分维度数量下都不会溢出或挤成一团。
function drawModelCard(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  w: number,
  h: number,
  model: BattleCardModel
) {
  ctx.save()
  ctx.fillStyle = COLORS.surface
  roundRect(ctx, x, y, w, h, 16)
  ctx.fill()
  ctx.strokeStyle = COLORS.border
  ctx.lineWidth = 2
  ctx.stroke()

  const narrow = w < 430
  const padX = narrow ? 24 : 30
  const padY = narrow ? 24 : 20
  const innerX = x + padX
  const innerW = w - padX * 2

  const nameFontSize = narrow ? 32 : 34
  const nameLineH = narrow ? 40 : 42
  const nameText = model.model_name || '未知模型'

  const costValueText = formatBattleCost(model.cost_cny)
  const costLabelFontSize = narrow ? 17 : 16
  const costValueFontSize = narrow ? 42 : 38

  ctx.font = `700 ${nameFontSize}px ${SANS_FONT}`
  const nameLines = narrow
    ? wrapText(ctx, nameText, innerW, 2)
    : wrapText(ctx, nameText, Math.max(120, innerW * 0.56), 2)

  const overall =
    isFiniteNumber(model.overall_score) ? clampScore(model.overall_score) : null
  const dims = BATTLE_CARD_DIMENSIONS.map((dim) => {
    const raw = model.dimensions ? (model.dimensions as Record<string, unknown>)[dim.key] : undefined
    return {
      key: dim.key,
      label: dim.label,
      value: isFiniteNumber(raw) ? clampScore(raw) : null
    }
  }).filter((item) => item.value !== null)
  const hasDims = dims.length > 0
  const hasScores = overall !== null || hasDims

  const topNameBlockH = nameLines.length * nameLineH
  const topCostBlockH = narrow
    ? costLabelFontSize + 4 + costValueFontSize + 6
    : costLabelFontSize + 6 + costValueFontSize + 6
  const topH = narrow
    ? topNameBlockH + 14 + topCostBlockH
    : Math.max(topNameBlockH, topCostBlockH)

  const dividerH = hasScores ? 24 : 0
  const overallH = hasScores && overall !== null ? (narrow ? 36 : 32) : 0

  const fixedH = topH + dividerH + overallH
  const availableForDims = Math.max(0, h - padY * 2 - fixedH)
  const dimRowH = hasDims
    ? Math.max(18, Math.min(narrow ? 40 : 32, Math.floor(availableForDims / dims.length)))
    : 0
  const dimsH = dims.length * dimRowH
  const placeholderH = hasScores ? 0 : 44
  const totalH = fixedH + dimsH + placeholderH
  const offsetY = y + Math.max(padY, Math.floor((h - totalH) / 2))

  let cursorY = offsetY

  // 模型名称
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.ink
  ctx.font = `700 ${nameFontSize}px ${SANS_FONT}`
  nameLines.forEach((line, idx) => {
    ctx.fillText(line, innerX, cursorY + idx * nameLineH)
  })

  // 单次花费（真实费用，无对比百分比徽章）
  ctx.textAlign = 'right'
  if (narrow) {
    const costTop = cursorY + topNameBlockH + 14
    ctx.fillStyle = COLORS.inkSub
    ctx.font = `500 ${costLabelFontSize}px ${SANS_FONT}`
    ctx.fillText('单次花费', innerX + innerW, costTop)
    ctx.fillStyle = COLORS.ink
    ctx.font = `700 ${costValueFontSize}px ${MONO_FONT}`
    ctx.fillText(costValueText, innerX + innerW, costTop + costLabelFontSize + 4)
    cursorY += topNameBlockH + 14 + topCostBlockH
  } else {
    ctx.fillStyle = COLORS.inkSub
    ctx.font = `500 ${costLabelFontSize}px ${SANS_FONT}`
    ctx.fillText('单次花费', innerX + innerW, cursorY)
    ctx.fillStyle = COLORS.ink
    ctx.font = `700 ${costValueFontSize}px ${MONO_FONT}`
    ctx.fillText(costValueText, innerX + innerW, cursorY + costLabelFontSize + 6)
    cursorY += topH
  }

  if (hasScores) {
    // 分隔线
    ctx.strokeStyle = COLORS.border
    ctx.lineWidth = 2
    ctx.beginPath()
    ctx.moveTo(innerX, cursorY + 11)
    ctx.lineTo(innerX + innerW, cursorY + 11)
    ctx.stroke()
    cursorY += dividerH

    if (overall !== null) {
      const rowH = overallH
      const centerY = cursorY + rowH / 2
      ctx.textAlign = 'left'
      ctx.textBaseline = 'middle'
      ctx.fillStyle = COLORS.inkSub
      ctx.font = `500 ${narrow ? 20 : 18}px ${SANS_FONT}`
      ctx.fillText('综合评分', innerX, centerY)
      ctx.textAlign = 'right'
      ctx.fillStyle = COLORS.brand
      ctx.font = `700 ${narrow ? 26 : 24}px ${MONO_FONT}`
      ctx.fillText(`${overall.toFixed(1)} / 10`, innerX + innerW, centerY)
      cursorY += rowH
    }

    // 5 维评分条
    const labelWidth = narrow ? 92 : 148
    const scoreWidth = narrow ? 36 : 52
    for (const dim of dims) {
      if (dim.value === null) continue
      const centerY = cursorY + dimRowH / 2
      ctx.textAlign = 'left'
      ctx.textBaseline = 'middle'
      ctx.fillStyle = COLORS.inkSub
      ctx.font = `500 17px ${SANS_FONT}`
      ctx.fillText(dim.label, innerX, centerY)

      ctx.textAlign = 'right'
      ctx.fillStyle = COLORS.ink
      ctx.font = `700 ${narrow ? 18 : 17}px ${MONO_FONT}`
      ctx.fillText(formatScore(dim.value), innerX + innerW, centerY)

      const barX = innerX + labelWidth
      const barW = Math.max(24, innerW - labelWidth - scoreWidth - 8)
      const barH = 8
      const barY = centerY - barH / 2
      ctx.fillStyle = COLORS.track
      roundRect(ctx, barX, barY, barW, barH, barH / 2)
      ctx.fill()
      const fillW = Math.max(
        dim.value > 0 ? barH : 0,
        Math.round((barW * dim.value) / 10)
      )
      if (fillW > 0) {
        ctx.fillStyle = COLORS.brand
        roundRect(ctx, barX, barY, Math.min(barW, fillW), barH, barH / 2)
        ctx.fill()
      }
      cursorY += dimRowH
    }
  } else {
    ctx.textAlign = 'left'
    ctx.textBaseline = 'top'
    ctx.fillStyle = COLORS.inkMuted
    ctx.font = `500 17px ${SANS_FONT}`
    ctx.fillText('尚未生成 5 维评分', innerX, cursorY + 16)
  }

  ctx.restore()
}

// ==================== 5. 两种画幅的整版布局 ====================
// 竖版 1080×1440：固定像素坐标排版（导出图追求确定性，不做响应式）；
// 模型卡高度按数量在 190–300px 间动态均分，页脚分隔线固定在 y=1160。
export function drawVerticalCard(ctx: CanvasRenderingContext2D, input: BattleCardRenderInput) {
  const W = 1080
  const H = 1440
  const margin = 64
  const contentW = W - margin * 2
  const models = input.models.slice(0, 3)
  const provenanceLine = `生成于 ${input.dateLabel} · ${models.length} 路模型并排对比`

  ctx.fillStyle = COLORS.bg
  ctx.fillRect(0, 0, W, H)
  ctx.fillStyle = COLORS.brand
  ctx.fillRect(0, 0, W, 12)

  drawBrandHeader(ctx, margin, 66, contentW, '3:4 竖版 · 1080×1440')

  // 标题
  ctx.save()
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.ink
  ctx.font = `800 54px ${SANS_FONT}`
  const titleLines = wrapText(ctx, input.title, contentW, 2)
  const titleTop = 146
  const titleLineH = 66
  titleLines.forEach((line, idx) => {
    ctx.fillText(line, margin, titleTop + idx * titleLineH)
  })
  const titleBottom = titleTop + Math.max(1, titleLines.length) * titleLineH

  const metaY = titleBottom + 14
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 20px ${SANS_FONT}`
  ctx.fillText(
    `${models.length} 个模型 · 单次花费（人民币）· 导出于 ${input.dateLabel}`,
    margin,
    metaY
  )
  ctx.restore()

  const modelsTop = metaY + 30 + 28
  const footerDividerY = 1160
  const modelsBottom = footerDividerY - 20
  const gap = 18

  if (models.length === 0) {
    ctx.save()
    ctx.fillStyle = COLORS.surface
    roundRect(ctx, margin, modelsTop, contentW, 240, 16)
    ctx.fill()
    ctx.strokeStyle = COLORS.border
    ctx.lineWidth = 2
    ctx.stroke()
    ctx.fillStyle = COLORS.inkSub
    ctx.font = `500 24px ${SANS_FONT}`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText('暂无对比数据，完成模型对比后再导出战报', W / 2, modelsTop + 120)
    ctx.restore()
  } else {
    const cardH = Math.min(
      300,
      Math.max(190, Math.floor((modelsBottom - modelsTop - gap * (models.length - 1)) / models.length))
    )
    models.forEach((model, idx) => {
      drawModelCard(ctx, margin, modelsTop + idx * (cardH + gap), contentW, cardH, model)
    })
  }

  // 页脚
  ctx.save()
  ctx.strokeStyle = COLORS.borderStrong
  ctx.lineWidth = 2
  ctx.beginPath()
  ctx.moveTo(margin, footerDividerY)
  ctx.lineTo(W - margin, footerDividerY)
  ctx.stroke()

  const qrSize = 156
  const qrX = W - margin - qrSize
  const qrY = 1184
  drawQrCode(ctx, qrX, qrY, qrSize, input.qrMatrix)

  ctx.textAlign = 'right'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 17px ${SANS_FONT}`
  ctx.fillText('访问链接查看完整对话与作品', W - margin, qrY + qrSize + 10)
  if (input.shareUrl) {
    const shortUrl = fitText(ctx, input.shareUrl, qrSize + 60)
    ctx.fillStyle = COLORS.inkMuted
    ctx.font = `500 14px ${SANS_FONT}`
    ctx.fillText(shortUrl, W - margin, qrY + qrSize + 34)
  }

  ctx.textAlign = 'left'
  ctx.fillStyle = COLORS.ink
  ctx.font = `800 26px ${SANS_FONT}`
  ctx.fillText('ForkCraft 复刻工坊', margin, 1200)
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 18px ${SANS_FONT}`
  ctx.fillText('复制任意对话节点，跨模型并发产出同一作品', margin, 1244)
  ctx.fillText('客观记录：模型名称 · 单次花费（¥）· 可选 5 维评分', margin, 1274)
  if (input.shareUrl) {
    const leftMax = qrX - margin - 28
    ctx.fillStyle = COLORS.inkMuted
    ctx.font = `500 15px ${SANS_FONT}`
    ctx.fillText(fitText(ctx, input.shareUrl, leftMax), margin, 1318)
  }

  // 生成时间与对比路数溯源
  ctx.fillStyle = COLORS.inkMuted
  ctx.font = `500 15px ${SANS_FONT}`
  ctx.fillText(fitText(ctx, provenanceLine, contentW), margin, 1352)
  ctx.restore()
}

// 横版 1920×1080：左栏（560px）放标题/说明卡/二维码，右侧剩余宽度按模型数均分为并排窄卡。
export function drawHorizontalCard(ctx: CanvasRenderingContext2D, input: BattleCardRenderInput) {
  const W = 1920
  const H = 1080
  const margin = 72
  const leftW = 560
  const models = input.models.slice(0, 3)
  const provenanceLine = `生成于 ${input.dateLabel} · ${models.length} 路模型并排对比`

  ctx.fillStyle = COLORS.bg
  ctx.fillRect(0, 0, W, H)
  ctx.fillStyle = COLORS.brand
  ctx.fillRect(0, 0, W, 12)

  drawBrandHeader(ctx, margin, 64, leftW, '16:9 横版 · 1920×1080')

  ctx.save()
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.ink
  ctx.font = `800 58px ${SANS_FONT}`
  const titleTop = 144
  const titleLineH = 70
  const titleLines = wrapText(ctx, input.title, leftW, 3)
  titleLines.forEach((line, idx) => {
    ctx.fillText(line, margin, titleTop + idx * titleLineH)
  })
  const titleBottom = titleTop + Math.max(1, titleLines.length) * titleLineH

  const metaY = titleBottom + 14
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 20px ${SANS_FONT}`
  ctx.fillText(`${models.length} 个模型 · 单次花费（人民币）`, margin, metaY)
  ctx.fillText(`导出于 ${input.dateLabel}`, margin, metaY + 30)
  ctx.restore()

  // 左侧信息卡
  const infoTop = metaY + 78
  ctx.save()
  ctx.fillStyle = COLORS.surface
  roundRect(ctx, margin, infoTop, leftW, 166, 16)
  ctx.fill()
  ctx.strokeStyle = COLORS.border
  ctx.lineWidth = 2
  ctx.stroke()
  ctx.fillStyle = COLORS.ink
  ctx.font = `700 21px ${SANS_FONT}`
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillText('客观对比记录', margin + 26, infoTop + 22)
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 18px ${SANS_FONT}`
  const bullets = [
    '同一提示词，多模型并发产出并排对比',
    '逐模型展示真实单次花费（¥）',
    '可选展示 AI 裁判 5 维评分条'
  ]
  bullets.forEach((line, idx) => {
    ctx.fillText(`· ${line}`, margin + 26, infoTop + 62 + idx * 30)
  })
  ctx.restore()

  // 页脚二维码与链接
  const qrSize = 172
  const qrY = H - margin - qrSize - 88
  drawQrCode(ctx, margin, qrY, qrSize, input.qrMatrix)
  ctx.save()
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 18px ${SANS_FONT}`
  ctx.fillText('访问链接查看完整对话与作品', margin, qrY + qrSize + 10)
  if (input.shareUrl) {
    ctx.fillStyle = COLORS.inkMuted
    ctx.font = `500 14px ${SANS_FONT}`
    ctx.fillText(fitText(ctx, input.shareUrl, leftW), margin, qrY + qrSize + 34)
  }
  // 生成时间与对比路数溯源
  ctx.fillStyle = COLORS.inkMuted
  ctx.font = `500 14px ${SANS_FONT}`
  ctx.fillText(fitText(ctx, provenanceLine, leftW), margin, qrY + qrSize + 58)
  ctx.restore()

  // 右侧模型卡片
  const areaX = margin + leftW + 24
  const areaW = W - margin - areaX
  const areaTop = 100
  const areaBottom = H - margin
  const gap = 24

  if (models.length === 0) {
    ctx.save()
    ctx.fillStyle = COLORS.surface
    roundRect(ctx, areaX, areaTop, areaW, areaBottom - areaTop, 16)
    ctx.fill()
    ctx.strokeStyle = COLORS.border
    ctx.lineWidth = 2
    ctx.stroke()
    ctx.fillStyle = COLORS.inkSub
    ctx.font = `500 28px ${SANS_FONT}`
    ctx.textAlign = 'center'
    ctx.textBaseline = 'middle'
    ctx.fillText('暂无对比数据，完成模型对比后再导出战报', areaX + areaW / 2, (areaTop + areaBottom) / 2)
    ctx.restore()
    return
  }

  const count = Math.min(3, models.length)
  const cardW = Math.floor((areaW - gap * (count - 1)) / count)
  const cardH = areaBottom - areaTop
  models.slice(0, count).forEach((model, idx) => {
    drawModelCard(ctx, areaX + idx * (cardW + gap), areaTop, cardW, cardH, model)
  })
}