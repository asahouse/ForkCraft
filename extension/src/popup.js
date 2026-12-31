(function () {
  'use strict'

  var redactor = globalThis.FCExtRedactor
  var adapters = globalThis.FCExtAdapters

  var CATEGORY_LABELS = {
    api_key: '通用 API Key',
    bearer_token: 'Bearer 令牌',
    cloud_key: '云厂商密钥',
    id_card: '身份证号',
    phone: '手机号',
    email: '电子邮箱',
    private_ip: '内网 IP'
  }

  var el = {
    statusBar: document.getElementById('statusBar'),
    adapterMeta: document.getElementById('adapterMeta'),
    originInput: document.getElementById('originInput'),
    extractBtn: document.getElementById('extractBtn'),
    saveOriginBtn: document.getElementById('saveOriginBtn'),
    refreshBtn: document.getElementById('refreshBtn'),
    summaryCard: document.getElementById('summaryCard'),
    pageTitle: document.getElementById('pageTitle'),
    platformLabel: document.getElementById('platformLabel'),
    summaryLine: document.getElementById('summaryLine'),
    roundCount: document.getElementById('roundCount'),
    artifactCount: document.getElementById('artifactCount'),
    hitCount: document.getElementById('hitCount'),
    hitList: document.getElementById('hitList'),
    maskBtn: document.getElementById('maskBtn'),
    copyBtn: document.getElementById('copyBtn'),
    importBtn: document.getElementById('importBtn')
  }

  var state = {
    rawDoc: null,
    maskedDoc: null,
    extraction: null,
    origin: adapters ? adapters.DEFAULT_ORIGIN : 'https://forkcraft.cn'
  }

  function setStatus(type, message) {
    el.statusBar.className = 'status' + (type ? ' ' + type : '')
    el.statusBar.textContent = message
  }

  function setAdapterMeta(config) {
    if (!config) {
      el.adapterMeta.textContent = '使用内置配置'
      return
    }
    var sourceLabels = {
      remote: '在线配置',
      cache: '本地缓存',
      'stale-cache': '过期缓存',
      builtin: '内置默认'
    }
    var label = sourceLabels[config.source] || config.source || '内置默认'
    var time = config.updated_at ? config.updated_at.slice(0, 10) : ''
    el.adapterMeta.textContent = label + (time ? ' · ' + time : '')
  }

  function collectHits(doc) {
    var texts = [doc.title || '']
    ;(doc.nodes || []).forEach(function (node) {
      texts.push(node.content || '')
      if (node.reasoning) texts.push(node.reasoning)
      ;(node.artifacts || []).forEach(function (artifact) {
        texts.push(artifact.title || '')
        texts.push(artifact.source_code || '')
      })
    })
    var counter = {}
    var order = []
    var secrets = 0
    var pii = 0
    texts.forEach(function (text) {
      redactor.scanText(text).forEach(function (hit) {
        if (!counter[hit.category]) {
          counter[hit.category] = { count: 0, severity: hit.severity, placeholder: hit.placeholder, secret: hit.secret }
          order.push(hit.category)
        }
        counter[hit.category].count += 1
        if (hit.secret) secrets += 1
        else pii += 1
      })
    })
    return { counter: counter, order: order, total: secrets + pii, secrets: secrets, pii: pii }
  }

  function renderHits(hits) {
    el.hitList.textContent = ''
    if (hits.total === 0) {
      el.hitList.classList.add('hidden')
      return
    }
    el.hitList.classList.remove('hidden')
    hits.order.forEach(function (category) {
      var info = hits.counter[category]
      var li = document.createElement('li')
      var name = document.createElement('span')
      name.className = 'hit-tag ' + (info.severity === 'high' ? 'hit-high' : 'hit-medium')
      name.textContent = CATEGORY_LABELS[category] || category
      var detail = document.createElement('span')
      detail.textContent = info.count + ' 处 → ' + info.placeholder
      li.appendChild(name)
      li.appendChild(detail)
      el.hitList.appendChild(li)
    })
  }

  function renderExtraction(result) {
    state.rawDoc = result.document
    state.maskedDoc = null
    state.extraction = result

    var doc = result.document
    var hits = collectHits(doc)

    el.summaryCard.classList.remove('hidden')
    el.pageTitle.textContent = doc.title || '未命名对话'
    el.platformLabel.textContent = (result.adapter_label || result.platform) + (result.used_generic ? '（通用兜底）' : '')
    el.summaryLine.textContent =
      (doc.category === 'html_app' ? '已识别可运行网页/图形产物' : '已识别结构化文稿对话') +
      ' · 对话节点 ' + doc.nodes.length + ' 个'
    el.roundCount.textContent = String(result.round_count || doc.nodes.length)
    el.artifactCount.textContent = String(result.artifact_count || 0)
    el.hitCount.textContent = String(hits.total)
    el.hitCount.className = 'stat-num' + (hits.secrets > 0 ? ' high' : '')
    renderHits(hits)

    el.maskBtn.disabled = false
    el.maskBtn.textContent = hits.total > 0 ? '一键打码（命中 ' + hits.total + ' 处）' : '确认脱敏（无命中）'
    el.copyBtn.disabled = true
    el.importBtn.disabled = true

    if (hits.secrets > 0) {
      setStatus('warn', '检测到 ' + hits.secrets + ' 处高危密钥，请先点击「一键打码」后再复制或导入。')
    } else if (hits.total > 0) {
      setStatus('warn', '检测到 ' + hits.total + ' 处可能的隐私信息，建议先点击「一键打码」。')
    } else {
      setStatus('ok', '提取完成，未检测到敏感信息。点击「确认脱敏」后即可复制或导入。')
    }
  }

  async function ensureInject(tabId) {
    await chrome.scripting.executeScript({
      target: { tabId: tabId },
      files: ['src/adapters.js', 'src/redactor.js', 'src/content.js']
    })
    var results = await chrome.scripting.executeScript({
      target: { tabId: tabId },
      func: async function () {
        if (!globalThis.FCExtContent) {
          return { ok: false, error: '采集脚本尚未就绪，请刷新页面后重试。' }
        }
        return globalThis.FCExtContent.extract()
      }
    })
    return results && results[0] ? results[0].result : null
  }

  async function handleExtract() {
    el.extractBtn.disabled = true
    setStatus('', '正在提取当前页面对话…')
    try {
      var tabs = await chrome.tabs.query({ active: true, currentWindow: true })
      var tab = tabs && tabs[0]
      if (!tab || !tab.id) {
        setStatus('error', '未找到当前激活的标签页。')
        return
      }
      if (!tab.url || !/^https?:\/\//i.test(tab.url)) {
        setStatus('error', '请在 DeepSeek / 豆包 / Kimi / 通义千问 / ChatGPT / Claude 的对话页面使用。')
        return
      }
      var result = await ensureInject(tab.id)
      if (!result) {
        setStatus('error', '页面未返回提取结果，请刷新页面后重试。')
        return
      }
      if (!result.ok) {
        setStatus('error', result.error || '提取失败，请确认当前页面是对话页。')
        return
      }
      renderExtraction(result)
    } catch (err) {
      setStatus('error', '无法读取当前页面（' + (err && err.message ? err.message : '未知错误') + '）。请刷新页面或确认插件已获得当前标签页权限。')
    } finally {
      el.extractBtn.disabled = false
    }
  }

  function handleMask() {
    if (!state.rawDoc) return
    var result = redactor.maskUCAS(state.rawDoc)
    result.document.redaction_confirmed = true
    state.maskedDoc = result.document
    var stats = result.document.redaction_stats

    el.maskBtn.disabled = true
    el.maskBtn.textContent = '已完成打码'
    el.hitCount.textContent = '0'
    el.hitCount.className = 'stat-num'
    el.hitList.textContent = ''
    el.hitList.classList.add('hidden')
    el.copyBtn.disabled = false
    el.importBtn.disabled = false
    setStatus('ok', '打码完成：已替换密钥 ' + stats.secrets_masked + ' 处、隐私信息 ' + stats.pii_masked + ' 处。现在可复制 UCAS JSON 或打开导入页。')
  }

  async function copyText(text) {
    try {
      if (navigator.clipboard && navigator.clipboard.writeText) {
        await navigator.clipboard.writeText(text)
        return true
      }
    } catch (err) {
      // fall back below
    }
    try {
      var area = document.createElement('textarea')
      area.value = text
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      var ok = document.execCommand('copy')
      document.body.removeChild(area)
      return ok
    } catch (err) {
      return false
    }
  }

  function utf8ToBase64Url(text) {
    var bytes = new TextEncoder().encode(text)
    var binary = ''
    var chunk = 0x8000
    for (var i = 0; i < bytes.length; i += chunk) {
      binary += String.fromCharCode.apply(null, bytes.subarray(i, i + chunk))
    }
    return btoa(binary).replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '')
  }

  async function handleCopy() {
    if (!state.maskedDoc) return
    var json = JSON.stringify(state.maskedDoc, null, 2)
    var ok = await copyText(json)
    if (ok) {
      setStatus('ok', '已复制合法 UCAS v1.0 JSON（' + state.maskedDoc.nodes.length + ' 个对话节点），可直接粘贴导入。')
    } else {
      setStatus('error', '复制失败，请检查浏览器剪贴板权限后重试。')
    }
  }

  async function handleImport() {
    if (!state.maskedDoc) return
    var origin = await adapters.setSiteOrigin(el.originInput.value)
    state.origin = origin
    el.originInput.value = origin
    if (!/^https?:\/\//i.test(origin)) {
      setStatus('error', '主站地址需以 http:// 或 https:// 开头。')
      return
    }
    var json = JSON.stringify(state.maskedDoc)
    await copyText(json)
    var url = origin + '/import?from=extension'
    try {
      var encoded = utf8ToBase64Url(json)
      if (encoded.length <= 300000) {
        url += '#ucas=' + encoded
      }
    } catch (err) {
      // Keep clipboard-only fallback.
    }
    await chrome.tabs.create({ url: url })
    setStatus('ok', '已打开导入页并同时复制了 UCAS JSON；若页面未自动载入，直接粘贴即可。')
  }

  async function refreshAdapters(force) {
    el.refreshBtn.disabled = true
    try {
      var config = await adapters.loadAdapters({ force: force === true, origin: state.origin })
      setAdapterMeta(config)
      if (force) {
        setStatus(config.source === 'remote' ? 'ok' : 'warn',
          config.source === 'remote'
            ? '已从主站刷新适配器配置（有效期 24 小时）。'
            : '未能连接主站拉取最新配置，已回退到' + (config.source === 'builtin' ? '内置默认配置' : '本地缓存') + '。')
      }
    } finally {
      el.refreshBtn.disabled = false
    }
  }

  async function init() {
    state.origin = await adapters.getSiteOrigin()
    el.originInput.value = state.origin

    el.extractBtn.addEventListener('click', handleExtract)
    el.maskBtn.addEventListener('click', handleMask)
    el.copyBtn.addEventListener('click', handleCopy)
    el.importBtn.addEventListener('click', handleImport)
    el.saveOriginBtn.addEventListener('click', async function () {
      state.origin = await adapters.setSiteOrigin(el.originInput.value)
      el.originInput.value = state.origin
      setStatus('ok', '已保存主站地址：' + state.origin)
      await refreshAdapters(true)
    })
    el.refreshBtn.addEventListener('click', function () {
      refreshAdapters(true)
    })

    await refreshAdapters(false)
  }

  init()
})()
