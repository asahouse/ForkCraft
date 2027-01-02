import { describe, expect, it } from 'vitest'
import { VALID_SOURCE_PLATFORMS, analyzeImportFile, parseToUCAS } from '../ucas'
import type { UCASDocument, UCASSourcePlatform } from '../ucas'
import {
  CHAT_AGENT_PLATFORMS,
  CODING_AGENT_PLATFORMS,
  IMPORT_PLATFORMS,
  getImportPlatformMeta,
  recognizeShareUrl
} from '../platforms'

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

describe('analyzeImportFile — single-file HTML', () => {
  it('detects .html file, extracts <title>, classifies html_app and keeps platform unknown', () => {
    const html = [
      '<!DOCTYPE html>',
      '<html lang="zh-CN">',
      '<head><meta charset="utf-8" /><title>  我的网页作品  </title></head>',
      '<body><h1>Hello</h1></body>',
      '</html>'
    ].join('\n')

    const result = analyzeImportFile({ content: html, fileName: 'demo.html', mimeType: 'text/html' })
    expect(result.detectedFormat).toBe('html_file')
    expect(result.detectedFormatLabel).toBe('单文件 HTML 网页')
    expect(result.detectedCategory).toBe('html_app')
    expect(result.detectedPlatform).toBeNull()
    expect(result.platformConfidence).toBe('unknown')
    expect(result.platformReason).toBe('单文件 HTML 未包含平台元数据，请手动选择生成平台')
    expect(result.doc.source_platform).toBe('manual')
    expect(result.doc.title).toBe('我的网页作品')
    expect(result.doc.category).toBe('html_app')
    expect(result.turnCount).toBe(1)
    expect(result.doc.nodes).toHaveLength(1)
    expect(result.doc.nodes[0].role).toBe('assistant')
    expect(result.doc.nodes[0].client_id).toBe('n1')
    expect(result.doc.nodes[0].branch_label).toBe('main')
    expect(result.doc.nodes[0].content).toBe('已导入单文件交互网页：我的网页作品')
    expect(result.doc.nodes[0].artifacts).toHaveLength(1)
    expect(result.doc.nodes[0].artifacts[0].artifact_type).toBe('html')
    expect(result.doc.nodes[0].artifacts[0].title).toBe('我的网页作品')
    expect(result.doc.nodes[0].artifacts[0].source_code).toBe(html.trim())
    expect(result.detectedArtifacts).toEqual([
      { type: 'html', title: '我的网页作品', nodeIndex: 0 }
    ])
  })

  it('falls back to file base name when <title> is absent', () => {
    const html = '<html><body><p>hi</p></body></html>'
    const result = analyzeImportFile({ content: html, fileName: 'landing.html' })
    expect(result.doc.title).toBe('landing')
    expect(result.doc.nodes[0].content).toContain('landing')
  })

  it('rejects HTML files larger than 512KB', () => {
    const huge = '<!DOCTYPE html><html><body>' + 'a'.repeat(524288) + '</body></html>'
    expect(() => analyzeImportFile({ content: huge, fileName: 'big.html' })).toThrow(/512KB/)
  })

  it('infers platform from HTML comment keywords when present', () => {
    const html = '<!-- generated by DeepSeek -->\n<!DOCTYPE html><html><head><title>T</title></head><body></body></html>'
    const result = analyzeImportFile({ content: html, fileName: 'app.html' })
    expect(result.detectedPlatform).toBe('deepseek')
    expect(result.platformConfidence).toBe('inferred')
    expect(result.doc.source_platform).toBe('deepseek')
  })
})

