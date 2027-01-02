// 对比实验室共享类型与纯函数工具（Token 估算、裁剪统计、纯文本行级 Diff、文本分段）。
// 渲染模式：SSR / SPA 通用（纯函数，不依赖浏览器 / Node 专属 API）。
// 关键数据流：对比槽位 SSE 流式文本 → Token 估算 / 裁剪统计 → 行级 Diff 与「评述 / 代码」分段视图。
// 安全边界：所有函数只输出纯文本数据结构，模板必须用 {{ }} 插值渲染，绝不拼接 HTML。

export type SlotStatus = 'idle' | 'queued' | 'streaming' | 'done' | 'error' | 'stopped'

export interface StudioTreeNode {
  id: string
  role: string
  branch_label: string
  label: string
  preview: string
  tokens: number
}

export interface CompareSlotArtifact {
  artifact_id: string
  artifact_type: string
  sandbox_url: string
  demo_srcdoc?: string
}

export interface CompareSlotMetrics {
  assistant_node_id: string
  token_in: number
  token_out: number
  ttft_ms: number
  latency_ms: number
  cost_credits: number
  est_cost_cny: number
  model_filing_no: string
}

export interface CompareSlotError {
  code: string
  message: string
}

export interface CompareSlot {
  slot_id: string
  provider: string
  provider_label: string
  model_name: string
  status: SlotStatus
  reasoning: string
  content: string
  artifact: CompareSlotArtifact | null
  metrics: CompareSlotMetrics | null
  error: CompareSlotError | null
}

export interface PruneNodeLike {
  id: string
  tokens: number
}

export interface PruneStats {
  totalCount: number
  totalTokens: number
  prunedCount: number
  prunedTokens: number
  keptTokens: number
  savedPercent: number
}

// CJK 区间覆盖扩展 A / 基本汉字、日文假名、韩文音节——这些字符在主流分词器中约 1 字符 ≈ 1 Token。
const CJK_PATTERN = /[\u3400-\u4DBF\u4E00-\u9FFF\u3040-\u30FF\uAC00-\uD7AF]/g

/**
 * 保守估算文本 Token 数：中日韩字符按 1 字符 ≈ 1 Token，其余按 4 字符 ≈ 1 Token。
 * 用于裁剪器「以当前上游全部轮次总 Token 为基准」的透明估算。
 */
export function estimateTokens(text: string): number {
  if (typeof text !== 'string' || text.length === 0) return 0
  const cjkMatches = text.match(CJK_PATTERN)
  const cjkCount = cjkMatches ? cjkMatches.length : 0
  const rest = text.replace(CJK_PATTERN, '')
  const restTokens = Math.ceil(rest.length / 4)
  return cjkCount + restTokens
}

// 裁剪统计：脏 tokens（非有限值 / 负数）按 0 处理，保证「节省百分比」分母可信；prunedIds 用 Set 去重。
export function computePruneStats(nodes: PruneNodeLike[], prunedIds: string[]): PruneStats {
  const prunedSet = new Set(Array.isArray(prunedIds) ? prunedIds : [])
  let totalTokens = 0
  let prunedTokens = 0
  let prunedCount = 0
  for (const node of nodes) {
    const tokens = Number.isFinite(node.tokens) && node.tokens > 0 ? Math.floor(node.tokens) : 0
    totalTokens += tokens
    if (prunedSet.has(node.id)) {
      prunedTokens += tokens
      prunedCount += 1
    }
  }
  const keptTokens = Math.max(0, totalTokens - prunedTokens)
  const savedPercent = totalTokens > 0 ? Math.round((prunedTokens / totalTokens) * 100) : 0
  return {
    totalCount: nodes.length,
    totalTokens,
    prunedCount,
    prunedTokens,
    keptTokens,
    savedPercent
  }
}

// Array.from 按 Unicode 码点切分，避免 slice 截断代理对（emoji 等）产生乱码。
export function truncateText(text: string, max: number): string {
  if (typeof text !== 'string') return ''
  const runes = Array.from(text)
  if (runes.length <= max) return text
  return `${runes.slice(0, Math.max(0, max - 1)).join('')}…`
}

