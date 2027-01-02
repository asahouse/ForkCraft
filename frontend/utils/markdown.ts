// 模块职责：安全 Markdown 子集解析器——只产出结构化 token，绝不生成 HTML 字符串。
// 渲染模式：SSR / SPA 通用（纯函数）。
// 关键数据流：模型输出 / 导入文稿 Markdown → parseMarkdownBlocks → SafeMarkdown 组件逐 token 用 {{ }} 插值渲染。
// 安全边界：原始 HTML 不被解析、按纯文本保留；所有文本经 Vue 插值自动转义；链接经 isSafeHref
//   协议白名单（http/https/mailto/站内相对路径/#锚点）过滤，拦截 javascript: 等伪协议——从源头杜绝 XSS。
// ==================== 1. Token 类型与链接白名单 ====================
export type InlineTokenType = 'text' | 'code' | 'strong' | 'em' | 'link'

export interface InlineToken {
  type: InlineTokenType
  text: string
  href?: string
}

export interface MarkdownHeading {
  type: 'heading'
  level: number
  id: string
  text: string
  tokens: InlineToken[]
}

export type MarkdownBlock =
  | MarkdownHeading
  | { type: 'paragraph'; tokens: InlineToken[] }
  | { type: 'code'; lang: string; code: string }
  | { type: 'list'; ordered: boolean; items: InlineToken[][] }
  | { type: 'quote'; lines: InlineToken[][] }
  | { type: 'table'; headers: InlineToken[][]; rows: InlineToken[][][] }
  | { type: 'hr' }

// 白名单而非黑名单：只放行已知安全协议，任何未知 scheme（javascript: / data: 等）一律拒绝。
export function isSafeHref(href: string): boolean {
  const value = href.trim()
  if (!value) return false
  if (value.startsWith('/') || value.startsWith('#')) return true
  return /^(https?:\/\/|mailto:)/i.test(value)
}

// ==================== 2. 行内解析（代码 / 粗体 / 斜体 / 链接） ====================
/**
 * Parses a small safe markdown subset into tokens. Raw HTML is intentionally
 * never interpreted; it stays plain text and templates render it via Vue
 * interpolation only.
 */