describe('analyzeImportFile — ChatGPT conversations.json', () => {
  it('detects ChatGPT export with explicit platform', () => {
    const conv = {
      title: 'ChatGPT 导出对话',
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
            content: { content_type: 'text', parts: ['<!DOCTYPE html><html><body>ok</body></html>'] }
          }
        }
      }
    }

    const result = analyzeImportFile({
      content: JSON.stringify([conv]),
      fileName: 'conversations.json',
      mimeType: 'application/json'
    })
    expect(result.detectedFormat).toBe('chatgpt_json')
    expect(result.detectedFormatLabel).toBe('ChatGPT 官方导出文件 (.json)')
    expect(result.detectedPlatform).toBe('chatgpt')
    expect(result.platformConfidence).toBe('explicit')
    expect(result.platformReason).toBe('检测到 ChatGPT mapping 对话树结构')
    expect(result.doc.source_platform).toBe('chatgpt')
    expect(result.turnCount).toBe(2)
    expect(result.detectedCategory).toBe('html_app')
  })
})

describe('analyzeImportFile — generic AI conversation JSON', () => {
  it('normalizes { messages } export and infers platform from model field', () => {
    const payload = {
      title: '通用导出对话',
      model: 'deepseek-chat',
      messages: [
        { role: 'system', content: '你是助手' },
        { role: 'user', content: '你好' },
        { role: 'ai', content: '你好，请问有什么可以帮你？' }
      ]
    }
    const result = analyzeImportFile({
      content: JSON.stringify(payload),
      fileName: 'export.json'
    })
    expect(result.detectedFormat).toBe('generic_json')
    expect(result.detectedFormatLabel).toBe('通用 AI 对话导出 (.json)')
    expect(result.detectedPlatform).toBe('deepseek')
    expect(result.platformConfidence).toBe('inferred')
    expect(result.doc.source_platform).toBe('deepseek')
    expect(result.doc.title).toBe('通用导出对话')
    expect(result.turnCount).toBe(3)
    expect(result.doc.nodes.map((n) => n.role)).toEqual(['system', 'user', 'assistant'])
    expect(result.doc.nodes.map((n) => n.client_id)).toEqual(['n1', 'n2', 'n3'])
    expect(result.doc.nodes.map((n) => n.parent_client_id)).toEqual([null, 'n1', 'n2'])
    expect(result.detectedCategory).toBe('doc_report')
  })

  it('supports Claude chat_messages export with sender/text fields', () => {
    const payload = {
      name: 'Claude 对话',
      chat_messages: [
        { sender: 'human', text: '帮我写一段文案' },
        { sender: 'assistant', text: '这是文案内容。', model: 'claude-3-5-sonnet' }
      ]
    }
    const result = analyzeImportFile({ content: JSON.stringify(payload), fileName: 'claude.json' })
    expect(result.detectedFormat).toBe('generic_json')
    expect(result.detectedPlatform).toBe('claude')
    expect(result.doc.source_platform).toBe('claude')
    expect(result.doc.nodes).toHaveLength(2)
    expect(result.doc.nodes[0].role).toBe('user')
    expect(result.doc.nodes[1].role).toBe('assistant')
    expect(result.doc.nodes[1].content).toBe('这是文案内容。')
    expect(result.doc.nodes[1].model_name).toBe('claude-3-5-sonnet')
  })

  it('supports top-level array of { sender, text } messages and reports unknown platform', () => {
    const payload = [
      { sender: 'user', text: '第一问' },
      { sender: 'bot', text: '第一答' }
    ]
    const result = analyzeImportFile({ content: JSON.stringify(payload) })
    expect(result.detectedFormat).toBe('generic_json')
    expect(result.detectedPlatform).toBeNull()
    expect(result.platformConfidence).toBe('unknown')
    expect(result.doc.source_platform).toBe('manual')
    expect(result.turnCount).toBe(2)
    expect(result.doc.nodes.map((n) => n.role)).toEqual(['user', 'assistant'])
  })

  it('rejects generic JSON with more than 100 messages', () => {
    const messages = Array.from({ length: 101 }, (_, i) => ({
      role: i % 2 === 0 ? 'user' : 'assistant',
      content: `message ${i + 1}`
    }))
    expect(() => analyzeImportFile({ content: JSON.stringify({ messages }) })).toThrow(/1–100/)
  })
})

