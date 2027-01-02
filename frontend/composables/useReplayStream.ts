// SPEC-05：POST SSE 复用流消费器。
// 使用 fetch + ReadableStream + AbortController（严禁原生 EventSource，因其不支持 POST Body 与自定义 BYOK Header）。
// 模块职责：多模型并发对比的 SSE 消费器 —— POST 发起回放、增量帧解析、事件严格校验、分类回调与中止控制。
// 渲染模式：SPA 专用（/studio/** 关闭 SSR）；模块顶层无 DOM 访问，但 streamReplay 只应在浏览器中调用。
// 关键数据流：fetch POST → Go 将多路上游输出扇入后顺序写帧 → SSEFrameParser 组帧 → parseReplayEvent 白名单校验 → dispatch 回调驱动各槽位 UI。
// 状态机：start(isStreaming=true) → completed / aborted / unauthorized / insufficient_credits / rate_limited / error → finally 复位 isStreaming；同一实例拒绝并发 start。
// 安全边界：BYOK 仅经 X-BYOK-Config 头瞬态发送（拒绝含 CR/LF 的值防头注入）；产物 sandbox_url 必须与配置沙盒域 origin 完全一致才被接受，沙盒 iframe 不授予同源权限。
import { ref } from 'vue'

// ==================== 1. 事件契约与类型定义 ====================
export const REPLAY_EVENT_TYPES = [
  'run_start',
  'reasoning_delta',
  'content_delta',
  'artifact_extracted',
  'run_metrics',
  'run_error',
  'all_done'
] as const

export type ReplayEventType = (typeof REPLAY_EVENT_TYPES)[number]

export interface ReplayRunStart {
  user_node_id: string
  slots: string[]
}

export interface ReplayDelta {
  slot_id: string
  delta: string
}

export interface ReplayArtifact {
  slot_id: string
  artifact_id: string
  artifact_type: string
  sandbox_url: string
}

export interface ReplayMetrics {
  slot_id: string
  assistant_node_id: string
  token_in: number
  token_out: number
  ttft_ms: number
  latency_ms: number
  cost_credits: number
  est_cost_cny: number
  model_filing_no: string
}

export interface ReplaySlotError {
  slot_id: string
  code: string
  message: string
}

export interface ReplayAllDone {
  balance_after: number
  completed_slots: string[]
  failed_slots: string[]
}

export type ReplayEvent =
  | { type: 'run_start'; data: ReplayRunStart }
  | { type: 'reasoning_delta'; data: ReplayDelta }
  | { type: 'content_delta'; data: ReplayDelta }
  | { type: 'artifact_extracted'; data: ReplayArtifact }
  | { type: 'run_metrics'; data: ReplayMetrics }
  | { type: 'run_error'; data: ReplaySlotError }
  | { type: 'all_done'; data: ReplayAllDone }

export interface ReplayTarget {
  slot_id: string
  provider: string
  model_name: string
}

export interface ReplayRequestBody {
  parent_node_id: string
  pruned_node_ids: string[]
  branch_label: string
  user_prompt: string
  billing_mode: 'credits' | 'byok'
  targets: ReplayTarget[]
}

export interface ReplayStreamCallbacks {
  onEvent?: (event: ReplayEvent) => void
  onRunStart?: (data: ReplayRunStart) => void
  onReasoningDelta?: (data: ReplayDelta) => void
  onContentDelta?: (data: ReplayDelta) => void
  onArtifact?: (data: ReplayArtifact) => void
  onMetrics?: (data: ReplayMetrics) => void
  onSlotError?: (data: ReplaySlotError) => void
  onAllDone?: (data: ReplayAllDone) => void
  onUnauthorized?: () => void
  onInsufficientCredits?: (message: string) => void
  onRateLimited?: () => void
  onHttpError?: (status: number, code: number | null, message: string) => void
  onNetworkError?: (error: unknown) => void
  onAbort?: () => void
  onFinish?: () => void
}

export type ReplayStreamStatus =
  | 'completed'
  | 'aborted'
  | 'unauthorized'
  | 'insufficient_credits'
  | 'rate_limited'
  | 'error'

