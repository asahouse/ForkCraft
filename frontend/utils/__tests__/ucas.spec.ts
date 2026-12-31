import { describe, expect, it } from 'vitest'
import { parseToUCAS } from '../ucas'
import type { UCASDocument } from '../ucas'

describe('parseToUCAS — standard UCAS v1.0 JSON', () => {
  it('passes through a valid UCAS document unchanged', () => {
    const doc: UCASDocument = {
      schema_version: '1.0',
      source_platform: 'deepseek',
      source_url: 'https://example.com/chat/1',
      title: '我的分叉作品',
      category: 'html_app',
      exported_at: '2025-01-01T00:00:00.000Z',
      redaction_confirmed: true,
      redaction_stats: { secrets_masked: 2, pii_masked: 1 },
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          branch_label: 'main',
          role: 'user',
          content: '帮我做一个页面',
          reasoning: null,
          model_name: null,
          artifacts: []
        },
        {
          client_id: 'n2',
          parent_client_id: 'n1',
          branch_label: 'main',
          role: 'assistant',
          content: '好的，以下是代码',
          reasoning: '先规划结构',
          model_name: 'deepseek-chat',
          artifacts: [
            {
              artifact_type: 'html',
              title: 'Demo',
              source_code: '<!DOCTYPE html><html><body>hi</body></html>',
              meta: { version: 1 }
            }
          ]
        }
      ]
    }

    const parsed = parseToUCAS(JSON.stringify(doc))
    expect(parsed).toEqual(doc)
  })

  it('applies opts overrides for sourcePlatform and category', () => {
    const doc = {
      schema_version: '1.0',
      source_platform: 'deepseek',
      title: '标题',
      category: 'html_app',
      nodes: [
        { client_id: 'n1', parent_client_id: null, role: 'user', content: 'hello', artifacts: [] }
      ]
    }
    const parsed = parseToUCAS(JSON.stringify(doc), {
      sourcePlatform: 'kimi',
      category: 'doc_report'
    })
    expect(parsed.source_platform).toBe('kimi')
    expect(parsed.category).toBe('doc_report')
  })

  it('rejects unsupported schema_version', () => {
    const doc = {
      schema_version: '2.0',
      nodes: [{ client_id: 'n1', role: 'user', content: 'hi', artifacts: [] }]
    }
    expect(() => parseToUCAS(JSON.stringify(doc))).toThrow(/schema_version/)
  })
})

describe('parseToUCAS — Markdown dialogue', () => {
  it('parses 3 turns with mixed colon and heading separators into a linear parent chain', () => {
    const markdown = [
      'User: 帮我做一个待办清单',
      'Assistant: 好的，这是第一版基础页面',
      '',
      '## User',
      '请增加深色模式',
      '',
      '## Assistant',
      '已完成深色模式，代码如下：',
      '```html',
      '<!DOCTYPE html>',
      '<html><body>dark</body></html>',
      '```',
      '',
      '**User**: 再优化一下移动端适配',
      '**Assistant**: 已适配 375px 窄屏。'
    ].join('\n')

    const parsed = parseToUCAS(markdown)
    expect(parsed.schema_version).toBe('1.0')
    expect(parsed.source_platform).toBe('manual')
    expect(parsed.category).toBe('html_app')
    expect(parsed.nodes).toHaveLength(6)
    expect(parsed.nodes.map((n) => n.role)).toEqual([
      'user',
      'assistant',
      'user',
      'assistant',
      'user',
      'assistant'
    ])
    expect(parsed.nodes.map((n) => n.client_id)).toEqual(['n1', 'n2', 'n3', 'n4', 'n5', 'n6'])
    expect(parsed.nodes.map((n) => n.parent_client_id)).toEqual([
      null,
      'n1',
      'n2',
      'n3',
      'n4',
      'n5'
    ])
    expect(parsed.nodes[0].content).toBe('帮我做一个待办清单')
    expect(parsed.nodes[1].content).toBe('好的，这是第一版基础页面')
    expect(parsed.nodes[2].content).toBe('请增加深色模式')
    expect(parsed.nodes[3].content).toContain('```html')
    expect(parsed.nodes[3].content).toContain('<html><body>dark</body></html>')
    expect(parsed.nodes[4].content).toBe('再优化一下移动端适配')
    expect(parsed.nodes[5].content).toBe('已适配 375px 窄屏。')
    expect(parsed.title).toBe('帮我做一个待办清单')
    expect(parsed.exported_at).toMatch(/^\d{4}-\d{2}-\d{2}T/)
  })

  it('supports Chinese role labels and opts overrides', () => {
    const markdown = ['用户：你好', '助手：你好，请问有什么可以帮你？'].join('\n')
    const parsed = parseToUCAS(markdown, { sourcePlatform: 'qwen', category: 'doc_report' })
    expect(parsed.nodes).toHaveLength(2)
    expect(parsed.nodes[0].role).toBe('user')
    expect(parsed.nodes[1].role).toBe('assistant')
    expect(parsed.source_platform).toBe('qwen')
    expect(parsed.category).toBe('doc_report')
  })
})

