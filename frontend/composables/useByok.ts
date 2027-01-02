// BYOK（用户自备模型密钥）本地配置工具。
// 安全铁律：Key 仅存于当前浏览器 localStorage，绝不写入日志/控制台/错误消息，仅通过请求头瞬态发送给后端。
// 模块职责：BYOK 预置供应商、配置校验与 localStorage 读写、X-BYOK-Config 请求头的 Base64 编解码（纯工具函数，无 Vue 响应式状态）。
// 渲染模式：通用代码，但存储访问仅在浏览器可用；SSR 下 getStorage 返回 null，调用方拿到空配置而非崩溃。
// 关键数据流：设置页 save → localStorage → 回放前 load → buildByokHeader(slotMap) 生成瞬态请求头 → Go 转发上游后即丢弃（不落库、不打日志）。
// 安全边界：Key 永不出现在 URL/query、日志或错误文案；界面展示一律 maskApiKey 只留末 4 位；请求头值经 Base64 编码规避非 ASCII 与头注入。

// ==================== 1. 存储键与预置供应商 ====================
export const BYOK_STORAGE_KEY = 'forkcraft_byok_v1'

export type ByokPresetId = 'siliconflow' | 'aliyun_bailian' | 'volcengine' | 'deepseek' | 'custom'

export interface ByokPreset {
  id: Exclude<ByokPresetId, 'custom'>
  name: string
  short_name: string
  base_url: string
  default_model: string
}

export const BYOK_PRESETS: readonly ByokPreset[] = [
  {
    id: 'siliconflow',
    name: '硅基流动 (SiliconFlow)',
    short_name: '硅基流动',
    base_url: 'https://api.siliconflow.cn/v1',
    default_model: 'deepseek-ai/DeepSeek-V3'
  },
  {
    id: 'aliyun_bailian',
    name: '阿里云百炼 (DashScope)',
    short_name: '阿里云百炼',
    base_url: 'https://dashscope.aliyuncs.com/compatible-mode/v1',
    default_model: 'qwen-max'
  },
  {
    id: 'volcengine',
    name: '火山方舟 (Volcengine)',
    short_name: '火山方舟',
    base_url: 'https://ark.cn-beijing.volces.com/api/v3',
    default_model: 'doubao-1-5-pro-32k-250115'
  },
  {
    id: 'deepseek',
    name: 'DeepSeek 官方',
    short_name: 'DeepSeek 官方',
    base_url: 'https://api.deepseek.com/v1',
    default_model: 'deepseek-chat'
  }
]

export interface ByokConfig {
  preset: ByokPresetId
  base_url: string
  api_key: string
  model_name: string
}

export interface ByokSlotCredential {
  base_url: string
  api_key: string
}

export interface BaseUrlValidation {
  ok: boolean
  normalized: string
  error: string
}

export interface ByokSaveResult {
  ok: boolean
  config?: ByokConfig
  error?: string
}

// ==================== 2. 输入校验（URL / Key / 模型名） ====================
// 长度上限与控制字符拒绝是为了防请求头注入（CRLF）与超长载荷；slot_id 白名单与后端约定保持一致。
const CONTROL_CHARS = /[\u0000-\u001F\u007F]/
const ANY_WHITESPACE = /\s/
const SLOT_ID_PATTERN = /^[A-Za-z0-9_-]{1,64}$/
const VALID_PRESET_IDS: readonly ByokPresetId[] = [
  'siliconflow',
  'aliyun_bailian',
  'volcengine',
  'deepseek',
  'custom'
]
const MAX_BASE_URL_LENGTH = 2048
const MAX_API_KEY_LENGTH = 512
const MAX_MODEL_NAME_LENGTH = 128

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isLocalDevHost(hostname: string): boolean {
  return hostname === 'localhost' || hostname.endsWith('.localhost') || hostname === '127.0.0.1'
}

/**
 * 严格校验 BYOK Base URL：
 * - 仅允许 https://；本地开发允许 http://localhost / http://127.0.0.1 / *.localhost
 * - 拒绝 javascript: / data: / file: 等危险协议、CRLF 与控制字符、内嵌用户名密码
 */