export interface ReplayStreamResult {
  status: ReplayStreamStatus
  httpStatus: number | null
  errorCode: number | null
  errorMessage: string
  events: ReplayEvent[]
  aborted: boolean
}

export interface RawSSEFrame {
  event: string
  data: string
}

export interface ReplayStreamOptions {
  apiBase?: string
  sandboxOrigin?: string
  byokHeader?: string
  callbacks?: ReplayStreamCallbacks
  signal?: AbortSignal
  fetchImpl?: typeof fetch
}

// ==================== 2. 字段校验器与沙盒 URL 白名单 ====================
function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isFiniteNonNegativeNumber(value: unknown): value is number {
  return typeof value === 'number' && Number.isFinite(value) && value >= 0
}

function isSafeSlotId(value: unknown): value is string {
  return typeof value === 'string' && /^[A-Za-z0-9_-]{1,64}$/.test(value)
}

function isBoundedString(value: unknown, maxLength: number, allowEmpty = false): value is string {
  if (typeof value !== 'string') return false
  if (!allowEmpty && value.length === 0) return false
  return value.length <= maxLength
}

function isStringArray(value: unknown, maxItems = 32, maxItemLength = 128): value is string[] {
  if (!Array.isArray(value) || value.length > maxItems) return false
  return value.every((item) => typeof item === 'string' && item.length <= maxItemLength)
}

const CONTROL_CHARS = /[\u0000-\u001F\u007F]/

function isLocalDevHost(hostname: string): boolean {
  return hostname === 'localhost' || hostname.endsWith('.localhost') || hostname === '127.0.0.1'
}

export function normalizeSandboxOrigin(raw: unknown): string | null {
  if (typeof raw !== 'string') return null
  const trimmed = raw.trim()
  if (!trimmed || trimmed.length > 512) return null
  if (CONTROL_CHARS.test(trimmed) || /\s/.test(trimmed)) return null
  let parsed: URL
  try {
    parsed = new URL(trimmed)
  } catch {
    return null
  }
  if (parsed.username || parsed.password) return null
  const protocol = parsed.protocol.toLowerCase()
  const hostname = parsed.hostname.toLowerCase()
  const protocolAllowed =
    protocol === 'https:' || (protocol === 'http:' && isLocalDevHost(hostname))
  if (!protocolAllowed) return null
  return parsed.origin
}

/**
 * 沙盒 URL 白名单校验：origin 必须与配置的 sandboxOrigin 完全一致，
 * 协议仅允许 https:（本地开发允许 http://localhost / 127.0.0.1 / *.localhost）。
 */
export function validateSandboxUrl(raw: unknown, sandboxOrigin: string): boolean {
  if (typeof raw !== 'string' || typeof sandboxOrigin !== 'string') return false
  if (!raw || raw.length > 2048) return false
  if (CONTROL_CHARS.test(raw) || /\s/.test(raw)) return false
  const expectedOrigin = normalizeSandboxOrigin(sandboxOrigin)
  if (!expectedOrigin) return false

  let parsed: URL
  try {
    parsed = new URL(raw)
  } catch {
    return false
  }
  if (parsed.username || parsed.password) return false
  const protocol = parsed.protocol.toLowerCase()
  const hostname = parsed.hostname.toLowerCase()
  const protocolAllowed =
    protocol === 'https:' || (protocol === 'http:' && isLocalDevHost(hostname))
  if (!protocolAllowed) return false
  // 精确比较 origin（协议+主机+端口）而非字符串前缀匹配：防止相似域名 / 子域名伪造绕过跨域隔离。
  return parsed.origin === expectedOrigin
}

function parseNonNegativeInt(value: unknown): number | null {
  if (!isFiniteNonNegativeNumber(value)) return null
  return Math.floor(value)
}

function parseFiniteNumber(value: unknown): number | null {
  if (typeof value !== 'number' || !Number.isFinite(value)) return null
  return value
}

// ==================== 3. 单条事件解析（严格白名单） ====================
/**
 * 解析并校验单条 SSE 事件载荷；未知类型、畸形 JSON、字段类型不符均返回 null（安全丢弃）。
 */