describe('analyzeImportFile — Markdown dialogue and documents', () => {
  it('recognizes Markdown dialogue with HTML code block as html_app with extracted artifact', () => {
    const markdown = [
      'DeepSeek 对话记录',
      '',
      'User: 帮我做一个待办清单页面',
      'Assistant: 好的，代码如下：',
      '```html',
      '<!DOCTYPE html>',
      '<html><head><title>待办清单</title></head><body></body></html>',
      '```'
    ].join('\n')

    const result = analyzeImportFile({ content: markdown, fileName: 'chat.md' })
    expect(result.detectedFormat).toBe('markdown_dialogue')
    expect(result.detectedFormatLabel).toBe('Markdown 多轮对话记录')
    expect(result.detectedCategory).toBe('html_app')
    expect(result.turnCount).toBe(2)
    expect(result.detectedArtifacts).toHaveLength(1)
    expect(result.detectedArtifacts[0].type).toBe('html')
    expect(result.detectedArtifacts[0].title).toBe('待办清单')
    expect(result.detectedArtifacts[0].nodeIndex).toBe(1)
    expect(result.detectedPlatform).toBe('deepseek')
    expect(result.platformConfidence).toBe('inferred')
    expect(result.doc.source_platform).toBe('deepseek')
    expect(result.doc.category).toBe('html_app')
  })

  it('wraps a pure Markdown report without role markers as markdown_doc and doc_report', () => {
    const markdown = [
      '# 2026 新能源汽车行业研究报告',
      '',
      '## 摘要',
      '本报告分析了行业增长趋势与竞争格局。',
      '',
      '- 市场规模持续扩大',
      '- 供应链加速整合'
    ].join('\n')

    const result = analyzeImportFile({ content: markdown, fileName: 'industry-report.md' })
    expect(result.detectedFormat).toBe('markdown_doc')
    expect(result.detectedFormatLabel).toBe('Markdown 文稿 / 研报')
    expect(result.detectedCategory).toBe('doc_report')
    expect(result.categoryReason).toBe(
      '检测到 Markdown 文稿内容（未含多轮角色分隔），已自动归类为研报与图文'
    )
    expect(result.detectedPlatform).toBeNull()
    expect(result.platformConfidence).toBe('unknown')
    expect(result.doc.source_platform).toBe('manual')
    expect(result.doc.title).toBe('2026 新能源汽车行业研究报告')
    expect(result.doc.category).toBe('doc_report')
    expect(result.turnCount).toBe(1)
    expect(result.doc.nodes).toHaveLength(1)
    expect(result.doc.nodes[0].role).toBe('assistant')
    expect(result.doc.nodes[0].content).toBe(markdown.trim())
  })

  it('uses file base name as title for markdown_doc when no heading exists', () => {
    const result = analyzeImportFile({
      content: '这是一份没有标题但内容完整的研究文稿。',
      fileName: 'market-notes.md'
    })
    expect(result.detectedFormat).toBe('markdown_doc')
    expect(result.doc.title).toBe('market-notes')
  })

  it('classifies a short Markdown image gallery as image_gallery', () => {
    const markdown = [
      'User: 帮我整理几张产品概念图',
      'Assistant: 好的，以下是概念图：',
      '![概念图一](https://example.com/a.png)',
      '![概念图二](https://example.com/b.png)'
    ].join('\n')

    const result = analyzeImportFile({ content: markdown, fileName: 'gallery.md' })
    expect(result.detectedFormat).toBe('markdown_dialogue')
    expect(result.detectedCategory).toBe('image_gallery')
    expect(result.doc.category).toBe('image_gallery')
    expect(result.categoryReason).toContain('图片')
  })
})