export function validateBaseUrl(raw: unknown): BaseUrlValidation {
  const fail = (error: string): BaseUrlValidation => ({ ok: false, normalized: '', error })

  if (typeof raw !== 'string') return fail('请输入 API 地址')
  if (raw.length === 0) return fail('请输入 API 地址')
  if (raw.length > MAX_BASE_URL_LENGTH) return fail('API 地址过长，请检查后重试')
  if (CONTROL_CHARS.test(raw)) return fail('API 地址不能包含换行或其他控制字符，请重新粘贴')

  const trimmed = raw.trim()
  if (!trimmed) return fail('请输入 API 地址')
  if (ANY_WHITESPACE.test(trimmed)) return fail('API 地址不能包含空格')

  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return fail('API 地址格式不正确，请填写完整地址（例如 https://api.siliconflow.cn/v1）')
  }

  if (parsed.username || parsed.password) {
    return fail('API 地址不能包含用户名或密码')
  }

  const protocol = parsed.protocol.toLowerCase()
  const hostname = parsed.hostname.toLowerCase()
  if (!hostname) return fail('API 地址格式不正确')

  if (protocol === 'https:') {
    // allowed
  } else if (protocol === 'http:' && isLocalDevHost(hostname)) {
    // local development only
  } else {
    return fail('仅支持以 https:// 开头的 API 地址（本地调试可使用 localhost）')
  }

  // 去掉路径尾部斜杠并整体重建 URL，保证后端拿到统一形态的 base_url，拼接上游路径时不会出现双斜杠。
  const normalizedPath = parsed.pathname.replace(/\/+$/, '')
  const normalized = `${parsed.protocol}//${parsed.host}${normalizedPath}${parsed.search}`
  return { ok: true, normalized, error: '' }
}

export function isValidApiKey(raw: unknown): raw is string {
  if (typeof raw !== 'string') return false
  if (raw.length === 0 || raw.length > MAX_API_KEY_LENGTH) return false
  if (CONTROL_CHARS.test(raw)) return false
  const trimmed = raw.trim()
  if (trimmed.length === 0) return false
  if (ANY_WHITESPACE.test(trimmed)) return false
  return true
}

function normalizeModelName(raw: unknown): string {
  if (typeof raw !== 'string') return ''
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > MAX_MODEL_NAME_LENGTH) return ''
  if (CONTROL_CHARS.test(trimmed)) return ''
  return trimmed
}

function normalizePreset(raw: unknown): ByokPresetId {
  if (typeof raw === 'string' && (VALID_PRESET_IDS as readonly string[]).includes(raw)) {
    return raw as ByokPresetId
  }
  return 'custom'
}

export function getByokPreset(id: string): ByokPreset | undefined {
  return BYOK_PRESETS.find((preset) => preset.id === id)
}

// ==================== 3. localStorage 读写 ====================
// 双层回退加 try/catch：隐私模式或禁用存储的浏览器访问 window.localStorage 会直接抛异常，必须静默降级为“无法本地保存”。
function getStorage(): Storage | null {
  try {
    if (typeof window !== 'undefined' && window.localStorage) {
      return window.localStorage
    }
  } catch {
    // access denied (e.g. privacy mode)
  }
  try {
    const candidate = (globalThis as { localStorage?: Storage }).localStorage
    if (candidate) return candidate
  } catch {
    // ignore
  }
  return null
}

// 读取时全量重新校验：localStorage 可能被手工篡改或残留旧版本格式，任一字段非法即整体视为未配置，绝不带脏数据发请求。
export function loadByokConfig(): ByokConfig | null {
  const storage = getStorage()
  if (!storage) return null
  try {
    const raw = storage.getItem(BYOK_STORAGE_KEY)
    if (!raw || typeof raw !== 'string') return null
    const parsed: unknown = JSON.parse(raw)
    if (!isRecord(parsed)) return null

    const baseResult = validateBaseUrl(parsed.base_url)
    if (!baseResult.ok) return null
    if (!isValidApiKey(parsed.api_key)) return null
    const modelName = normalizeModelName(parsed.model_name)
    if (!modelName) return null

    return {
      preset: normalizePreset(parsed.preset),
      base_url: baseResult.normalized,
      api_key: parsed.api_key.trim(),
      model_name: modelName
    }
  } catch {
    return null
  }
}

export function saveByokConfig(input: unknown): ByokSaveResult {
  if (!isRecord(input)) {
    return { ok: false, error: '提交的配置格式不正确' }
  }

  const baseResult = validateBaseUrl(input.base_url)
  if (!baseResult.ok) {
    return { ok: false, error: baseResult.error }
  }

  if (typeof input.api_key !== 'string' || input.api_key.trim().length === 0) {
    return { ok: false, error: '请输入 API Key' }
  }
  if (!isValidApiKey(input.api_key)) {
    return { ok: false, error: 'API Key 格式不正确，请检查是否包含空格或换行' }
  }

  const modelName = normalizeModelName(input.model_name)
  if (!modelName) {
    return { ok: false, error: '请输入有效的模型名称' }
  }

  const config: ByokConfig = {
    preset: normalizePreset(input.preset),
    base_url: baseResult.normalized,
    api_key: input.api_key.trim(),
    model_name: modelName
  }

  const storage = getStorage()
  if (!storage) {
    return { ok: false, error: '当前浏览器无法使用本地保存，请检查隐私模式设置' }
  }

  try {
    storage.setItem(BYOK_STORAGE_KEY, JSON.stringify(config))
  } catch {
    return { ok: false, error: '保存失败：当前浏览器本地存储不可用或空间不足' }
  }

  return { ok: true, config }
}

