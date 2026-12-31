import { describe, expect, it } from 'vitest'
import { extractMarkdownHeadings, parseInline, parseMarkdownBlocks } from '../markdown'

describe('markdown — safe inline parser', () => {
  it('parses inline code, bold, emphasis and safe links', () => {
    const tokens = parseInline('使用 `Canvas` 制作 **3D** *演示*，详见 [文档](https://example.com/a)')
    expect(tokens.some((token) => token.type === 'code' && token.text === 'Canvas')).toBe(true)
    expect(tokens.some((token) => token.type === 'strong' && token.text === '3D')).toBe(true)
    expect(tokens.some((token) => token.type === 'em' && token.text === '演示')).toBe(true)
    expect(tokens.some((token) => token.type === 'link' && token.href === 'https://example.com/a')).toBe(true)
  })

  it('drops unsafe link hrefs but keeps label as text', () => {
    const tokens = parseInline('[点我](javascript:evil)')
    expect(tokens.some((token) => token.type === 'link')).toBe(false)
    expect(tokens.filter((token) => token.type === 'text').map((token) => token.text).join('')).toContain('点我')
  })

  it('keeps raw HTML as plain text instead of interpreting it', () => {
    const tokens = parseInline('<script>alert(1)</script>')
    expect(tokens.some((token) => token.type === 'link')).toBe(false)
    expect(tokens.every((token) => token.type === 'text')).toBe(true)
    expect(tokens.map((token) => token.text).join('')).toBe('<script>alert(1)</script>')
  })
})

describe('markdown — block parser', () => {
  it('parses headings with stable ids and extracts TOC headings', () => {
    const source = ['# 标题一', '', '正文', '', '## 小节', '', '### 细节'].join('\n')
    const blocks = parseMarkdownBlocks(source)
    const headings = blocks.filter((block) => block.type === 'heading')
    expect(headings).toHaveLength(3)
    expect(headings[0]).toMatchObject({ level: 1, id: 'sec-0', text: '标题一' })
    expect(headings[1]).toMatchObject({ level: 2, id: 'sec-1', text: '小节' })

    const toc = extractMarkdownHeadings(source)
    expect(toc.map((heading) => heading.id)).toEqual(['sec-0', 'sec-1'])
  })

  it('parses tables, lists, blockquotes and fenced code', () => {
    const source = [
      '| 市场 | 渗透率 |',
      '| --- | --- |',
      '| 泰国 | 24% |',
      '',
      '1. 第一步',
      '2. 第二步',
      '',
      '> 核心结论',
      '',
      '```js',
      'const a = 1',
      '```'
    ].join('\n')
    const blocks = parseMarkdownBlocks(source)
    const table = blocks.find((block) => block.type === 'table')
    expect(table).toBeTruthy()
    if (table?.type === 'table') {
      expect(table.headers).toHaveLength(2)
      expect(table.rows).toHaveLength(1)
    }
    const list = blocks.find((block) => block.type === 'list')
    expect(list?.type === 'list' && list.ordered && list.items.length === 2).toBe(true)
    const quote = blocks.find((block) => block.type === 'quote')
    expect(quote).toBeTruthy()
    const code = blocks.find((block) => block.type === 'code')
    expect(code?.type === 'code' && code.lang === 'js' && code.code === 'const a = 1').toBe(true)
  })

  it('does not treat angle-bracket HTML as markup blocks', () => {
    const blocks = parseMarkdownBlocks('<img src=x onerror=alert(1)>\n\n正常段落')
    expect(blocks).toHaveLength(2)
    expect(blocks[0].type).toBe('paragraph')
    expect(blocks.every((block) => block.type === 'paragraph')).toBe(true)
  })
})
