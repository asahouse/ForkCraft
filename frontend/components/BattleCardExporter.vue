<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'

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

type CardFormat = '3:4' | '16:9'

const props = withDefaults(
  defineProps<{
    open: boolean
    title?: string
    models?: BattleCardModel[]
    shareUrl?: string
  }>(),
  {
    title: '未命名对话作品',
    models: () => [],
    shareUrl: ''
  }
)

const emit = defineEmits<{
  (e: 'close'): void
}>()

const FORMATS: Array<{ key: CardFormat; label: string; size: string }> = [
  { key: '3:4', label: '3:4 竖版', size: '1080×1440' },
  { key: '16:9', label: '16:9 横版', size: '1920×1080' }
]

const DIMENSIONS: Array<{ key: keyof BattleCardDimensions; label: string }> = [
  { key: 'instruction_following', label: '指令遵循' },
  { key: 'visual_or_structure_quality', label: '视觉/结构' },
  { key: 'completeness_and_edge_cases', label: '完成度/边界' },
  { key: 'conciseness', label: '简洁度' },
  { key: 'cost_efficiency', label: '成本效率' }
]

const COLORS = {
  bg: '#F4F4F4',
  surface: '#FFFFFF',
  surfaceSub: '#F9F9F9',
  border: '#E8E8E8',
  borderStrong: '#DADADA',
  ink: '#222222',
  inkSub: '#606060',
  inkMuted: '#858585',
  brand: '#FA5C5C',
  track: '#F0F0F0'
}

const SANS_FONT =
  "-apple-system, BlinkMacSystemFont, 'PingFang SC', 'Hiragino Sans GB', 'Microsoft YaHei', 'Segoe UI', Roboto, sans-serif"
const MONO_FONT = "ui-monospace, SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace"

const dialogRef = ref<HTMLDialogElement | null>(null)
const canvasRef = ref<HTMLCanvasElement | null>(null)
const format = ref<CardFormat>('3:4')
const exportError = ref('')
let downOutside = false

const exportModels = computed(() => props.models.slice(0, 3))
const displayTitle = computed(() => (props.title || '').trim() || '未命名对话作品')
const todayLabel = computed(() => {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
})
const provenanceLine = computed(
  () => `生成于 ${todayLabel.value} · ${exportModels.value.length} 路模型并排对比`
)

function isFiniteNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value)
}

function clampScore(value: number): number {
  return Math.min(10, Math.max(0, value))
}

function formatCost(value: number | null | undefined): string {
  if (!isFiniteNumber(value)) return '暂无数据'
  return `¥${value.toFixed(3)}`
}

function formatScore(value: number): string {
  return Number.isInteger(value) ? String(value) : value.toFixed(1)
}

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

function fitText(ctx: CanvasRenderingContext2D, text: string, maxWidth: number): string {
  let value = String(text || '')
  if (ctx.measureText(value).width <= maxWidth) return value
  while (value.length > 0 && ctx.measureText(`${value}…`).width > maxWidth) {
    value = value.slice(0, -1)
  }
  return value ? `${value}…` : ''
}

