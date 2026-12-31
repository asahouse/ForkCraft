(function (root) {
  'use strict'

  var CACHE_KEY = 'fc_extension_adapters_v1'
  var ORIGIN_KEY = 'fc_site_origin'
  var DEFAULT_ORIGIN = 'https://forkcraft.cn'
  var CACHE_TTL_MS = 24 * 60 * 60 * 1000

  var DEFAULT_ADAPTERS = [
    {
      platform: 'deepseek',
      label: 'DeepSeek',
      domains: ['chat.deepseek.com'],
      default_model: 'deepseek-r1',
      selectors: {
        turn: ".ds-message, [class*='ds-message'], [data-message-author-role]",
        user_turn: ".ds-message--user, [class*='message--user'], [data-message-author-role='user']",
        assistant_turn: ".ds-message--assistant, [class*='message--assistant'], [data-message-author-role='assistant']",
        content: ".ds-markdown, .ds-message-markdown, [class*='markdown']",
        code_block: 'pre code',
        code_language: "pre code[class*='language-'], [class*='code-info'] [class*='language']",
        title: 'title'
      }
    },
    {
      platform: 'doubao',
      label: '豆包',
      domains: ['www.doubao.com', 'doubao.com'],
      default_model: 'doubao-1-5-pro-32k',
      selectors: {
        turn: "[data-testid='send_message'], [data-testid='receive_message'], [class*='message-item']",
        user_turn: "[data-testid='send_message'], [class*='message-item'][class*='user']",
        assistant_turn: "[data-testid='receive_message'], [class*='message-item'][class*='assistant']",
        content: "[data-testid='message_text_content'], .flow-markdown-body, [class*='markdown']",
        code_block: 'pre code',
        code_language: "pre code[class*='language-'], [class*='code-header'] [class*='language']",
        title: 'title'
      }
    },
    {
      platform: 'kimi',
      label: 'Kimi',
      domains: ['kimi.moonshot.cn', 'www.kimi.com', 'kimi.com'],
      default_model: 'kimi-k2',
      selectors: {
        turn: ".chat-content-item, [class*='chat-item'], [class*='message-item']",
        user_turn: ".chat-content-item-user, [class*='chat-item'][class*='user'], [class*='message-item'][class*='user']",
        assistant_turn: ".chat-content-item-assistant, [class*='chat-item'][class*='assistant'], [class*='message-item'][class*='assistant']",
        content: ".markdown, [class*='markdown-container'], [class*='segment-content']",
        code_block: 'pre code',
        code_language: "pre code[class*='language-'], [class*='code-block'] [class*='language']",
        title: 'title'
      }
    },
    {
      platform: 'qwen',
      label: '通义千问',
      domains: ['chat.qwen.ai', 'tongyi.aliyun.com', 'www.tongyi.com'],
      default_model: 'qwen-max',
      selectors: {
        turn: "[class*='message-item'], [class*='chat-message'], [data-role]",
        user_turn: "[data-role='user'], [class*='message-item'][class*='user']",
        assistant_turn: "[data-role='assistant'], [class*='message-item'][class*='assistant'], [class*='message-item'][class*='bot']",
        content: "[class*='markdown'], [class*='response-content'], [class*='message-content']",
        code_block: 'pre code',
        code_language: "pre code[class*='language-'], [class*='code-block'] [class*='language']",
        title: 'title'
      }
    },
    {
      platform: 'chatgpt',
      label: 'ChatGPT',
      domains: ['chatgpt.com', 'chat.openai.com'],
      default_model: 'gpt-4o',
      selectors: {
        turn: '[data-message-author-role]',
        user_turn: "[data-message-author-role='user']",
        assistant_turn: "[data-message-author-role='assistant']",
        content: '.markdown, .whitespace-pre-wrap',
        code_block: 'pre code',
        code_language: "pre code[class*='language-'], [class*='code-block'] [class*='language']",
        title: 'title'
      }
    },
    {
      platform: 'claude',
      label: 'Claude',
      domains: ['claude.ai'],
      default_model: 'claude-sonnet-4',
      selectors: {
        turn: "[data-testid='user-message'], [data-testid='assistant-message'], .font-claude-message",
        user_turn: "[data-testid='user-message']",
        assistant_turn: "[data-testid='assistant-message'], .font-claude-message",
        content: ".font-claude-message, [data-testid='user-message'], [class*='markdown']",
        code_block: 'pre code',
        code_language: "pre code[class*='language-'], [class*='code-block'] [class*='language']",
        title: 'title'
      }
    }
  ]

  function clone(value) {
    return JSON.parse(JSON.stringify(value))
  }

  function storageGet(keys) {
    if (typeof chrome !== 'undefined' && chrome.storage && chrome.storage.local) {
      return new Promise(function (resolve) {
        try {
          chrome.storage.local.get(keys, function (result) {
            resolve(result || {})
          })
        } catch (err) {
          resolve({})
        }
      })
    }
    return Promise.resolve({})
  }

  function storageSet(values) {
    if (typeof chrome !== 'undefined' && chrome.storage && chrome.storage.local) {
      return new Promise(function (resolve) {
        try {
          chrome.storage.local.set(values, function () {
            resolve()
          })
        } catch (err) {
          resolve()
        }
      })
    }
    return Promise.resolve()
  }

  function isValidPayload(payload) {
    return Boolean(
      payload &&
        payload.data &&
        Array.isArray(payload.data.platforms) &&
        payload.data.platforms.length > 0 &&
        payload.data.platforms.every(function (item) {
          return (
            item &&
            typeof item.platform === 'string' &&
            Array.isArray(item.domains) &&
            item.selectors &&
            typeof item.selectors.turn === 'string' &&
            typeof item.selectors.content === 'string'
          )
        })
    )
  }

  async function getSiteOrigin() {
    var data = await storageGet([ORIGIN_KEY])
    var value = data && typeof data[ORIGIN_KEY] === 'string' ? data[ORIGIN_KEY].trim() : ''
    return (value || DEFAULT_ORIGIN).replace(/\/+$/, '')
  }

  async function setSiteOrigin(origin) {
    var normalized = String(origin || '').trim().replace(/\/+$/, '') || DEFAULT_ORIGIN
    var entry = {}
    entry[ORIGIN_KEY] = normalized
    await storageSet(entry)
    return normalized
  }

  function isFresh(cache) {
    if (!cache || !cache.fetched_at) return false
    var fetchedAt = Date.parse(cache.fetched_at)
    if (!Number.isFinite(fetchedAt)) return false
    return Date.now() - fetchedAt < CACHE_TTL_MS
  }

  function readCache() {
    return storageGet([CACHE_KEY]).then(function (data) {
      return data && data[CACHE_KEY] ? data[CACHE_KEY] : null
    })
  }

  function writeCache(config) {
    var entry = {}
    entry[CACHE_KEY] = {
      schema_version: config.schema_version || '1.0',
      updated_at: config.updated_at || '',
      fetched_at: new Date().toISOString(),
      platforms: config.platforms
    }
    return storageSet(entry)
  }

  function defaultConfig() {
    return {
      schema_version: '1.0',
      updated_at: '',
      platforms: clone(DEFAULT_ADAPTERS),
      source: 'builtin'
    }
  }

  /**
   * Loads adapter configs with a 24-hour chrome.storage cache.
   * Network fetch is best-effort (no host permissions requested); failures
   * gracefully fall back to stale cache or built-in defaults.
   */
  async function loadAdapters(options) {
    var opts = options || {}
    var force = opts.force === true
    var cached = await readCache()

    if (!force && cached && isFresh(cached)) {
      return {
        schema_version: cached.schema_version || '1.0',
        updated_at: cached.updated_at || '',
        platforms: cached.platforms,
        source: 'cache',
        fetched_at: cached.fetched_at
      }
    }

    var origin = opts.origin || (await getSiteOrigin())
    var fetchImpl = opts.fetchImpl || (typeof fetch === 'function' ? fetch : null)
    if (fetchImpl) {
      var controller = typeof AbortController === 'function' ? new AbortController() : null
      var timer = controller ? setTimeout(function () { controller.abort() }, 5000) : null
      try {
        var response = await fetchImpl(origin + '/api/v1/public/extension/adapters', {
          method: 'GET',
          cache: 'no-store',
          signal: controller ? controller.signal : undefined
        })
        if (response && response.ok) {
          var payload = await response.json()
          if (isValidPayload(payload)) {
            var config = {
              schema_version: payload.data.schema_version || '1.0',
              updated_at: payload.data.updated_at || '',
              platforms: payload.data.platforms
            }
            await writeCache(config)
            return {
              schema_version: config.schema_version,
              updated_at: config.updated_at,
              platforms: config.platforms,
              source: 'remote'
            }
          }
        }
      } catch (err) {
        // Network unavailable or CORS blocked: fall through to stale cache/defaults.
      } finally {
        if (timer) clearTimeout(timer)
      }
    }

    if (cached && Array.isArray(cached.platforms) && cached.platforms.length > 0) {
      return {
        schema_version: cached.schema_version || '1.0',
        updated_at: cached.updated_at || '',
        platforms: cached.platforms,
        source: 'stale-cache',
        fetched_at: cached.fetched_at
      }
    }
    return defaultConfig()
  }

  function hostMatches(hostname, domains) {
    var host = String(hostname || '').toLowerCase()
    if (!host || !Array.isArray(domains)) return false
    return domains.some(function (domain) {
      var d = String(domain || '').toLowerCase().replace(/^\*\./, '')
      if (!d) return false
      return host === d || host.endsWith('.' + d)
    })
  }

  function findAdapterForHost(hostname, platforms) {
    var list = Array.isArray(platforms) ? platforms : DEFAULT_ADAPTERS
    for (var i = 0; i < list.length; i += 1) {
      if (hostMatches(hostname, list[i].domains)) return list[i]
    }
    return null
  }

  async function resolveForCurrentPage(hostname) {
    var config = await loadAdapters()
    var host = hostname || (typeof location !== 'undefined' ? location.hostname : '')
    var adapter = findAdapterForHost(host, config.platforms)
    return { adapter: adapter, config: config }
  }

  var api = {
    CACHE_KEY: CACHE_KEY,
    ORIGIN_KEY: ORIGIN_KEY,
    DEFAULT_ORIGIN: DEFAULT_ORIGIN,
    CACHE_TTL_MS: CACHE_TTL_MS,
    DEFAULT_ADAPTERS: DEFAULT_ADAPTERS,
    defaultConfig: defaultConfig,
    loadAdapters: loadAdapters,
    findAdapterForHost: findAdapterForHost,
    hostMatches: hostMatches,
    resolveForCurrentPage: resolveForCurrentPage,
    getSiteOrigin: getSiteOrigin,
    setSiteOrigin: setSiteOrigin
  }

  if (root) root.FCExtAdapters = api
  if (typeof module !== 'undefined' && module.exports) module.exports = api
})(typeof globalThis !== 'undefined' ? globalThis : this)