export function clearByokConfig(): boolean {
  const storage = getStorage()
  if (!storage) return false
  try {
    storage.removeItem(BYOK_STORAGE_KEY)
    return true
  } catch {
    return false
  }
}

// ==================== 4. 请求头 Base64 编解码与掩码展示 ====================
// btoa 只接受 Latin1 字符：先用 TextEncoder 转 UTF-8 字节流，再分块转 binary 字符串，避免一次性展开大数组导致调用栈溢出。
export function encodeBase64Utf8(value: string): string {
  const bytes = new TextEncoder().encode(value)
  let binary = ''
  const chunkSize = 0x8000
  for (let i = 0; i < bytes.length; i += chunkSize) {
    const chunk = bytes.subarray(i, i + chunkSize)
    let part = ''
    for (let j = 0; j < chunk.length; j += 1) {
      part += String.fromCharCode(chunk[j])
    }
    binary += part
  }
  return btoa(binary)
}

export function decodeBase64Utf8(encoded: string): string | null {
  if (typeof encoded !== 'string' || encoded.length === 0) return null
  try {
    const binary = atob(encoded)
    const bytes = new Uint8Array(binary.length)
    for (let i = 0; i < binary.length; i += 1) {
      bytes[i] = binary.charCodeAt(i)
    }
    return new TextDecoder('utf-8', { fatal: true }).decode(bytes)
  } catch {
    return null
  }
}

/**
 * 生成 X-BYOK-Config 请求头值：UTF-8 安全 Base64({"slot_2":{"base_url":"...","api_key":"..."}})。
 * 任何非法 base_url / 空 Key / 含控制字符的条目都会被丢弃；无有效条目时返回空字符串。
 */
export function buildByokHeader(slotMap: Record<string, ByokSlotCredential> | null | undefined): string {
  if (!slotMap || typeof slotMap !== 'object' || Array.isArray(slotMap)) return ''

  const clean: Record<string, ByokSlotCredential> = {}
  let count = 0
  // 非法条目静默丢弃而非整体报错：单个槽位配置坏了不应阻塞其他槽位的 BYOK 回放。
  for (const [slotId, credential] of Object.entries(slotMap)) {
    if (!SLOT_ID_PATTERN.test(slotId)) continue
    if (!isRecord(credential)) continue
    const baseResult = validateBaseUrl(credential.base_url)
    if (!baseResult.ok) continue
    if (!isValidApiKey(credential.api_key)) continue
    clean[slotId] = { base_url: baseResult.normalized, api_key: credential.api_key.trim() }
    count += 1
  }
  if (count === 0) return ''

  try {
    return encodeBase64Utf8(JSON.stringify(clean))
  } catch {
    return ''
  }
}

// 解码侧同样走全套白名单校验：防御被篡改的头内容回显或测试构造的脏数据，与编码侧对称。
export function decodeByokHeader(header: string): Record<string, ByokSlotCredential> | null {
  const text = decodeBase64Utf8(header)
  if (text === null) return null
  try {
    const parsed: unknown = JSON.parse(text)
    if (!isRecord(parsed)) return null
    const clean: Record<string, ByokSlotCredential> = {}
    for (const [slotId, credential] of Object.entries(parsed)) {
      if (!SLOT_ID_PATTERN.test(slotId) || !isRecord(credential)) continue
      const baseResult = validateBaseUrl(credential.base_url)
      if (!baseResult.ok || !isValidApiKey(credential.api_key)) continue
      clean[slotId] = { base_url: baseResult.normalized, api_key: credential.api_key.trim() }
    }
    return clean
  } catch {
    return null
  }
}

export function maskApiKey(key: string): string {
  if (typeof key !== 'string') return ''
  const trimmed = key.trim()
  if (!trimmed) return ''
  if (trimmed.length <= 4) return '••••'
  return `••••${trimmed.slice(-4)}`
}

export function useByok() {
  return {
    storageKey: BYOK_STORAGE_KEY,
    presets: BYOK_PRESETS,
    validateBaseUrl,
    isValidApiKey,
    getPreset: getByokPreset,
    load: loadByokConfig,
    save: saveByokConfig,
    clear: clearByokConfig,
    buildByokHeader,
    decodeByokHeader,
    maskApiKey
  }
}
