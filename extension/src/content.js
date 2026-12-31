(function (root) {
  'use strict'

  var MAX_ARTIFACT_BYTES = 524288
  var MAX_NODES = 100
  var BLOCK_TAGS = {
    P: true, DIV: true, LI: true, UL: true, OL: true, SECTION: true, ARTICLE: true,
    H1: true, H2: true, H3: true, H4: true, H5: true, H6: true, TR: true, TABLE: true,
    BLOCKQUOTE: true, HEADER: true, FOOTER: true, MAIN: true
  }
  var SKIP_TAGS = { SCRIPT: true, STYLE: true, NOSCRIPT: true, SVG: true, BUTTON: true, TEMPLATE: true }

  function safeQueryAll(scope, selector) {
    if (!scope || !selector || typeof selector !== 'string') return []
    try {
      return Array.prototype.slice.call(scope.querySelectorAll(selector))
    } catch (err) {
      return []
    }
  }

  function safeMatches(el, selector) {
    if (!el || !selector || typeof el.matches !== 'function') return false
    try {
      return el.matches(selector)
    } catch (err) {
      return false
    }
  }

  function sanitizeLang(value) {
    var raw = String(value || '').trim().toLowerCase()
    var match = /^[a-z0-9_+#.-]{1,24}$/.exec(raw)
    if (!match) return ''
    return raw === 'htm' ? 'html' : raw
  }

  function detectCodeLanguage(codeEl, preEl) {
    var attrs = []
    if (codeEl) {
      attrs.push(codeEl.getAttribute('data-language'), codeEl.getAttribute('lang'), codeEl.getAttribute('data-lang'), codeEl.className)
    }
    if (preEl) {
      attrs.push(preEl.getAttribute('data-language'), preEl.getAttribute('lang'), preEl.className)
    }
    for (var i = 0; i < attrs.length; i += 1) {
      var value = attrs[i]
      if (!value || typeof value !== 'string') continue
      var match = /(?:language-|lang-)([a-z0-9_+#.-]{1,24})/i.exec(value)
      if (match) return sanitizeLang(match[1])
      var direct = sanitizeLang(value)
      if (direct && !/\s/.test(value.trim())) return direct
    }
    if (preEl && preEl.parentElement) {
      var header = preEl.parentElement.querySelector("[class*='language'], [class*='lang'], [class*='code-title']")
      if (header) {
        var label = sanitizeLang(header.textContent)
        if (label) return label
      }
    }
    return ''
  }

  function serializeChildren(el) {
    var out = ''
    for (var i = 0; i < el.childNodes.length; i += 1) {
      out += serializeNode(el.childNodes[i])
    }
    return out
  }

  function serializeNode(node) {
    if (!node) return ''
    if (node.nodeType === 3) return node.nodeValue || ''
    if (node.nodeType !== 1) return ''
    var tag = node.tagName ? node.tagName.toUpperCase() : ''
    if (SKIP_TAGS[tag]) return ''
    if (tag === 'BR') return '\n'

    if (tag === 'PRE') {
      var codeEl = node.querySelector('code') || node
      var lang = detectCodeLanguage(codeEl, node)
      var codeText = String(codeEl.textContent || '').replace(/\r\n?/g, '\n').replace(/\s+$/, '')
      return '\n```' + lang + '\n' + codeText + '\n```\n'
    }
    if (tag === 'CODE') {
      if (node.parentElement && node.parentElement.tagName && node.parentElement.tagName.toUpperCase() === 'PRE') {
        return node.textContent || ''
      }
      var inline = String(node.textContent || '')
      if (!inline) return ''
      return inline.indexOf('`') === -1 ? '`' + inline + '`' : inline
    }
    var children = serializeChildren(node)
    if (BLOCK_TAGS[tag]) return '\n' + children + '\n'
    return children
  }

  function normalizeText(text) {
    return String(text || '')
      .replace(/\r\n?/g, '\n')
      .replace(/[ \t]+\n/g, '\n')
      .replace(/\n{3,}/g, '\n\n')
      .replace(/^\n+|\n+$/g, '')
      .trim()
  }

  function extractTurnText(turnEl, adapter) {
    var selectors = (adapter && adapter.selectors) || {}
    var candidates = safeQueryAll(turnEl, selectors.content)
    if (safeMatches(turnEl, selectors.content)) candidates.push(turnEl)

    var best = null
    var bestLen = -1
    for (var i = 0; i < candidates.length; i += 1) {
      var text = String(candidates[i].textContent || '')
      if (text.trim().length > bestLen) {
        best = candidates[i]
        bestLen = text.trim().length
      }
    }
    var source = best || turnEl
    return normalizeText(serializeNode(source))
  }

  function classifyTurn(turnEl, adapter) {
    var selectors = (adapter && adapter.selectors) || {}
    if (safeMatches(turnEl, selectors.user_turn)) return 'user'
    if (safeMatches(turnEl, selectors.assistant_turn)) return 'assistant'

    var hint = [
      turnEl.getAttribute('data-message-author-role'),
      turnEl.getAttribute('data-role'),
      turnEl.getAttribute('data-testid'),
      turnEl.getAttribute('class')
    ]
      .filter(Boolean)
      .join(' ')
    if (/user|human|send_message|self|mine|question/i.test(hint)) return 'user'
    if (/assistant|bot|receive_message|answer|claude-message/i.test(hint)) return 'assistant'
    return null
  }

  function dedupeNested(elements) {
    var set = new Set(elements)
    return elements.filter(function (el) {
      var parent = el.parentElement
      while (parent) {
        if (set.has(parent)) return false
        parent = parent.parentElement
      }
      return true
    })
  }

  function utf8ByteLength(value) {
    if (typeof TextEncoder !== 'undefined') {
      return new TextEncoder().encode(value).length
    }
    return unescape(encodeURIComponent(value)).length
  }

  function isCompleteHTML(code) {
    var lower = code.toLowerCase()
    if (/<!doctype\s+html|<html[\s>]|<body[\s>]/.test(lower)) return true
    if (lower.indexOf('<script') !== -1 && (lower.indexOf('<div') !== -1 || lower.indexOf('<canvas') !== -1)) {
      return code.trim().length >= 200
    }
    return false
  }

  function parseFences(markdown) {
    var blocks = []
    var re = /```([a-zA-Z0-9_+#.-]*)[ \t]*\r?\n([\s\S]*?)```/g
    var match
    while ((match = re.exec(markdown)) !== null) {
      var lang = sanitizeLang(match[1])
      var code = match[2] || ''
      if (code.trim() !== '') blocks.push({ lang: lang, code: code })
    }
    return blocks
  }

  function buildArtifacts(markdown) {
    var blocks = parseFences(markdown)
    var bestHTML = null
    var bestSVG = null
    var lastMermaid = null

    for (var i = 0; i < blocks.length; i += 1) {
      var block = blocks[i]
      var lang = block.lang
      var code = block.code
      if (utf8ByteLength(code) > MAX_ARTIFACT_BYTES) continue

      if (lang === 'html') {
        if (isCompleteHTML(code) && (!bestHTML || code.length >= bestHTML.length)) {
          bestHTML = code
        }
      } else if (lang === 'svg' || lang === 'xml') {
        var trimmed = code.trim()
        if (/^<svg[\s>]/i.test(trimmed) && /<\/svg>$/i.test(trimmed)) {
          if (!bestSVG || code.length >= bestSVG.length) bestSVG = code
        }
      } else if (lang === 'mermaid') {
        lastMermaid = code
      }
    }

    var artifacts = []
    if (bestHTML) {
      artifacts.push({
        artifact_type: 'html',
        title: '对话提取的 HTML 产物',
        source_code: bestHTML,
        meta: { extracted_by: 'forkcraft-extension' }
      })
    }
    if (bestSVG) {
      artifacts.push({
        artifact_type: 'svg',
        title: '对话提取的 SVG 产物',
        source_code: bestSVG,
        meta: { extracted_by: 'forkcraft-extension' }
      })
    }
    if (lastMermaid) {
      artifacts.push({
        artifact_type: 'mermaid',
        title: '对话提取的 Mermaid 图表',
        source_code: lastMermaid,
        meta: { extracted_by: 'forkcraft-extension' }
      })
    }
    return artifacts
  }

  function truncateRunes(value, max) {
    var runes = Array.from(String(value || ''))
    if (runes.length <= max) return runes.join('')
    return runes.slice(0, max).join('')
  }

  function cleanTitle(raw) {
    return String(raw || '')
      .replace(/\s*[-|–—]\s*(DeepSeek|豆包|Doubao|Kimi|通义千问|Qwen|ChatGPT|Claude)\s*$/i, '')
      .replace(/\s+/g, ' ')
      .trim()
  }

  function deriveTitle(turns, adapter) {
    var selectors = (adapter && adapter.selectors) || {}
    var titleEl = safeQueryAll(document, selectors.title)[0]
    var raw = (titleEl && titleEl.textContent) || document.title || ''
    var cleaned = cleanTitle(raw)
    if (cleaned && !/^(deepseek|doubao|豆包|kimi|通义千问|qwen|chatgpt|claude|new chat)$/i.test(cleaned)) {
      return truncateRunes(cleaned, 200)
    }
    var firstUser = turns.filter(function (t) { return t.role === 'user' })[0] || turns[0]
    if (firstUser) {
      var line = firstUser.content.split(/\r?\n/).map(function (l) { return l.trim() }).filter(Boolean)[0] || ''
      if (line) return truncateRunes(line.replace(/^#{1,6}\s*/, ''), 60)
    }
    return '未命名对话'
  }

  function detectCategory(turns) {
    for (var i = 0; i < turns.length; i += 1) {
      var turn = turns[i]
      if ((turn.artifacts || []).some(function (a) {
        return a.artifact_type === 'html' || a.artifact_type === 'svg' || a.artifact_type === 'mermaid'
      })) {
        return 'html_app'
      }
      if (/```(?:html|htm|svg|xml|mermaid)\b/i.test(turn.content)) return 'html_app'
      if (/<(?:!doctype\s+html|html|body)[\s>]/i.test(turn.content)) return 'html_app'
    }
    return 'doc_report'
  }

  var GENERIC_ADAPTER = {
    platform: 'manual',
    label: '通用网页',
    default_model: '',
    selectors: {
      turn: "[data-message-author-role], article, [class*='message-item'], [class*='chat-message']",
      user_turn: "[data-message-author-role='user'], [data-role='user'], [class*='message-item'][class*='user']",
      assistant_turn: "[data-message-author-role='assistant'], [data-role='assistant'], [class*='message-item'][class*='assistant']",
      content: ".markdown, [class*='markdown'], [class*='message-content'], [class*='content']",
      code_block: 'pre code',
      code_language: "pre code[class*='language-']",
      title: 'title'
    }
  }

  async function extract() {
    var adaptersMod = root.FCExtAdapters
    if (!adaptersMod) {
      return { ok: false, error: '适配器模块未加载，请重新打开插件弹窗。' }
    }
    var resolved = await adaptersMod.resolveForCurrentPage(location.hostname)
    var adapter = resolved.adapter
    var usedGeneric = false
    if (!adapter) {
      adapter = GENERIC_ADAPTER
      usedGeneric = true
    }

    var selectors = adapter.selectors || {}
    var turnEls = dedupeNested(safeQueryAll(document, selectors.turn))
    if (turnEls.length === 0) {
      return {
        ok: false,
        error: usedGeneric
          ? '当前页面暂不在支持列表中，且未能自动识别对话内容。请确认已打开具体对话页。'
          : '未在当前页面找到对话消息，请确认页面已加载完成并滚动到包含对话的位置。'
      }
    }

    var turns = []
    var prevRole = 'assistant'
    for (var i = 0; i < turnEls.length; i += 1) {
      var el = turnEls[i]
      var role = classifyTurn(el, adapter)
      if (!role) {
        role = prevRole === 'user' ? 'assistant' : 'user'
      }
      prevRole = role
      var content = extractTurnText(el, adapter)
      if (!content || !content.trim()) continue
      turns.push({
        role: role,
        content: content,
        artifacts: role === 'assistant' ? buildArtifacts(content) : []
      })
    }

    if (turns.length === 0) {
      return {
        ok: false,
        error: '捕获到消息容器但文本为空，可能是页面仍在流式输出或结构已更新。'
      }
    }

    if (turns.length > MAX_NODES) {
      turns = turns.slice(turns.length - MAX_NODES)
    }

    var modelName = adapter.default_model || null
    var nodes = turns.map(function (turn, index) {
      var clientID = 'n' + (index + 1)
      return {
        client_id: clientID,
        parent_client_id: index === 0 ? null : 'n' + index,
        branch_label: 'main',
        role: turn.role,
        content: turn.content,
        reasoning: null,
        model_name: turn.role === 'assistant' ? modelName : null,
        artifacts: turn.artifacts
      }
    })

    var platform = adapter.platform && adapter.platform !== 'manual' ? adapter.platform : 'manual'
    var doc = {
      schema_version: '1.0',
      source_platform: platform,
      source_url: location.href,
      title: deriveTitle(turns, adapter),
      category: detectCategory(turns),
      exported_at: new Date().toISOString(),
      redaction_confirmed: false,
      redaction_stats: { secrets_masked: 0, pii_masked: 0 },
      nodes: nodes
    }

    return {
      ok: true,
      document: doc,
      platform: platform,
      adapter_label: adapter.label || platform,
      hostname: location.hostname,
      used_generic: usedGeneric,
      round_count: nodes.length,
      artifact_count: nodes.reduce(function (sum, n) { return sum + n.artifacts.length }, 0)
    }
  }

  var api = { extract: extract, parseFences: parseFences, buildArtifacts: buildArtifacts, isCompleteHTML: isCompleteHTML }
  root.FCExtContent = api
  if (typeof module !== 'undefined' && module.exports) module.exports = api
})(typeof globalThis !== 'undefined' ? globalThis : this)