export function parseReplayEvent(
  eventName: string,
  dataRaw: string,
  sandboxOrigin: string
): ReplayEvent | null {
  if (typeof eventName !== 'string' || typeof dataRaw !== 'string') return null
  if (!(REPLAY_EVENT_TYPES as readonly string[]).includes(eventName)) return null
  if (!dataRaw) return null

  let payload: unknown
  try {
    payload = JSON.parse(dataRaw)
  } catch {
    return null
  }
  if (!isRecord(payload)) return null

  switch (eventName as ReplayEventType) {
    case 'run_start': {
      const userId = payload.user_node_id
      const slots = payload.slots
      if (typeof userId !== 'string' || userId.length > 128) return null
      if (!isStringArray(slots, 8, 64)) return null
      if (!slots.every((slot) => isSafeSlotId(slot))) return null
      return { type: 'run_start', data: { user_node_id: userId, slots } }
    }
    case 'reasoning_delta':
    case 'content_delta': {
      if (!isSafeSlotId(payload.slot_id)) return null
      if (!isBoundedString(payload.delta, 1_048_576, true)) return null
      return {
        type: eventName as 'reasoning_delta' | 'content_delta',
        data: { slot_id: payload.slot_id, delta: payload.delta }
      }
    }
    case 'artifact_extracted': {
      if (!isSafeSlotId(payload.slot_id)) return null
      if (!isBoundedString(payload.artifact_id, 128)) return null
      if (!isBoundedString(payload.artifact_type, 32)) return null
      if (typeof payload.sandbox_url !== 'string') return null
      if (!validateSandboxUrl(payload.sandbox_url, sandboxOrigin)) return null
      return {
        type: 'artifact_extracted',
        data: {
          slot_id: payload.slot_id,
          artifact_id: payload.artifact_id,
          artifact_type: payload.artifact_type,
          sandbox_url: payload.sandbox_url
        }
      }
    }
    case 'run_metrics': {
      if (!isSafeSlotId(payload.slot_id)) return null
      if (!isBoundedString(payload.assistant_node_id, 128)) return null
      const tokenIn = parseNonNegativeInt(payload.token_in)
      const tokenOut = parseNonNegativeInt(payload.token_out)
      const ttftMs = parseNonNegativeInt(payload.ttft_ms)
      const latencyMs = parseNonNegativeInt(payload.latency_ms)
      const costCredits = parseNonNegativeInt(payload.cost_credits)
      const estCostCNY = parseFiniteNumber(payload.est_cost_cny)
      if (
        tokenIn === null ||
        tokenOut === null ||
        ttftMs === null ||
        latencyMs === null ||
        costCredits === null ||
        estCostCNY === null ||
        estCostCNY < 0
      ) {
        return null
      }
      if (!isBoundedString(payload.model_filing_no, 128, true)) return null
      return {
        type: 'run_metrics',
        data: {
          slot_id: payload.slot_id,
          assistant_node_id: payload.assistant_node_id,
          token_in: tokenIn,
          token_out: tokenOut,
          ttft_ms: ttftMs,
          latency_ms: latencyMs,
          cost_credits: costCredits,
          est_cost_cny: estCostCNY,
          model_filing_no: payload.model_filing_no
        }
      }
    }
    case 'run_error': {
      if (!isSafeSlotId(payload.slot_id)) return null
      if (!isBoundedString(payload.code, 64)) return null
      if (!isBoundedString(payload.message, 500, true)) return null
      return {
        type: 'run_error',
        data: {
          slot_id: payload.slot_id,
          code: payload.code,
          message: payload.message
        }
      }
    }
    case 'all_done': {
      const balanceAfter = parseFiniteNumber(payload.balance_after)
      if (balanceAfter === null) return null
      if (!isStringArray(payload.completed_slots, 8, 64)) return null
      if (!isStringArray(payload.failed_slots, 8, 64)) return null
      if (
        !payload.completed_slots.every((slot) => isSafeSlotId(slot)) ||
        !payload.failed_slots.every((slot) => isSafeSlotId(slot))
      ) {
        return null
      }
      return {
        type: 'all_done',
        data: {
          balance_after: balanceAfter,
          completed_slots: payload.completed_slots,
          failed_slots: payload.failed_slots
        }
      }
    }
    default:
      return null
  }
}

