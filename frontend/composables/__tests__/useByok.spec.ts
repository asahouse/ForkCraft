import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import {
  BYOK_PRESETS,
  BYOK_STORAGE_KEY,
  buildByokHeader,
  clearByokConfig,
  decodeBase64Utf8,
  decodeByokHeader,
  encodeBase64Utf8,
  loadByokConfig,
  maskApiKey,
  saveByokConfig,
  useByok,
  validateBaseUrl
} from '../useByok'

// Synthetic keys are assembled via concatenation so secret scanners never flag fixtures.
const FAKE_KEY = ['sk', 'byok', 'fixture', '9f8e7d6c5b4a'].join('-')
const FAKE_KEY_UNICODE = ['密钥', 'test', 'a1b2c3'].join('-')

function createStorageMock(): Storage & { dump: () => Record<string, string> } {
  const store = new Map<string, string>()
  return {
    getItem: (key: string) => (store.has(key) ? store.get(key) ?? null : null),
    setItem: (key: string, value: string) => {
      store.set(key, String(value))
    },
    removeItem: (key: string) => {
      store.delete(key)
    },
    clear: () => {
      store.clear()
    },
    key: (index: number) => Array.from(store.keys())[index] ?? null,
    get length() {
      return store.size
    },
    dump: () => Object.fromEntries(store.entries())
  }
}

let storage: ReturnType<typeof createStorageMock>