describe('analyzeImportFile — UCAS JSON and errors', () => {
  it('analyzes a valid UCAS document with explicit platform and category', () => {
    const doc: UCASDocument = {
      schema_version: '1.0',
      source_platform: 'kimi',
      source_url: '',
      title: 'UCAS 文档',
      category: 'doc_report',
      exported_at: '2025-01-01T00:00:00.000Z',
      redaction_confirmed: false,
      redaction_stats: { secrets_masked: 0, pii_masked: 0 },
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          branch_label: 'main',
          role: 'user',
          content: '写一份摘要',
          reasoning: null,
          model_name: null,
          artifacts: []
        }
      ]
    }
    const result = analyzeImportFile({ content: JSON.stringify(doc), fileName: 'doc.json' })
    expect(result.detectedFormat).toBe('ucas_json')
    expect(result.detectedFormatLabel).toBe('ForkCraft 标准对话包 (UCAS JSON)')
    expect(result.detectedPlatform).toBe('kimi')
    expect(result.platformConfidence).toBe('explicit')
    expect(result.detectedCategory).toBe('doc_report')
    expect(result.turnCount).toBe(1)
    expect(result.detectedArtifacts).toEqual([])
  })

  it('infers platform from node model_name when UCAS source_platform is manual', () => {
    const doc = {
      schema_version: '1.0',
      source_platform: 'manual',
      title: '节点模型推断',
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          role: 'assistant',
          content: 'hello',
          model_name: 'qwen-max',
          artifacts: []
        }
      ]
    }
    const result = analyzeImportFile({ content: JSON.stringify(doc) })
    expect(result.detectedPlatform).toBe('qwen')
    expect(result.platformConfidence).toBe('inferred')
    expect(result.doc.source_platform).toBe('qwen')
  })

  it('throws clear Chinese error on empty content', () => {
    expect(() => analyzeImportFile({ content: '   ' })).toThrow(/输入内容为空/)
  })
})

describe('platforms — 16 import platforms registry', () => {
  it('validates all 16 source platforms and matches platform metadata', () => {
    expect(VALID_SOURCE_PLATFORMS).toHaveLength(16)
    expect(IMPORT_PLATFORMS).toHaveLength(16)
    expect(IMPORT_PLATFORMS.map((item) => item.id)).toEqual([...VALID_SOURCE_PLATFORMS])
    expect(CODING_AGENT_PLATFORMS).toHaveLength(7)
    expect(CHAT_AGENT_PLATFORMS).toHaveLength(9)
    for (const id of VALID_SOURCE_PLATFORMS) {
      const meta = getImportPlatformMeta(id)
      expect(meta).not.toBeNull()
      expect(meta?.label).toBeTruthy()
      expect(meta?.iconUrl).toBeTruthy()
      expect(meta?.exportGuide).toBeTruthy()
    }
    expect(getImportPlatformMeta('not-a-platform')).toBeNull()
  })

  it('accepts every valid platform in UCAS parsing and rejects unknown ones', () => {
    for (const platform of VALID_SOURCE_PLATFORMS) {
      const parsed = parseToUCAS(
        JSON.stringify({
          schema_version: '1.0',
          source_platform: platform,
          title: '平台校验',
          nodes: [{ client_id: 'n1', role: 'user', content: 'hello', artifacts: [] }]
        })
      )
      expect(parsed.source_platform).toBe(platform)
    }
    expect(() =>
      parseToUCAS(
        JSON.stringify({
          schema_version: '1.0',
          source_platform: 'unknown_platform',
          title: '非法平台',
          nodes: [{ client_id: 'n1', role: 'user', content: 'hello', artifacts: [] }]
        })
      )
    ).toThrow(/source_platform 非法/)
  })
})

