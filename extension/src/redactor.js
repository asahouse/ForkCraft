(function (root) {
  'use strict'

  // Mirrors backend/internal/redactor/patterns.go and frontend/composables/useRedactor.ts 1:1.
  var PLACEHOLDERS = {
    api_key: '[已脱敏_API_KEY]',
    bearer_token: 'Bearer [已脱敏_TOKEN]',
    cloud_key: '[已脱敏_CLOUD_KEY]',
    id_card: '[已脱敏_身份证]',
    phone: '[已脱敏_手机号]',
    email: '[已脱敏_邮箱]',
    private_ip: '[已脱敏_内网IP]'
  }

  var RULES = [
    {
      category: 'api_key',
      severity: 'high',
      placeholder: PLACEHOLDERS.api_key,
      source: '\\bsk-[a-zA-Z0-9_-]{20,}\\b',
      flags: 'g',
      digitBoundary: false,
      secret: true
    },
    {
      category: 'bearer_token',
      severity: 'high',
      placeholder: PLACEHOLDERS.bearer_token,
      source: 'Bearer\\s+[A-Za-z0-9\\-._~+/]+=*',
      flags: 'g',
      digitBoundary: false,
      secret: true
    },
    {
      category: 'cloud_key',
      severity: 'high',
      placeholder: PLACEHOLDERS.cloud_key,
      source: '\\b(?:LTAI[A-Za-z0-9]{12,24}|AKIA[0-9A-Z]{16}|AKID[A-Za-z0-9]{32})\\b',
      flags: 'g',
      digitBoundary: false,
      secret: true
    },
    {
      category: 'id_card',
      severity: 'high',
      placeholder: PLACEHOLDERS.id_card,
      source: '[1-9]\\d{5}(?:19|20)\\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\\d|3[01])\\d{3}[\\dXx]',
      flags: 'g',
      digitBoundary: true,
      secret: false
    },
    {
      category: 'phone',
      severity: 'medium',
      placeholder: PLACEHOLDERS.phone,
      source: '1[3-9]\\d{9}',
      flags: 'g',
      digitBoundary: true,
      secret: false
    },
    {
      category: 'email',
      severity: 'medium',
      placeholder: PLACEHOLDERS.email,
      source: '[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\\.[a-zA-Z]{2,}',
      flags: 'g',
      digitBoundary: false,
      secret: false
    },
    {
      category: 'private_ip',
      severity: 'medium',
      placeholder: PLACEHOLDERS.private_ip,
      source: '\\b(?:10\\.\\d{1,3}\\.\\d{1,3}\\.\\d{1,3}|192\\.168\\.\\d{1,3}\\.\\d{1,3}|172\\.(?:1[6-9]|2\\d|3[01])\\.\\d{1,3}\\.\\d{1,3})\\b',
      flags: 'g',
      digitBoundary: false,
      secret: false
    }
  ]

  function isDigitCode(code) {
    return code >= 48 && code <= 57
  }

  function isSecretCategory(category) {
    return category === 'api_key' || category === 'bearer_token' || category === 'cloud_key'
  }

  function scanText(text) {
    if (!text || typeof text !== 'string') return []
    var candidates = []
    for (var r = 0; r < RULES.length; r += 1) {
      var rule = RULES[r]
      var re = new RegExp(rule.source, 'g')
      var match
      while ((match = re.exec(text)) !== null) {
        var start = match.index
        var end = start + match[0].length
        if (start >= end) continue
        if (rule.digitBoundary) {
          if (start > 0 && isDigitCode(text.charCodeAt(start - 1))) continue
          if (end < text.length && isDigitCode(text.charCodeAt(end))) continue
        }
        candidates.push({
          category: rule.category,
          severity: rule.severity,
          placeholder: rule.placeholder,
          start: start,
          end: end,
          secret: rule.secret
        })
      }
    }
    if (candidates.length === 0) return []

    candidates.sort(function (a, b) {
      if (a.start !== b.start) return a.start - b.start
      if (a.end !== b.end) return b.end - a.end
      if (a.severity !== b.severity) {
        if (a.severity === 'high') return -1
        if (b.severity === 'high') return 1
      }
      return 0
    })

    var selected = []
    var lastEnd = -1
    for (var i = 0; i < candidates.length; i += 1) {
      if (candidates[i].start < lastEnd) continue
      selected.push(candidates[i])
      lastEnd = candidates[i].end
    }
    return selected
  }

  function hasHighRisk(text) {
    return scanText(text).some(function (hit) {
      return hit.severity === 'high'
    })
  }

  function maskText(text) {
    var stats = { secrets_masked: 0, pii_masked: 0 }
    if (!text || typeof text !== 'string') return { text: text || '', stats: stats, hits: [] }
    var hits = scanText(text)
    if (hits.length === 0) return { text: text, stats: stats, hits: hits }

    var masked = ''
    var last = 0
    for (var i = 0; i < hits.length; i += 1) {
      var hit = hits[i]
      masked += text.slice(last, hit.start)
      masked += hit.placeholder
      last = hit.end
      if (isSecretCategory(hit.category)) stats.secrets_masked += 1
      else stats.pii_masked += 1
    }
    masked += text.slice(last)
    return { text: masked, stats: stats, hits: hits }
  }

  function cloneMeta(meta) {
    if (meta === undefined) return undefined
    return JSON.parse(JSON.stringify(meta))
  }

  function maskUCAS(doc) {
    var total = { secrets_masked: 0, pii_masked: 0 }
    function maskField(value) {
      var res = maskText(typeof value === 'string' ? value : '')
      total.secrets_masked += res.stats.secrets_masked
      total.pii_masked += res.stats.pii_masked
      return res.text
    }

    var nodes = (doc.nodes || []).map(function (node) {
      return {
        client_id: node.client_id,
        parent_client_id: node.parent_client_id === undefined ? null : node.parent_client_id,
        branch_label: node.branch_label || 'main',
        role: node.role,
        content: maskField(node.content),
        reasoning:
          node.reasoning === null || node.reasoning === undefined ? null : maskField(node.reasoning),
        model_name: node.model_name === undefined ? null : node.model_name,
        artifacts: (node.artifacts || []).map(function (artifact) {
          var next = {
            artifact_type: artifact.artifact_type,
            title: maskField(artifact.title || ''),
            source_code: maskField(artifact.source_code || '')
          }
          if (artifact.meta !== undefined) next.meta = cloneMeta(artifact.meta)
          return next
        })
      }
    })

    var out = {
      schema_version: doc.schema_version || '1.0',
      source_platform: doc.source_platform || 'manual',
      source_url: doc.source_url || '',
      title: maskField(doc.title || ''),
      category: doc.category || 'doc_report',
      exported_at: doc.exported_at || new Date().toISOString(),
      redaction_confirmed: doc.redaction_confirmed === true,
      redaction_stats: {
        secrets_masked: (doc.redaction_stats && doc.redaction_stats.secrets_masked ? doc.redaction_stats.secrets_masked : 0) + total.secrets_masked,
        pii_masked: (doc.redaction_stats && doc.redaction_stats.pii_masked ? doc.redaction_stats.pii_masked : 0) + total.pii_masked
      },
      nodes: nodes
    }
    return { document: out, stats: total }
  }

  var api = {
    PLACEHOLDERS: PLACEHOLDERS,
    RULES: RULES,
    scanText: scanText,
    hasHighRisk: hasHighRisk,
    maskText: maskText,
    maskUCAS: maskUCAS
  }

  if (root) root.FCExtRedactor = api
  if (typeof module !== 'undefined' && module.exports) module.exports = api
})(typeof globalThis !== 'undefined' ? globalThis : this)