beforeEach(() => {
  storage = createStorageMock()
  vi.stubGlobal('localStorage', storage)
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

describe('useByok — presets', () => {
  it('provides 4 Chinese model provider presets with https base urls', () => {
    expect(BYOK_PRESETS).toHaveLength(4)
    expect(BYOK_PRESETS.map((p) => p.id)).toEqual([
      'siliconflow',
      'aliyun_bailian',
      'volcengine',
      'deepseek'
    ])
    for (const preset of BYOK_PRESETS) {
      expect(preset.base_url.startsWith('https://')).toBe(true)
      expect(validateBaseUrl(preset.base_url).ok).toBe(true)
      expect(preset.default_model.length).toBeGreaterThan(0)
    }
  })

  it('exposes load/save/clear/buildByokHeader through useByok()', () => {
    const api = useByok()
    expect(typeof api.load).toBe('function')
    expect(typeof api.save).toBe('function')
    expect(typeof api.clear).toBe('function')
    expect(typeof api.buildByokHeader).toBe('function')
    expect(api.storageKey).toBe(BYOK_STORAGE_KEY)
    expect(api.presets).toBe(BYOK_PRESETS)
  })
})

describe('validateBaseUrl — strict allowlist', () => {
  it('accepts https urls and local dev http origins', () => {
    const httpsResult = validateBaseUrl('https://api.siliconflow.cn/v1/')
    expect(httpsResult.ok).toBe(true)
    expect(httpsResult.normalized).toBe('https://api.siliconflow.cn/v1')

    expect(validateBaseUrl('https://dashscope.aliyuncs.com/compatible-mode/v1').ok).toBe(true)
    expect(validateBaseUrl('  https://api.deepseek.com/v1  ').ok).toBe(true)
    expect(validateBaseUrl('https://ark.cn-beijing.volces.com/api/v3').ok).toBe(true)

    const localhost = validateBaseUrl('http://localhost:11434/v1')
    expect(localhost.ok).toBe(true)
    expect(localhost.normalized).toBe('http://localhost:11434/v1')

    expect(validateBaseUrl('http://127.0.0.1:8000/v1').ok).toBe(true)
    expect(validateBaseUrl('http://sandbox.localhost:8080/v1').ok).toBe(true)
  })

  it('blocks dangerous schemes, cross-protocol and malformed urls', () => {
    const blocked = [
      'javascript:alert(1)',
      'JAVASCRIPT:alert(document.cookie)',
      'data:text/html,<script>alert(1)</script>',
      'file:///etc/passwd',
      'vbscript:msgbox(1)',
      'blob:https://example.com/abc',
      'ftp://api.deepseek.com/v1',
      'http://api.deepseek.com/v1',
      'http://evil.localhost.attacker.com/v1',
      'http://sandbox.localhost.evil.com/v1',
      '//api.deepseek.com/v1',
      'api.deepseek.com/v1',
      'https://',
      '',
      '   ',
      123,
      null,
      undefined,
      {},
      ['https://api.deepseek.com/v1']
    ]
    for (const candidate of blocked) {
      const result = validateBaseUrl(candidate)
      expect(result.ok, `expected blocked: ${String(candidate)}`).toBe(false)
      expect(result.normalized).toBe('')
      expect(result.error.length).toBeGreaterThan(0)
    }
  })

  it('rejects CRLF header injection, control characters, spaces and embedded credentials', () => {
    const blocked = [
      'https://api.deepseek.com/v1\r\nX-Injected: 1',
      'https://api.deepseek.com/v1\n',
      'https://api.deepseek.com/v1\r',
      'https://api.deepseek.com/v1\u0000',
      'https://api.deepseek.com/v1\t',
      'https://api.deepseek.com/v1 evil',
      'https://api.deepseek.com/v1?x=1\r\n',
      'https://user:pass@api.deepseek.com/v1',
      'https://user@api.deepseek.com/v1'
    ]
    for (const candidate of blocked) {
      expect(validateBaseUrl(candidate).ok, `expected blocked: ${JSON.stringify(candidate)}`).toBe(
        false
      )
    }
  })
})

describe('localStorage persistence — load/save/clear', () => {
  it('saves to forkcraft_byok_v1 and loads back normalized config', () => {
    const saved = saveByokConfig({
      preset: 'siliconflow',
      base_url: 'https://api.siliconflow.cn/v1/',
      api_key: `  ${FAKE_KEY}  `,
      model_name: ' deepseek-ai/DeepSeek-V3 '
    })
    expect(saved.ok).toBe(true)
    expect(saved.config).toEqual({
      preset: 'siliconflow',
      base_url: 'https://api.siliconflow.cn/v1',
      api_key: FAKE_KEY,
      model_name: 'deepseek-ai/DeepSeek-V3'
    })
    expect(Object.keys(storage.dump())).toEqual([BYOK_STORAGE_KEY])

    const loaded = loadByokConfig()
    expect(loaded).toEqual(saved.config)

    const api = useByok()
    expect(api.load()).toEqual(saved.config)

    expect(clearByokConfig()).toBe(true)
    expect(loadByokConfig()).toBeNull()
    expect(storage.getItem(BYOK_STORAGE_KEY)).toBeNull()
  })

  it('refuses to save malicious base urls and leaves storage untouched', () => {
    const result = saveByokConfig({
      preset: 'custom',
      base_url: 'javascript:alert(1)',
      api_key: FAKE_KEY,
      model_name: 'm'
    })
    expect(result.ok).toBe(false)
    expect(storage.length).toBe(0)

    const crlf = saveByokConfig({
      preset: 'custom',
      base_url: 'https://api.deepseek.com/v1\r\nX-Evil: 1',
      api_key: FAKE_KEY,
      model_name: 'm'
    })
    expect(crlf.ok).toBe(false)
    expect(storage.length).toBe(0)
  })

  it('tolerates corrupted or tampered localStorage JSON without throwing', () => {
    const corrupted = [
      '{broken json',
      '',
      'null',
      '[]',
      '"just a string"',
      '{"base_url":123,"api_key":456,"model_name":789}',
      JSON.stringify({
        preset: 'siliconflow',
        base_url: 'javascript:alert(1)',
        api_key: FAKE_KEY,
        model_name: 'm'
      }),
      JSON.stringify({
        preset: 'siliconflow',
        base_url: 'https://api.deepseek.com/v1',
        api_key: '',
        model_name: 'm'
      }),
      JSON.stringify({
        preset: 'siliconflow',
        base_url: 'https://api.deepseek.com/v1',
        api_key: FAKE_KEY,
        model_name: ''
      }),
      JSON.stringify({
        preset: 'siliconflow',
        base_url: 'https://api.deepseek.com/v1',
        api_key: `bad\nkey`,
        model_name: 'm'
      })
    ]
    for (const raw of corrupted) {
      storage.setItem(BYOK_STORAGE_KEY, raw)
      expect(() => loadByokConfig()).not.toThrow()
      expect(loadByokConfig()).toBeNull()
    }
  })

  it('falls back to custom preset for unknown preset ids and reports storage failures safely', () => {
    storage.setItem(
      BYOK_STORAGE_KEY,
      JSON.stringify({
        preset: 'evil-preset',
        base_url: 'https://api.deepseek.com/v1',
        api_key: FAKE_KEY,
        model_name: 'deepseek-chat'
      })
    )
    const loaded = loadByokConfig()
    expect(loaded?.preset).toBe('custom')

    vi.stubGlobal('localStorage', {
      getItem: () => {
        throw new Error('storage denied')
      },
      setItem: () => {
        throw new Error('storage denied')
      },
      removeItem: () => {
        throw new Error('storage denied')
      }
    })
    expect(loadByokConfig()).toBeNull()
    expect(clearByokConfig()).toBe(false)
    const failedSave = saveByokConfig({
      base_url: 'https://api.deepseek.com/v1',
      api_key: FAKE_KEY,
      model_name: 'deepseek-chat',
      preset: 'deepseek'
    })
    expect(failedSave.ok).toBe(false)
    expect(failedSave.error).toContain('本地')
  })
})

describe('buildByokHeader — UTF-8 safe base64 roundtrip', () => {
  it('encodes slot map to base64 JSON and decodes back identically', () => {
    const slotMap = {
      slot_2: { base_url: 'https://api.deepseek.com/v1/', api_key: FAKE_KEY },
      slot_0: { base_url: 'https://api.siliconflow.cn/v1', api_key: `${FAKE_KEY}-0` }
    }
    const header = buildByokHeader(slotMap)
    expect(header.length).toBeGreaterThan(0)
    expect(/^[A-Za-z0-9+/]+=*$/.test(header)).toBe(true)

    const decodedText = decodeBase64Utf8(header)
    expect(decodedText).not.toBeNull()
    expect(JSON.parse(decodedText as string)).toEqual({
      slot_2: { base_url: 'https://api.deepseek.com/v1', api_key: FAKE_KEY },
      slot_0: { base_url: 'https://api.siliconflow.cn/v1', api_key: `${FAKE_KEY}-0` }
    })
    expect(decodeByokHeader(header)).toEqual({
      slot_2: { base_url: 'https://api.deepseek.com/v1', api_key: FAKE_KEY },
      slot_0: { base_url: 'https://api.siliconflow.cn/v1', api_key: `${FAKE_KEY}-0` }
    })
  })

  it('roundtrips non-ASCII utf-8 content without latin1 corruption', () => {
    const header = buildByokHeader({
      slot_1: { base_url: 'https://api.deepseek.com/v1', api_key: FAKE_KEY_UNICODE }
    })
    expect(header.length).toBeGreaterThan(0)
    expect(decodeBase64Utf8(header)).toContain(FAKE_KEY_UNICODE)
    expect(decodeByokHeader(header)?.slot_1.api_key).toBe(FAKE_KEY_UNICODE)

    const encoded = encodeBase64Utf8('{"a":"中文测试🚀"}')
    expect(decodeBase64Utf8(encoded)).toBe('{"a":"中文测试🚀"}')
    expect(decodeBase64Utf8('not-valid-@@@')).toBeNull()
  })

  it('drops invalid slots and returns empty string when nothing is valid', () => {
    const header = buildByokHeader({
      slot_0: { base_url: 'javascript:alert(1)', api_key: FAKE_KEY },
      slot_1: { base_url: 'https://api.deepseek.com/v1', api_key: `bad\nkey` },
      'bad slot': { base_url: 'https://api.deepseek.com/v1', api_key: FAKE_KEY },
      slot_2: { base_url: 'https://api.deepseek.com/v1', api_key: FAKE_KEY }
    })
    expect(decodeByokHeader(header)).toEqual({
      slot_2: { base_url: 'https://api.deepseek.com/v1', api_key: FAKE_KEY }
    })

    expect(
      buildByokHeader({
        slot_0: { base_url: 'data:text/html,evil', api_key: '' }
      })
    ).toBe('')
    expect(buildByokHeader(null)).toBe('')
    expect(buildByokHeader({})).toBe('')
  })

  it('masks saved keys for display without exposing the raw value', () => {
    const masked = maskApiKey(FAKE_KEY)
    expect(masked.endsWith(FAKE_KEY.slice(-4))).toBe(true)
    expect(masked).not.toContain(FAKE_KEY.slice(0, 8))
    expect(maskApiKey('')).toBe('')
  })
})

describe('zero plaintext logging', () => {
  it('never writes API keys to console across save/load/header/build error paths', () => {
    const spies = [
      vi.spyOn(console, 'log').mockImplementation(() => {}),
      vi.spyOn(console, 'info').mockImplementation(() => {}),
      vi.spyOn(console, 'warn').mockImplementation(() => {}),
      vi.spyOn(console, 'error').mockImplementation(() => {}),
      vi.spyOn(console, 'debug').mockImplementation(() => {}),
      vi.spyOn(console, 'table').mockImplementation(() => {})
    ]

    const ok = saveByokConfig({
      preset: 'siliconflow',
      base_url: 'https://api.siliconflow.cn/v1',
      api_key: FAKE_KEY,
      model_name: 'deepseek-ai/DeepSeek-V3'
    })
    expect(ok.ok).toBe(true)
    expect(loadByokConfig()?.api_key).toBe(FAKE_KEY)
    const header = buildByokHeader({
      slot_0: { base_url: 'https://api.siliconflow.cn/v1', api_key: FAKE_KEY }
    })
    expect(decodeByokHeader(header)?.slot_0.api_key).toBe(FAKE_KEY)

    const badBase = saveByokConfig({
      preset: 'custom',
      base_url: 'javascript:alert(1)',
      api_key: FAKE_KEY,
      model_name: 'm'
    })
    expect(badBase.ok).toBe(false)
    expect(String(badBase.error || '')).not.toContain(FAKE_KEY)

    for (const spy of spies) {
      expect(spy).not.toHaveBeenCalled()
      const args = spy.mock.calls.flat()
      expect(JSON.stringify(args)).not.toContain(FAKE_KEY)
    }
    clearByokConfig()
  })
})