describe('platforms — recognizeShareUrl', () => {
  const cases: [string, UCASSourcePlatform][] = [
    ['https://qoder.cn/share/abc123', 'qoder'],
    ['https://www.qoder.com/share/abc123', 'qoder'],
    ['https://www.trae.cn/share/abc123', 'trae'],
    ['https://www.minimaxi.com/chat/share/abc123', 'minimax'],
    ['https://www.doubao.com/thread/abc123', 'doubao'],
    ['https://qwen.aliyun.com/share/abc123', 'qwen'],
    ['https://yb.tencent.com/s/abc123', 'yuanbao'],
    ['https://workbuddy.link/p/abc123', 'workbuddy'],
    ['https://www.workbuddy.cn/p/abc123', 'workbuddy'],
    ['https://codebuddy.ai/p/abc123', 'workbuddy']
  ]

  it.each(cases)('recognizes %s as %s', (url, expected) => {
    const result = recognizeShareUrl(url)
    expect(result.valid).toBe(true)
    expect(result.platform?.id).toBe(expected)
    expect(result.platform?.label).toBeTruthy()
    expect(result.normalizedUrl).toBeTruthy()
    expect(result.error).toBeUndefined()
  })

  it('parses WorkBuddy full share copy with newline and 【WorkBuddy】 prefix', () => {
    const richText =
      '【WorkBuddy】制作像素风格类八方旅人游戏\nhttps://workbuddy.link/p/mYevincXs9vPI3Yvpyi9ly?shareId=40dcf1ea-b15a-4ef4-a50b-5a90d8b0f701&ext2=copy_link'
    const result = recognizeShareUrl(richText)
    expect(result.valid).toBe(true)
    expect(result.normalizedUrl).toBe(
      'https://workbuddy.link/p/mYevincXs9vPI3Yvpyi9ly?shareId=40dcf1ea-b15a-4ef4-a50b-5a90d8b0f701&ext2=copy_link'
    )
    expect(result.platform?.id).toBe('workbuddy')
    expect(result.platform?.label).toBe('WorkBuddy')
    expect(result.extractedTitle).toBe('制作像素风格类八方旅人游戏')
    expect(result.fromRichText).toBe(true)
    expect(result.error).toBeUndefined()
  })

  it('parses Doubao and Yuanbao share copy with platform prefixes and filler phrases', () => {
    const doubao = recognizeShareUrl(
      '【豆包】帮我写一份行业研报\n点击查看：https://www.doubao.com/thread/abc123。'
    )
    expect(doubao.valid).toBe(true)
    expect(doubao.platform?.id).toBe('doubao')
    expect(doubao.extractedTitle).toBe('帮我写一份行业研报')
    expect(doubao.fromRichText).toBe(true)
    expect(doubao.normalizedUrl).toBe('https://www.doubao.com/thread/abc123')

    const yuanbao = recognizeShareUrl(
      '[腾讯元宝] 分享给你：新能源市场分析报告 https://yb.tencent.com/s/abc123'
    )
    expect(yuanbao.valid).toBe(true)
    expect(yuanbao.platform?.id).toBe('yuanbao')
    expect(yuanbao.extractedTitle).toBe('新能源市场分析报告')
    expect(yuanbao.fromRichText).toBe(true)
  })

  it('keeps plain URLs as non-rich text and reports clear errors', () => {
    const plain = recognizeShareUrl('https://workbuddy.link/p/abc123')
    expect(plain.valid).toBe(true)
    expect(plain.fromRichText).toBe(false)
    expect(plain.extractedTitle).toBeUndefined()

    const httpOnly = recognizeShareUrl('【豆包】标题 http://www.doubao.com/thread/abc123')
    expect(httpOnly.valid).toBe(false)
    expect(httpOnly.error).toBe('仅支持 https:// 安全分享链接')

    const noLink = recognizeShareUrl('【WorkBuddy】只有标题没有链接')
    expect(noLink.valid).toBe(false)
    expect(noLink.error).toBe('未在输入中识别到 https:// 分享链接')
  })

  it('rejects non-https, empty, unsupported and lookalike domains', () => {
    for (const url of [
      '',
      '   ',
      'http://qoder.cn/share/abc',
      'ftp://qoder.cn/share/abc',
      'not a url',
      'https://example.com/share/abc',
      'https://evilqoder.com/share/abc',
      'https://qoder.cn.evil.com/share/abc'
    ]) {
      const result = recognizeShareUrl(url)
      expect(result.valid).toBe(false)
      expect(result.platform).toBeNull()
      expect(result.error).toBeTruthy()
    }
  })
})