// ==================== 4. 增量 SSE 帧解析器 ====================
/**
 * 增量 SSE 帧解析器：支持跨 chunk 截断行、CRLF/LF、多行 data 拼接、注释行与流末尾残留帧。
 */
export class SSEFrameParser {
  private buffer = ''
  private eventName = ''
  private dataLines: string[] = []
  private started = false

  feed(chunk: string): RawSSEFrame[] {
    if (typeof chunk !== 'string' || chunk.length === 0) return []
    if (!this.started) {
      this.started = true
      // 剥掉首个 chunk 的 UTF-8 BOM，否则首行 event 字段名会带上 BOM 导致事件名匹配失败。
      if (chunk.charCodeAt(0) === 0xfeff) {
        chunk = chunk.slice(1)
      }
    }
    this.buffer += chunk
    return this.drain(false)
  }

  flush(): RawSSEFrame[] {
    const frames = this.drain(true)
    if (this.dataLines.length > 0) {
      this.dispatch(frames)
    }
    this.eventName = ''
    this.dataLines = []
    this.buffer = ''
    return frames
  }

  private drain(final: boolean): RawSSEFrame[] {
    const frames: RawSSEFrame[] = []
    const buf = this.buffer
    let start = 0
    let i = 0

    while (i < buf.length) {
      const code = buf.charCodeAt(i)
      if (code === 10 || code === 13) {
        if (code === 13 && i + 1 === buf.length && !final) {
          // 等待下一个 chunk 判断是否为 \r\n
          break
        }
        const line = buf.slice(start, i)
        if (code === 13 && buf.charCodeAt(i + 1) === 10) {
          i += 2
        } else {
          i += 1
        }
        this.processLine(line, frames)
        start = i
        continue
      }
      i += 1
    }

    this.buffer = buf.slice(start)

    if (final) {
      if (this.buffer.length > 0) {
        this.processLine(this.buffer, frames)
        this.buffer = ''
      }
      if (this.dataLines.length > 0) {
        this.dispatch(frames)
      }
    }
    return frames
  }

  private processLine(line: string, frames: RawSSEFrame[]): void {
    if (line === '') {
      this.dispatch(frames)
      return
    }
    if (line.startsWith(':')) return

    const colonIndex = line.indexOf(':')
    let field: string
    let value: string
    if (colonIndex === -1) {
      field = line
      value = ''
    } else {
      field = line.slice(0, colonIndex)
      value = line.slice(colonIndex + 1)
      if (value.startsWith(' ')) value = value.slice(1)
    }

    if (field === 'event') {
      this.eventName = value
    } else if (field === 'data') {
      this.dataLines.push(value)
    }
  }

  private dispatch(frames: RawSSEFrame[]): void {
    if (this.dataLines.length === 0) {
      this.eventName = ''
      return
    }
    const event = this.eventName || 'message'
    frames.push({ event, data: this.dataLines.join('\n') })
    this.eventName = ''
    this.dataLines = []
  }
}

// ==================== 5. 中止桥接与 HTTP 错误分类 ====================
function buildApiUrl(apiBase: string, projectId: string): string {
  const base = (apiBase || '/api').replace(/\/+$/, '')
  return `${base}/v1/projects/${encodeURIComponent(projectId)}/replay/stream`
}

function createAbortError(): Error {
  try {
    return new DOMException('Aborted', 'AbortError')
  } catch {
    const err = new Error('Aborted')
    err.name = 'AbortError'
    return err
  }
}

function isAbortLike(error: unknown, signal?: AbortSignal): boolean {
  if (signal?.aborted) return true
  if (!error || typeof error !== 'object') return false
  const name = (error as { name?: unknown }).name
  return name === 'AbortError'
}

