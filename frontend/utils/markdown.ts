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

export function isSafeHref(href: string): boolean {
  const value = href.trim()
  if (!value) return false
  if (value.startsWith('/') || value.startsWith('#')) return true
  return /^(https?:\/\/|mailto:)/i.test(value)
}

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

    buffer += char
    i += 1
  }

  flush()
  if (tokens.length === 0) tokens.push({ type: 'text', text: '' })
  return tokens
}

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

export function extractMarkdownHeadings(source: string): MarkdownHeading[] {
  return parseMarkdownBlocks(source).filter(
    (block): block is MarkdownHeading => block.type === 'heading' && block.level <= 2
  )
}