export function parseInline(input: string): InlineToken[] {
  const source = input || ''
  const tokens: InlineToken[] = []
  let buffer = ''
  let i = 0

  const flush = () => {
    if (buffer) {
      tokens.push({ type: 'text', text: buffer })
      buffer = ''
    }
  }

  while (i < source.length) {
    const char = source[i]

    if (char === '`') {
      const end = source.indexOf('`', i + 1)
      if (end > i + 1) {
        flush()
        tokens.push({ type: 'code', text: source.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }

    // 先判 ** 粗体再判单 * 斜体，防止粗体标记被斜体分支抢先消费
    if (char === '*' && source[i + 1] === '*') {
      const end = source.indexOf('**', i + 2)
      if (end > i + 2) {
        flush()
        tokens.push({ type: 'strong', text: source.slice(i + 2, end) })
        i = end + 2
        continue
      }
    }

    if (char === '*' && source[i + 1] !== '*' && source[i + 1] !== ' ') {
      const end = source.indexOf('*', i + 1)
      if (end > i + 1) {
        flush()
        tokens.push({ type: 'em', text: source.slice(i + 1, end) })
        i = end + 1
        continue
      }
    }

    if (char === '[') {
      const closeBracket = source.indexOf(']', i + 1)
      if (closeBracket > i && source[closeBracket + 1] === '(') {
        const closeParen = source.indexOf(')', closeBracket + 2)
        if (closeParen > closeBracket) {
          const label = source.slice(i + 1, closeBracket)
          const href = source.slice(closeBracket + 2, closeParen).trim()
          flush()
          if (isSafeHref(href)) {
            tokens.push({ type: 'link', text: label || href, href })
          } else {
            tokens.push({ type: 'text', text: label })
          }
          i = closeParen + 1
          continue
        }
      }
    }

    // 未闭合的标记不成 token，退回纯文本缓冲（宁可少渲染也不错渲染）
    buffer += char
    i += 1
  }

  flush()
  if (tokens.length === 0) tokens.push({ type: 'text', text: '' })
  return tokens
}

// ==================== 3. 块级解析（标题 / 代码 / 表格 / 列表 / 引用 / 段落） ====================
function isTableSeparator(line: string): boolean {
  const trimmed = line.trim()
  if (!trimmed.includes('-') || !trimmed.includes('|')) return false
  const cells = splitTableRow(trimmed)
  if (cells.length === 0) return false
  return cells.every((cell) => /^:?-{3,}:?$/.test(cell))
}

function splitTableRow(line: string): string[] {
  let trimmed = line.trim()
  if (trimmed.startsWith('|')) trimmed = trimmed.slice(1)
  if (trimmed.endsWith('|')) trimmed = trimmed.slice(0, -1)
  return trimmed.split('|').map((cell) => cell.trim())
}

// 段落合并的边界判断：遇到空行或任一新块起始即停止续行，保证后续块被正确分派。
function isBlockStart(lines: string[], index: number): boolean {
  const line = lines[index] || ''
  if (!line.trim()) return true
  if (/^```/.test(line.trim())) return true
  if (/^#{1,6}\s+/.test(line.trim())) return true
  if (/^>\s?/.test(line.trim())) return true
  if (/^([-*+]|\d+[.)])\s+/.test(line.trim())) return true
  if (/^\s*([-*_])(?:\s*\1){2,}\s*$/.test(line)) return true
  if (line.includes('|') && index + 1 < lines.length && isTableSeparator(lines[index + 1])) return true
  return false
}

export function parseMarkdownBlocks(source: string): MarkdownBlock[] {
  const lines = (source || '').replace(/\r\n?/g, '\n').split('\n')
  const blocks: MarkdownBlock[] = []
  let headingCounter = 0
  let i = 0

  while (i < lines.length) {
    const rawLine = lines[i]
    const line = rawLine.trim()

    if (!line) {
      i += 1
      continue
    }

    const fenceMatch = line.match(/^```(.*)$/)
    if (fenceMatch) {
      const lang = fenceMatch[1].trim()
      const codeLines: string[] = []
      i += 1
      while (i < lines.length && !/^```/.test(lines[i].trim())) {
        codeLines.push(lines[i])
        i += 1
      }
      if (i < lines.length) i += 1
      blocks.push({ type: 'code', lang, code: codeLines.join('\n') })
      continue
    }

    // 标题锚点 id 用递增计数器（sec-0、sec-1…）而非文本 slug：
    // 中文 / 同名 / 特殊字符标题不会产生重复或非法 id，目录跳转与正文渲染共用同一计数器保持对齐。
    const headingMatch = line.match(/^(#{1,6})\s+(.*)$/)
    if (headingMatch) {
      const level = headingMatch[1].length
      const text = headingMatch[2].trim()
      blocks.push({
        type: 'heading',
        level,
        id: `sec-${headingCounter}`,
        text,
        tokens: parseInline(text)
      })
      headingCounter += 1
      i += 1
      continue
    }

    if (/^([-*_])(?:\s*\1){2,}$/.test(line)) {
      blocks.push({ type: 'hr' })
      i += 1
      continue
    }

    if (line.includes('|') && i + 1 < lines.length && isTableSeparator(lines[i + 1])) {
      const headers = splitTableRow(line).map((cell) => parseInline(cell))
      i += 2
      const rows: InlineToken[][][] = []
      while (i < lines.length && lines[i].trim() && lines[i].includes('|')) {
        rows.push(splitTableRow(lines[i]).map((cell) => parseInline(cell)))
        i += 1
      }
      blocks.push({ type: 'table', headers, rows })
      continue
    }

    if (/^>\s?/.test(line)) {
      const quoteLines: InlineToken[][] = []
      while (i < lines.length && /^>\s?/.test(lines[i].trim())) {
        quoteLines.push(parseInline(lines[i].trim().replace(/^>\s?/, '')))
        i += 1
      }
      blocks.push({ type: 'quote', lines: quoteLines })
      continue
    }

    const listMatch = line.match(/^([-*+]|\d+[.)])\s+(.*)$/)
    if (listMatch) {
      const ordered = /^\d/.test(listMatch[1])
      const items: InlineToken[][] = []
      while (i < lines.length) {
        const current = lines[i].trim()
        const match = current.match(/^([-*+]|\d+[.)])\s+(.*)$/)
        if (!match || /^\d/.test(match[1]) !== ordered) break
        items.push(parseInline(match[2]))
        i += 1
      }
      blocks.push({ type: 'list', ordered, items })
      continue
    }

    // 兜底：连续普通文本行合并为一个段落（空格连接），与常见 Markdown 软换行语义一致
    const paragraphLines: string[] = [line]
    i += 1
    while (i < lines.length && !isBlockStart(lines, i)) {
      paragraphLines.push(lines[i].trim())
      i += 1
    }
    blocks.push({ type: 'paragraph', tokens: parseInline(paragraphLines.join(' ')) })
  }

  return blocks
}

// 目录只取一、二级标题：更深层级过噪；id 与 parseMarkdownBlocks 同源，可直接锚点定位。
export function extractMarkdownHeadings(source: string): MarkdownHeading[] {
  return parseMarkdownBlocks(source).filter(
    (block): block is MarkdownHeading => block.type === 'heading' && block.level <= 2
  )
}