// reader.read() 本身不响应 AbortSignal：把 abort 事件与读 Promise 竞速，取消可立即生效而不必等下一帧到达；落定后移除监听防泄漏。
function readWithAbort(
  reader: ReadableStreamDefaultReader<Uint8Array>,
  signal: AbortSignal
): Promise<ReadableStreamReadResult<Uint8Array>> {
  if (signal.aborted) return Promise.reject(createAbortError())
  return new Promise((resolve, reject) => {
    const onAbort = () => {
      reject(createAbortError())
    }
    signal.addEventListener('abort', onAbort, { once: true })
    reader.read().then(
      (result) => {
        signal.removeEventListener('abort', onAbort)
        resolve(result)
      },
      (error) => {
        signal.removeEventListener('abort', onAbort)
        reject(error)
      }
    )
  })
}

interface ErrorEnvelope {
  code: number | null
  message: string
  parsed: boolean
}

async function readErrorEnvelope(response: Response): Promise<ErrorEnvelope> {
  try {
    const text = await response.text()
    if (!text) return { code: null, message: '', parsed: false }
    const parsed: unknown = JSON.parse(text)
    if (!isRecord(parsed)) return { code: null, message: '', parsed: false }
    const code = typeof parsed.code === 'number' && Number.isFinite(parsed.code) ? parsed.code : null
    const message = typeof parsed.message === 'string' ? parsed.message.slice(0, 300) : ''
    return { code, message, parsed: true }
  } catch {
    return { code: null, message: '', parsed: false }
  }
}

interface HttpFailureResolution {
  result: ReplayStreamResult | null
}

// HTTP 状态码与业务错误码双通道判定（Go 统一信封可能携带 40101/40201/42901）：
// 401→引导重新登录，402→引导充值或改用 BYOK，429→提示并发上限稍后重试；其余归入通用 HTTP 错误。
function resolveHttpFailure(
  status: number,
  envelope: ErrorEnvelope,
  callbacks: ReplayStreamCallbacks
): HttpFailureResolution {
  const { code, message } = envelope

  if (status === 401 || code === 40101) {
    callbacks.onUnauthorized?.()
    return {
      result: {
        status: 'unauthorized',
        httpStatus: status,
        errorCode: 40101,
        errorMessage: message || 'unauthorized',
        events: [],
        aborted: false
      }
    }
  }

  if (status === 402 || code === 40201) {
    callbacks.onInsufficientCredits?.(message || 'insufficient credit balance')
    return {
      result: {
        status: 'insufficient_credits',
        httpStatus: status,
        errorCode: 40201,
        errorMessage: message || 'insufficient credit balance',
        events: [],
        aborted: false
      }
    }
  }

  if (status === 429 || code === 42901) {
    callbacks.onRateLimited?.()
    return {
      result: {
        status: 'rate_limited',
        httpStatus: status,
        errorCode: 42901,
        errorMessage: message || 'too many concurrent requests',
        events: [],
        aborted: false
      }
    }
  }

  callbacks.onHttpError?.(status, code, message)
  return {
    result: {
      status: 'error',
      httpStatus: status,
      errorCode: code,
      errorMessage: message || 'request failed',
      events: [],
      aborted: false
    }
  }
}

// ==================== 6. streamReplay 主流程 ====================
/**
 * 发起一次多模型并发对比 SSE 请求，并把校验后的 7 类事件回调给调用方。
 * 畸形帧会被安全丢弃，不会抛出异常或中断整条流。
 */