function wrapText(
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

function drawQRPlaceholder(
  ctx: CanvasRenderingContext2D,
  x: number,
  y: number,
  size: number
) {
  ctx.save()
  ctx.fillStyle = COLORS.surface
  roundRect(ctx, x, y, size, size, 12)
  ctx.fill()
  ctx.strokeStyle = COLORS.borderStrong
  ctx.lineWidth = 2
  ctx.stroke()

  const pad = size * 0.12
  const inner = size - pad * 2
  const finder = inner * 0.24

  const drawFinder = (fx: number, fy: number) => {
    ctx.fillStyle = COLORS.ink
    roundRect(ctx, fx, fy, finder, finder, finder * 0.16)
    ctx.fill()
    ctx.fillStyle = COLORS.surface
    roundRect(ctx, fx + finder * 0.2, fy + finder * 0.2, finder * 0.6, finder * 0.6, 3)
    ctx.fill()
    ctx.fillStyle = COLORS.ink
    roundRect(ctx, fx + finder * 0.34, fy + finder * 0.34, finder * 0.32, finder * 0.32, 2)
    ctx.fill()
  }

  drawFinder(x + pad, y + pad)
  drawFinder(x + size - pad - finder, y + pad)
  drawFinder(x + pad, y + size - pad - finder)

  ctx.fillStyle = COLORS.surface
  const labelW = size * 0.62
  const labelH = size * 0.2
  roundRect(ctx, x + (size - labelW) / 2, y + (size - labelH) / 2, labelW, labelH, 6)
  ctx.fill()
  ctx.fillStyle = COLORS.inkMuted
  ctx.font = `600 ${Math.round(size * 0.105)}px ${SANS_FONT}`
  ctx.textAlign = 'center'
  ctx.textBaseline = 'middle'
  ctx.fillText('二维码占位', x + size / 2, y + size / 2)
  ctx.restore()
}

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

  const costValueText = formatCost(model.cost_cny)
  const costLabelFontSize = narrow ? 17 : 16
  const costValueFontSize = narrow ? 42 : 38

  ctx.font = `700 ${nameFontSize}px ${SANS_FONT}`
  const nameLines = narrow
    ? wrapText(ctx, nameText, innerW, 2)
    : wrapText(ctx, nameText, Math.max(120, innerW * 0.56), 2)

  const overall =
    isFiniteNumber(model.overall_score) ? clampScore(model.overall_score) : null
  const dims = DIMENSIONS.map((dim) => {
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
      ctx.font = `500 ${narrow ? 17 : 17}px ${SANS_FONT}`
      ctx.fillText(dim.label, innerX, centerY)

      ctx.textAlign = 'right'
      ctx.fillStyle = COLORS.ink
      ctx.font = `700 ${narrow ? 18 : 17}px ${MONO_FONT}`
      ctx.fillText(formatScore(dim.value), innerX + innerW, centerY)

      const barX = innerX + labelWidth
      const barW = Math.max(24, innerW - labelWidth - scoreWidth - 8)
      const barH = narrow ? 8 : 8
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

function drawVerticalCard(ctx: CanvasRenderingContext2D) {
  const W = 1080
  const H = 1440
  const margin = 64
  const contentW = W - margin * 2
  const models = exportModels.value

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
  const titleLines = wrapText(ctx, displayTitle.value, contentW, 2)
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
    `${models.length} 个模型 · 单次花费（人民币）· 导出于 ${todayLabel.value}`,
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
    models.slice(0, 3).forEach((model, idx) => {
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
  drawQRPlaceholder(ctx, qrX, qrY, qrSize)

  ctx.textAlign = 'right'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 17px ${SANS_FONT}`
  ctx.fillText('扫码查看完整对话与作品', W - margin, qrY + qrSize + 10)
  if (props.shareUrl) {
    const shortUrl = fitText(ctx, props.shareUrl, qrSize + 60)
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
  if (props.shareUrl) {
    const leftMax = qrX - margin - 28
    ctx.fillStyle = COLORS.inkMuted
    ctx.font = `500 15px ${SANS_FONT}`
    ctx.fillText(fitText(ctx, props.shareUrl, leftMax), margin, 1318)
  }

  // 生成时间与对比路数溯源
  ctx.fillStyle = COLORS.inkMuted
  ctx.font = `500 15px ${SANS_FONT}`
  ctx.fillText(fitText(ctx, provenanceLine.value, contentW), margin, 1352)
  ctx.restore()
}

function drawHorizontalCard(ctx: CanvasRenderingContext2D) {
  const W = 1920
  const H = 1080
  const margin = 72
  const leftW = 560
  const models = exportModels.value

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
  const titleLines = wrapText(ctx, displayTitle.value, leftW, 3)
  titleLines.forEach((line, idx) => {
    ctx.fillText(line, margin, titleTop + idx * titleLineH)
  })
  const titleBottom = titleTop + Math.max(1, titleLines.length) * titleLineH

  const metaY = titleBottom + 14
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 20px ${SANS_FONT}`
  ctx.fillText(`${models.length} 个模型 · 单次花费（人民币）`, margin, metaY)
  ctx.fillText(`导出于 ${todayLabel.value}`, margin, metaY + 30)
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
  drawQRPlaceholder(ctx, margin, qrY, qrSize)
  ctx.save()
  ctx.textAlign = 'left'
  ctx.textBaseline = 'top'
  ctx.fillStyle = COLORS.inkSub
  ctx.font = `500 18px ${SANS_FONT}`
  ctx.fillText('扫码查看完整对话与作品', margin, qrY + qrSize + 10)
  if (props.shareUrl) {
    ctx.fillStyle = COLORS.inkMuted
    ctx.font = `500 14px ${SANS_FONT}`
    ctx.fillText(fitText(ctx, props.shareUrl, leftW), margin, qrY + qrSize + 34)
  }
  // 生成时间与对比路数溯源
  ctx.fillStyle = COLORS.inkMuted
  ctx.font = `500 14px ${SANS_FONT}`
  ctx.fillText(fitText(ctx, provenanceLine.value, leftW), margin, qrY + qrSize + 58)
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

function render() {
  const canvas = canvasRef.value
  if (!canvas) return
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    exportError.value = '当前浏览器不支持 Canvas 2D 绘图。'
    return
  }
  if (format.value === '3:4') {
    canvas.width = 1080
    canvas.height = 1440
    drawVerticalCard(ctx)
  } else {
    canvas.width = 1920
    canvas.height = 1080
    drawHorizontalCard(ctx)
  }
}

function downloadPng() {
  const canvas = canvasRef.value
  if (!canvas) return
  exportError.value = ''
  const filename = `forkcraft-battle-${format.value.replace(':', 'x')}-${todayLabel.value}.png`
  const trigger = (href: string) => {
    const link = document.createElement('a')
    link.href = href
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
  }
  try {
    if (typeof canvas.toBlob === 'function') {
      canvas.toBlob((blob) => {
        if (!blob) {
          exportError.value = '图片生成失败，请重试。'
          return
        }
        const objectUrl = URL.createObjectURL(blob)
        trigger(objectUrl)
        setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
      }, 'image/png')
    } else {
      trigger(canvas.toDataURL('image/png'))
    }
  } catch {
    exportError.value = '导出失败：画布未包含跨域内容，请刷新页面后重试。'
  }
}

function isOutside(e: PointerEvent, el: HTMLDialogElement): boolean {
  const r = el.getBoundingClientRect()
  return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom
}

function handlePointerDown(e: PointerEvent) {
  const el = dialogRef.value
  if (!el || 'closedBy' in HTMLDialogElement.prototype) return
  downOutside = isOutside(e, el)
}

function handlePointerUp(e: PointerEvent) {
  const el = dialogRef.value
  if (!el || 'closedBy' in HTMLDialogElement.prototype) return
  if (downOutside && isOutside(e, el)) el.close()
  downOutside = false
}

function handleClose() {
  emit('close')
}

watch(
  () => props.open,
  async (next) => {
    const el = dialogRef.value
    if (!el) return
    if (next && !el.open) {
      el.showModal()
      await nextTick()
      render()
    } else if (!next && el.open) {
      el.close()
    }
  }
)

watch([format, exportModels, displayTitle, () => props.shareUrl], async () => {
  if (!props.open) return
  await nextTick()
  render()
})

onMounted(() => {
  const el = dialogRef.value
  if (el && props.open && !el.open) {
    el.showModal()
    render()
  }
})

onBeforeUnmount(() => {
  const el = dialogRef.value
  if (el?.open) el.close()
})
</script>

<template>
  <dialog
    ref="dialogRef"
    closedby="any"
    aria-labelledby="battle-card-title"
    class="battle-dialog w-[calc(100%-32px)] max-w-[860px] rounded-[4px] border border-[#DADADA] bg-white p-0 text-[#222222] shadow-xl"
    @pointerdown="handlePointerDown"
    @pointerup="handlePointerUp"
    @close="handleClose"
  >
    <div class="flex items-center justify-between border-b border-[#E8E8E8] px-5 py-3.5">
      <h1 id="battle-card-title" class="text-base font-extrabold text-[#222222]">
        导出对比战报长图
      </h1>
      <form method="dialog">
        <button type="submit" class="fc-btn fc-btn-sm">关闭</button>
      </form>
    </div>

    <div class="max-h-[80vh] space-y-3 overflow-auto px-5 py-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2" role="group" aria-label="选择战报比例">
          <button
            v-for="item in FORMATS"
            :key="item.key"
            type="button"
            class="fc-btn fc-btn-sm"
            :class="format === item.key ? '!border-[#FA5C5C] !bg-[#FFF0F0] !text-[#FA5C5C]' : ''"
            :aria-pressed="format === item.key"
            @click="format = item.key"
          >
            {{ item.label }}
            <span class="fc-num text-[11px] opacity-75">{{ item.size }}</span>
          </button>
        </div>
        <button type="button" class="fc-btn fc-btn-primary fc-btn-sm" @click="downloadPng">
          下载 PNG
        </button>
      </div>

      <p class="text-xs text-[#606060]">
        纯 Canvas 2D 本地绘制，不截取跨域 iframe，彻底避免画布污染；内容仅展示模型名称、单次花费（¥）与可选 5 维评分。
      </p>

      <div
        v-if="exportError"
        class="rounded-[3px] border border-[#FECACA] bg-[#FEF2F2] px-3.5 py-2.5 text-xs text-[#991B1B]"
        role="alert"
      >
        {{ exportError }}
      </div>

      <div class="flex justify-center rounded-[3px] border border-[#E8E8E8] bg-[#F4F4F4] p-3">
        <canvas
          ref="canvasRef"
          class="max-h-[56vh] max-w-full rounded-[3px] border border-[#E8E8E8] bg-white"
          width="1080"
          height="1440"
          aria-label="对比战报长图预览"
        ></canvas>
      </div>
    </div>

    <div class="flex items-center justify-end gap-2 border-t border-[#E8E8E8] px-5 py-3">
      <span class="fc-num mr-auto text-xs text-[#606060]">
        {{ format === '3:4' ? '1080×1440 PNG' : '1920×1080 PNG' }}
      </span>
      <form method="dialog">
        <button type="submit" class="fc-btn fc-btn-sm">取消</button>
      </form>
      <button type="button" class="fc-btn fc-btn-primary fc-btn-sm" @click="downloadPng">
        下载 PNG
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.battle-dialog:modal {
  overscroll-behavior: contain;
}
.battle-dialog::backdrop {
  overflow: hidden;
  overscroll-behavior: contain;
  background: rgba(0, 0, 0, 0.45);
}
</style>