describe('analyzeImportFile — sourceUrl & platformHint passthrough', () => {
  it('writes sourceUrl into doc.source_url and applies platformHint as explicit platform', () => {
    const markdown = ['User: 帮我做一个页面', 'Assistant: 好的，这是结果'].join('\n')
    const result = analyzeImportFile({
      content: markdown,
      fileName: 'chat.md',
      sourceUrl: 'https://qoder.cn/share/abc123',
      platformHint: 'qoder'
    })
    expect(result.doc.source_url).toBe('https://qoder.cn/share/abc123')
    expect(result.detectedPlatform).toBe('qoder')
    expect(result.platformConfidence).toBe('explicit')
    expect(result.platformReason).toBe('已从分享链接域名自动识别来源平台')
    expect(result.doc.source_platform).toBe('qoder')
  })

  it('keeps content-explicit platform when platformHint points elsewhere', () => {
    const doc = {
      schema_version: '1.0',
      source_platform: 'kimi',
      title: '显式平台优先',
      nodes: [{ client_id: 'n1', role: 'user', content: 'hello', artifacts: [] }]
    }
    const result = analyzeImportFile({
      content: JSON.stringify(doc),
      sourceUrl: 'https://www.trae.cn/share/abc123',
      platformHint: 'trae'
    })
    expect(result.detectedPlatform).toBe('kimi')
    expect(result.platformConfidence).toBe('explicit')
    expect(result.doc.source_platform).toBe('kimi')
    expect(result.doc.source_url).toBe('https://www.trae.cn/share/abc123')
  })

  it('writes sourceUrl without requiring platformHint', () => {
    const result = analyzeImportFile({
      content: 'User: 你好\nAssistant: 你好',
      sourceUrl: 'https://www.doubao.com/thread/abc123'
    })
    expect(result.doc.source_url).toBe('https://www.doubao.com/thread/abc123')
    expect(result.detectedPlatform).toBeNull()
    expect(result.platformConfidence).toBe('unknown')
  })

  it('passes titleHint through for non-explicit-title content and respects explicit titles', () => {
    const markdown = ['User: 帮我做一个像素风小游戏', 'Assistant: 好的，这是结果'].join('\n')
    const hinted = analyzeImportFile({
      content: markdown,
      fileName: 'chat.md',
      platformHint: 'workbuddy',
      titleHint: '制作像素风格类八方旅人游戏'
    })
    expect(hinted.doc.title).toBe('制作像素风格类八方旅人游戏')
    expect(hinted.detectedPlatform).toBe('workbuddy')
    expect(hinted.doc.source_platform).toBe('workbuddy')

    const docWithTitle = {
      schema_version: '1.0',
      source_platform: 'workbuddy',
      title: 'JSON 显式标题',
      nodes: [{ client_id: 'n1', role: 'user', content: 'hello', artifacts: [] }]
    }
    const fromJson = analyzeImportFile({
      content: JSON.stringify(docWithTitle),
      titleHint: '分享口令标题'
    })
    expect(fromJson.doc.title).toBe('JSON 显式标题')

    const html = '<!DOCTYPE html><html><head><title>网页显式标题</title></head><body></body></html>'
    const fromHtml = analyzeImportFile({
      content: html,
      fileName: 'demo.html',
      titleHint: '分享口令标题'
    })
    expect(fromHtml.doc.title).toBe('网页显式标题')
  })

  it('infers newly added platforms from keywords and model names', () => {
    const html = '<!-- generated by Trae CN -->\n<!DOCTYPE html><html><head><title>T</title></head><body></body></html>'
    expect(analyzeImportFile({ content: html, fileName: 'app.html' }).detectedPlatform).toBe('trae')

    const ucas = {
      schema_version: '1.0',
      source_platform: 'manual',
      title: '模型推断',
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          role: 'assistant',
          content: 'hello',
          model_name: 'Qoder-CN',
          artifacts: []
        }
      ]
    }
    const result = analyzeImportFile({ content: JSON.stringify(ucas) })
    expect(result.detectedPlatform).toBe('qoder')
    expect(result.platformConfidence).toBe('inferred')
  })
})