export async function streamReplay(
  projectId: string,
  body: ReplayRequestBody,
  options: ReplayStreamOptions = {}
): Promise<ReplayStreamResult> {
  const callbacks = options.callbacks || {}
  const events: ReplayEvent[] = []
  let finished = false

  const finish = (result: ReplayStreamResult): ReplayStreamResult => {
    if (!finished) {
      finished = true
      callbacks.onFinish?.()
    }
    return result
  }

  const dispatch = (event: ReplayEvent): void => {
    events.push(event)
    callbacks.onEvent?.(event)
    switch (event.type) {
      case 'run_start':
        callbacks.onRunStart?.(event.data)
        break
      case 'reasoning_delta':
        callbacks.onReasoningDelta?.(event.data)
        break
      case 'content_delta':
        callbacks.onContentDelta?.(event.data)
        break
      case 'artifact_extracted':
        callbacks.onArtifact?.(event.data)
        break
      case 'run_metrics':
        callbacks.onMetrics?.(event.data)
        break
      // run_error 只是普通事件：单槽失败仅标记该槽位，流继续消费其他模型的输出（单路失败不传染）。
      case 'run_error':
        callbacks.onSlotError?.(event.data)
        break
      case 'all_done':
        callbacks.onAllDone?.(event.data)
        break
      default:
        break
    }
  }

  const buildResult = (
    status: ReplayStreamStatus,
    extra: Partial<ReplayStreamResult> = {}
  ): ReplayStreamResult => ({
    status,
    httpStatus: extra.httpStatus ?? null,
    errorCode: extra.errorCode ?? null,
    errorMessage: extra.errorMessage ?? '',
    events,
    aborted: extra.aborted ?? status === 'aborted'
  })

  // 内部 controller 桥接外部 signal：fetch 只认内部 signal，外部取消经监听转发进来；cleanup 统一摘除监听避免泄漏。
  const controller = new AbortController()
  const externalSignal = options.signal
  const onExternalAbort = () => controller.abort()
  if (externalSignal) {
    if (externalSignal.aborted) {
      controller.abort()
    } else {
      externalSignal.addEventListener('abort', onExternalAbort, { once: true })
    }
  }

  const cleanup = () => {
    if (externalSignal) externalSignal.removeEventListener('abort', onExternalAbort)
  }

  if (controller.signal.aborted) {
    callbacks.onAbort?.()
    cleanup()
    return finish(buildResult('aborted', { aborted: true }))
  }

  const fetchImpl = options.fetchImpl || fetch
  const apiBase = options.apiBase || '/api'
  const sandboxOrigin = options.sandboxOrigin || ''

  const headers: Record<string, string> = {
    'Content-Type': 'application/json',
    Accept: 'text/event-stream'
  }
  const byokHeader = typeof options.byokHeader === 'string' ? options.byokHeader.trim() : ''
  // 头值拒绝 CR/LF 防请求头注入；不携带该头即表示本次走平台积分计费（billing_mode 由请求体声明）。
  if (byokHeader && !/[\r\n]/.test(byokHeader)) {
    headers['X-BYOK-Config'] = byokHeader
  }

  let response: Response
  try {
    response = await fetchImpl(buildApiUrl(apiBase, projectId), {
      method: 'POST',
      credentials: 'include',
      headers,
      body: JSON.stringify(body),
      signal: controller.signal
    })
  } catch (error) {
    cleanup()
    if (isAbortLike(error, controller.signal)) {
      callbacks.onAbort?.()
      return finish(buildResult('aborted', { aborted: true }))
    }
    callbacks.onNetworkError?.(error)
    return finish(
      buildResult('error', { errorMessage: '网络连接失败，请检查网络后重试' })
    )
  }

  if (!response.ok) {
    const envelope = await readErrorEnvelope(response)
    cleanup()
    const resolved = resolveHttpFailure(response.status, envelope, callbacks)
    if (resolved.result) {
      return finish({ ...resolved.result, events })
    }
  }

  // 即使 HTTP 200 也可能返回 JSON 错误信封（如网关拦截）：按 content-type 识别后走错误处理，而不是误入 SSE 解析。
  const contentType = (response.headers.get('content-type') || '').toLowerCase()
  if (contentType.includes('application/json')) {
    const envelope = await readErrorEnvelope(response)
    cleanup()
    const resolved = resolveHttpFailure(response.status, envelope, callbacks)
    if (resolved.result) {
      return finish({ ...resolved.result, events })
    }
    callbacks.onHttpError?.(response.status, envelope.code, envelope.message)
    return finish(
      buildResult('error', {
        httpStatus: response.status,
        errorCode: envelope.code,
        errorMessage: envelope.message || 'unexpected response'
      })
    )
  }

  const reader = response.body?.getReader()
  if (!reader) {
    cleanup()
    callbacks.onHttpError?.(response.status, null, 'empty response body')
    return finish(
      buildResult('error', {
        httpStatus: response.status,
        errorMessage: '服务返回了空内容'
      })
    )
  }

  const parser = new SSEFrameParser()
  const decoder = new TextDecoder('utf-8')

  const handleFrames = (frames: RawSSEFrame[]) => {
    for (const frame of frames) {
      const event = parseReplayEvent(frame.event, frame.data, sandboxOrigin)
      if (event) dispatch(event)
    }
  }

  // 读循环生命周期：done → 解码残留字节并 flush 残留帧后正常收尾；异常/中止 → reader.cancel() 释放连接，
  // Go 侧感知断连后通过 context 取消在 200ms 内中止所有上游请求，避免 Token 空烧。
  try {
    while (true) {
      const { done, value } = await readWithAbort(reader, controller.signal)
      if (done) {
        const tail = decoder.decode()
        if (tail) handleFrames(parser.feed(tail))
        handleFrames(parser.flush())
        break
      }
      if (value && value.byteLength > 0) {
        const text = decoder.decode(value, { stream: true })
        if (text) handleFrames(parser.feed(text))
      }
    }
  } catch (error) {
    cleanup()
    try {
      await reader.cancel()
    } catch {
      // ignore cancel errors
    }
    if (isAbortLike(error, controller.signal)) {
      callbacks.onAbort?.()
      return finish(buildResult('aborted', { aborted: true }))
    }
    callbacks.onNetworkError?.(error)
    return finish(buildResult('error', { errorMessage: '流式连接中断，请稍后重试' }))
  }

  cleanup()

  if (controller.signal.aborted) {
    callbacks.onAbort?.()
    return finish(buildResult('aborted', { aborted: true }))
  }

  return finish(
    buildResult('completed', {
      httpStatus: response.status,
      aborted: false
    })
  )
}