// 树节点预览：去掉代码围栏标记并折叠连续空白，只保留可读摘要。
export function summarizeNodeContent(content: string, max = 90): string {
  if (typeof content !== 'string') return ''
  const collapsed = content
    .replace(/```[a-zA-Z0-9_-]*\n?/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
  return truncateText(collapsed, max)
}

export type DiffRowType = 'same' | 'add' | 'del'

export interface DiffRow {
  type: DiffRowType
  text: string
  oldNo: number | null
  newNo: number | null
}

function splitLines(text: string): string[] {
  if (typeof text !== 'string' || text.length === 0) return []
  const normalized = text.replace(/\r\n?/g, '\n')
  const lines = normalized.split('\n')
  if (lines.length > 1 && lines[lines.length - 1] === '') lines.pop()
  return lines
}

/**
 * 纯文本行级 Diff（基于 LCS，先剥离公共前后缀）。仅输出数据，模板必须用 {{ }} 渲染。
 */
export function buildLineDiff(oldText: string, newText: string, maxRows = 2000): DiffRow[] {
  const oldLines = splitLines(oldText)
  const newLines = splitLines(newText)

  // 先剥离公共前缀 / 后缀：LCS 只需处理中间差异段，大幅缩小 DP 矩阵规模
  let prefix = 0
  while (
    prefix < oldLines.length &&
    prefix < newLines.length &&
    oldLines[prefix] === newLines[prefix]
  ) {
    prefix += 1
  }

  let suffix = 0
  while (
    suffix < oldLines.length - prefix &&
    suffix < newLines.length - prefix &&
    oldLines[oldLines.length - 1 - suffix] === newLines[newLines.length - 1 - suffix]
  ) {
    suffix += 1
  }

  const oldMid = oldLines.slice(prefix, oldLines.length - suffix)
  const newMid = newLines.slice(prefix, newLines.length - suffix)
  const rows: DiffRow[] = []

  for (let i = 0; i < prefix; i += 1) {
    rows.push({ type: 'same', text: oldLines[i], oldNo: i + 1, newNo: i + 1 })
  }

  const m = oldMid.length
  const n = newMid.length
  // 差异段过大（>60 万格）时降级为「整段删 + 整段增」，避免 O(m·n) 时间 / 内存爆炸
  if (m * n > 600000) {
    for (let i = 0; i < m; i += 1) {
      rows.push({ type: 'del', text: oldMid[i], oldNo: prefix + i + 1, newNo: null })
    }
    for (let j = 0; j < n; j += 1) {
      rows.push({ type: 'add', text: newMid[j], oldNo: null, newNo: prefix + j + 1 })
    }
  } else if (m > 0 || n > 0) {
    // Uint32Array 扁平数组模拟 (m+1)×(n+1) 的 DP 表，自底向上求 LCS 长度
    const width = n + 1
    const dp = new Uint32Array((m + 1) * width)
    for (let i = m - 1; i >= 0; i -= 1) {
      for (let j = n - 1; j >= 0; j -= 1) {
        if (oldMid[i] === newMid[j]) {
          dp[i * width + j] = dp[(i + 1) * width + (j + 1)] + 1
        } else {
          const down = dp[(i + 1) * width + j]
          const right = dp[i * width + (j + 1)]
          dp[i * width + j] = down >= right ? down : right
        }
      }
    }

    // 回溯：相等行记 same；否则比较 DP 值，平局优先输出删除行（del），保证结果确定
    let i = 0
    let j = 0
    while (i < m && j < n) {
      if (oldMid[i] === newMid[j]) {
        rows.push({ type: 'same', text: oldMid[i], oldNo: prefix + i + 1, newNo: prefix + j + 1 })
        i += 1
        j += 1
      } else if (dp[(i + 1) * width + j] >= dp[i * width + (j + 1)]) {
        rows.push({ type: 'del', text: oldMid[i], oldNo: prefix + i + 1, newNo: null })
        i += 1
      } else {
        rows.push({ type: 'add', text: newMid[j], oldNo: null, newNo: prefix + j + 1 })
        j += 1
      }
    }
    while (i < m) {
      rows.push({ type: 'del', text: oldMid[i], oldNo: prefix + i + 1, newNo: null })
      i += 1
    }
    while (j < n) {
      rows.push({ type: 'add', text: newMid[j], oldNo: null, newNo: prefix + j + 1 })
      j += 1
    }
  }

  for (let k = 0; k < suffix; k += 1) {
    const oldIndex = oldLines.length - suffix + k
    const newIndex = newLines.length - suffix + k
    rows.push({
      type: 'same',
      text: oldLines[oldIndex],
      oldNo: oldIndex + 1,
      newNo: newIndex + 1
    })
  }

  return rows.length > maxRows ? rows.slice(0, maxRows) : rows
}

export interface ContentSegment {
  type: 'text' | 'code'
  text: string
}

/**
 * 把模型输出拆分为「文字说明」与「代码块」两类纯文本片段，用于文字评述视图（不解析 HTML）。
 */
export function splitNarrativeAndCode(content: string): ContentSegment[] {
  const segments: ContentSegment[] = []
  if (typeof content !== 'string' || content.length === 0) return segments

  // (?:```|$) 兼容流式输出中尚未闭合的代码围栏；零长度匹配时 break 防止 exec 死循环
  const fencePattern = /```[^\n\r]*\r?\n([\s\S]*?)(?:```|$)/g
  let lastIndex = 0
  let match: RegExpExecArray | null

  while ((match = fencePattern.exec(content)) !== null) {
    const before = content.slice(lastIndex, match.index)
    if (before.trim()) segments.push({ type: 'text', text: before.trim() })

    const code = match[1] || ''
    if (code.trim()) segments.push({ type: 'code', text: code.replace(/\s+$/, '') })

    lastIndex = match.index + match[0].length
    if (match[0].length === 0) break
  }

  const rest = content.slice(lastIndex)
  if (rest.trim()) segments.push({ type: 'text', text: rest.trim() })
  return segments
}