describe('parseToUCAS — ChatGPT conversations.json', () => {
  const conversation = {
    title: 'ChatGPT 测试对话',
    mapping: {
      root: { id: 'root', message: null, parent: null, children: ['hidden'] },
      hidden: {
        id: 'hidden',
        parent: 'root',
        children: ['u1'],
        message: {
          author: { role: 'system' },
          content: { content_type: 'text', parts: ['内部系统提示词'] },
          metadata: { is_visually_hidden_from_conversation: true }
        }
      },
      u1: {
        id: 'u1',
        parent: 'hidden',
        children: ['a1'],
        message: {
          author: { role: 'user' },
          content: { content_type: 'text', parts: ['你好'] }
        }
      },
      a1: {
        id: 'a1',
        parent: 'u1',
        children: ['tool1'],
        message: {
          author: { role: 'assistant' },
          content: { content_type: 'text', parts: ['你好，我是助手'] }
        }
      },
      tool1: {
        id: 'tool1',
        parent: 'a1',
        children: ['u2'],
        message: {
          author: { role: 'tool' },
          content: { content_type: 'text', parts: ['工具结果'] }
        }
      },
      u2: {
        id: 'u2',
        parent: 'tool1',
        children: [],
        message: {
          author: { role: 'user' },
          content: { content_type: 'text', parts: ['再见'] }
        }
      }
    }
  }

  it('converts a single conversation mapping tree into UCAS nodes', () => {
    const parsed = parseToUCAS(JSON.stringify(conversation))
    expect(parsed.source_platform).toBe('chatgpt')
    expect(parsed.title).toBe('ChatGPT 测试对话')
    expect(parsed.nodes).toHaveLength(3)
    expect(parsed.nodes.map((n) => n.role)).toEqual(['user', 'assistant', 'user'])
    expect(parsed.nodes.map((n) => n.content)).toEqual([
      '你好',
      '你好，我是助手',
      '再见'
    ])
    expect(parsed.nodes[0].parent_client_id).toBeNull()
    expect(parsed.nodes[1].parent_client_id).toBe(parsed.nodes[0].client_id)
    // tool message is skipped; its child re-attaches to the last included ancestor.
    expect(parsed.nodes[2].parent_client_id).toBe(parsed.nodes[1].client_id)
    expect(parsed.category).toBe('doc_report')
  })

  it('accepts an official conversations.json array wrapper', () => {
    const parsed = parseToUCAS(JSON.stringify([conversation]))
    expect(parsed.nodes).toHaveLength(3)
    expect(parsed.source_platform).toBe('chatgpt')
  })

  it('extracts code-type assistant content and detects html_app', () => {
    const conv = {
      title: 'HTML 生成',
      mapping: {
        u1: {
          id: 'u1',
          parent: null,
          children: ['a1'],
          message: {
            author: { role: 'user' },
            content: { content_type: 'text', parts: ['写一个网页'] }
          }
        },
        a1: {
          id: 'a1',
          parent: 'u1',
          children: [],
          message: {
            author: { role: 'assistant' },
            content: { content_type: 'code', text: '<html><body>hi</body></html>' }
          }
        }
      }
    }
    const parsed = parseToUCAS(JSON.stringify({ conversations: [conv] }))
    expect(parsed.nodes).toHaveLength(2)
    expect(parsed.nodes[1].content).toBe('<html><body>hi</body></html>')
    expect(parsed.category).toBe('html_app')
  })
})