// ==================== 7. useReplayStream 组合式封装 ====================
export interface UseReplayStreamOptions {
  apiBase?: string
  sandboxOrigin?: string
  fetchImpl?: typeof fetch
  onUnauthorized?: () => void
  onInsufficientCredits?: (message: string) => void
  onRateLimited?: () => void
  onHttpError?: (status: number, code: number | null, message: string) => void
  onNetworkError?: (error: unknown) => void
}

export function useReplayStream(options: UseReplayStreamOptions = {}) {
  const isStreaming = ref(false)
  let controller: AbortController | null = null

  function stop(): void {
    controller?.abort()
  }

  async function start(
    projectId: string,
    body: ReplayRequestBody,
    byokHeader = '',
    callbacks: ReplayStreamCallbacks = {}
  ): Promise<ReplayStreamResult> {
    // 单飞保护：同一实例同时只允许一条流，防止重复计费与多流事件交错污染同一组槽位 UI。
    if (isStreaming.value) {
      return {
        status: 'error',
        httpStatus: null,
        errorCode: null,
        errorMessage: '已有对比任务正在进行',
        events: [],
        aborted: false
      }
    }

    const currentController = new AbortController()
    controller = currentController
    isStreaming.value = true

    // 合并实例级与单次调用的错误回调：全局钩子（如弹登录框、提示充值）与页面级钩子都生效，互不覆盖。
    const mergedCallbacks: ReplayStreamCallbacks = {
      ...callbacks,
      onUnauthorized: () => {
        callbacks.onUnauthorized?.()
        options.onUnauthorized?.()
      },
      onInsufficientCredits: (message) => {
        callbacks.onInsufficientCredits?.(message)
        options.onInsufficientCredits?.(message)
      },
      onRateLimited: () => {
        callbacks.onRateLimited?.()
        options.onRateLimited?.()
      },
      onHttpError: (status, code, message) => {
        callbacks.onHttpError?.(status, code, message)
        options.onHttpError?.(status, code, message)
      },
      onNetworkError: (error) => {
        callbacks.onNetworkError?.(error)
        options.onNetworkError?.(error)
      }
    }

    try {
      return await streamReplay(projectId, body, {
        apiBase: options.apiBase,
        sandboxOrigin: options.sandboxOrigin,
        fetchImpl: options.fetchImpl,
        byokHeader,
        callbacks: mergedCallbacks,
        signal: currentController.signal
      })
    } finally {
      // 确认句柄仍属于本次任务才清空，防止极端时序下旧任务的收尾误清后续任务的 controller 引用。
      if (controller === currentController) {
        controller = null
      }
      isStreaming.value = false
    }
  }

  return { isStreaming, start, stop }
}