describe('parseToUCAS — invalid input and limits', () => {
  it('rejects empty input', () => {
    expect(() => parseToUCAS('   ')).toThrow(/输入内容为空/)
  })

  it('rejects malformed JSON', () => {
    expect(() => parseToUCAS('{"schema_version": "1.0", ')).toThrow(/JSON 解析失败/)
  })

  it('rejects unrecognized JSON shape', () => {
    expect(() => parseToUCAS('{"foo":"bar"}')).toThrow(/无法识别的 JSON 格式/)
  })

  it('rejects markdown without role separators', () => {
    expect(() => parseToUCAS('这只是一段普通文本，没有角色分隔。')).toThrow(/未识别到有效的对话轮次/)
  })

  it('rejects ChatGPT export without usable messages', () => {
    const empty = { title: '空对话', mapping: { root: { id: 'root', parent: null, children: [], message: null } } }
    expect(() => parseToUCAS(JSON.stringify(empty))).toThrow(/未在 conversations\.json/)
  })

  it('rejects zero or more than 100 nodes', () => {
    expect(() =>
      parseToUCAS(
        JSON.stringify({
          schema_version: '1.0',
          title: 'empty',
          nodes: []
        })
      )
    ).toThrow(/1–100/)

    const nodes = Array.from({ length: 101 }, (_, i) => ({
      client_id: `n${i + 1}`,
      parent_client_id: i === 0 ? null : `n${i}`,
      role: 'user',
      content: `message ${i + 1}`,
      artifacts: []
    }))
    expect(() =>
      parseToUCAS(
        JSON.stringify({
          schema_version: '1.0',
          title: 'too many',
          nodes
        })
      )
    ).toThrow(/1–100/)
  })

  it('rejects markdown with more than 100 turns', () => {
    const lines: string[] = []
    for (let i = 0; i < 51; i++) {
      lines.push(`User: 问题 ${i + 1}`)
      lines.push(`Assistant: 回答 ${i + 1}`)
    }
    expect(() => parseToUCAS(lines.join('\n'))).toThrow(/1–100/)
  })

  it('rejects artifact source_code larger than 512KB', () => {
    const huge = 'a'.repeat(524288 + 1)
    const doc = {
      schema_version: '1.0',
      title: 'large artifact',
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          role: 'assistant',
          content: 'done',
          artifacts: [{ artifact_type: 'html', title: 'big', source_code: huge }]
        }
      ]
    }
    expect(() => parseToUCAS(JSON.stringify(doc))).toThrow(/512KB/)
  })

  it('rejects empty node content and duplicate client_id', () => {
    expect(() =>
      parseToUCAS(
        JSON.stringify({
          schema_version: '1.0',
          title: 'bad',
          nodes: [{ client_id: 'n1', role: 'user', content: '   ', artifacts: [] }]
        })
      )
    ).toThrow(/content 不能为空/)

    expect(() =>
      parseToUCAS(
        JSON.stringify({
          schema_version: '1.0',
          title: 'dup',
          nodes: [
            { client_id: 'n1', role: 'user', content: 'a', artifacts: [] },
            { client_id: 'n1', role: 'assistant', content: 'b', artifacts: [] }
          ]
        })
      )
    ).toThrow(/重复的 client_id/)
  })
})
