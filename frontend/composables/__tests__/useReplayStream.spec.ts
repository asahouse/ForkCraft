import { describe, expect, it, vi } from 'vitest'
import {
  SSEFrameParser,
  parseReplayEvent,
  streamReplay,
  useReplayStream,
  validateSandboxUrl
} from '../useReplayStream'
import type { ReplayEvent, ReplayRequestBody } from '../useReplayStream'

const SANDBOX_ORIGIN = 'https://sandbox.example.com'
const encoder = new TextEncoder()

function sseFrame(event: string, data: unknown): string {
  const payload = typeof data === 'string' ? data : JSON.stringify(data)
  return `event: ${event}\ndata: ${payload}\n\n`
}

function streamResponse(
  chunks: Array<string | Uint8Array>,
  init: { status?: number; contentType?: string } = {}
): Response {
  return new Response(
    new ReadableStream<Uint8Array>({
      start(controller) {
        for (const chunk of chunks) {
          controller.enqueue(typeof chunk === 'string' ? encoder.encode(chunk) : chunk)
        }
        controller.close()
      }
    }),
    {
      status: init.status ?? 200,
      headers: { 'Content-Type': init.contentType ?? 'text/event-stream; charset=utf-8' }
    }
  )
}

function jsonResponse(body: unknown, status: number): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json; charset=utf-8' }
  })
}

function makeBody(overrides: Partial<ReplayRequestBody> = {}): ReplayRequestBody {
  return {
    parent_node_id: '11111111-1111-4111-8111-111111111101',
    pruned_node_ids: ['22222222-2222-4222-8222-222222222201', '22222222-2222-4222-8222-222222222202'],
    branch_label: 'compare-v2',
    user_prompt: '请优化移动端适配',
    billing_mode: 'credits',
    targets: [
      { slot_id: 'slot_0', provider: 'siliconflow', model_name: 'deepseek-ai/DeepSeek-V3' },
      { slot_id: 'slot_1', provider: 'aliyun_bailian', model_name: 'qwen-max' }
    ],
    ...overrides
  }
}

async function waitFor(predicate: () => boolean, timeoutMs = 1500): Promise<void> {
  const started = Date.now()
  while (!predicate()) {
    if (Date.now() - started > timeoutMs) {
      throw new Error('waitFor timed out')
    }
    await new Promise((resolve) => setTimeout(resolve, 5))
  }
}

describe('SSEFrameParser — cross-chunk assembly', () => {
  it('waits for split CRLF and assembles multi-line data + comments', () => {
    const parser = new SSEFrameParser()
    expect(parser.feed(': keep-alive\r')).toEqual([])
    expect(parser.feed('\n')).toEqual([])
    expect(parser.feed('event: content_delta\r')).toEqual([])
    const frames = parser.feed(
      '\ndata: {"slot_id":"slot_0",\ndata: "delta":"跨块"}\r\n\r\n: comment\n\n'
    )
    expect(frames).toEqual([
      {
        event: 'content_delta',
        data: '{"slot_id":"slot_0",\n"delta":"跨块"}'
      }
    ])
  })

  it('flushes a trailing frame without blank line at stream end', () => {
    const parser = new SSEFrameParser()
    expect(parser.feed('event: all_done\ndata: {"balance_after":1,"completed_slots":[],"failed_slots":[]}')).toEqual([])
    expect(parser.flush()).toEqual([
      {
        event: 'all_done',
        data: '{"balance_after":1,"completed_slots":[],"failed_slots":[]}'
      }
    ])
  })
})

describe('streamReplay — multi-slot multiplexing', () => {
  it('posts request with credentials, BYOK header and dispatches all 7 event types', async () => {
    const frames = [
      sseFrame('run_start', { user_node_id: 'u-1', slots: ['slot_0', 'slot_1'] }),
      sseFrame('reasoning_delta', { slot_id: 'slot_0', delta: '先分析布局' }),
      sseFrame('content_delta', { slot_id: 'slot_0', delta: '```html\n<!DOCTYPE html>' }),
      sseFrame('content_delta', { slot_id: 'slot_1', delta: '以下是优化后的实现：' }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'art-0',
        artifact_type: 'html',
        sandbox_url: `${SANDBOX_ORIGIN}/render/art-0?t=sig&exp=999`
      }),
      sseFrame('run_metrics', {
        slot_id: 'slot_0',
        assistant_node_id: 'asst-0',
        token_in: 1240,
        token_out: 2150,
        ttft_ms: 420,
        latency_ms: 6800,
        cost_credits: 4,
        est_cost_cny: 0.031,
        model_filing_no: 'FILING-001'
      }),
      sseFrame('run_error', {
        slot_id: 'slot_1',
        code: 'UPSTREAM_TIMEOUT',
        message: '上游模型响应超时(60s)'
      }),
      sseFrame('all_done', {
        balance_after: 192,
        completed_slots: ['slot_0'],
        failed_slots: ['slot_1']
      })
    ]

    const fetchMock = vi.fn(async (_input: RequestInfo | URL, _init?: RequestInit) =>
      streamResponse(frames)
    )
    const received: ReplayEvent[] = []
    const onRunStart = vi.fn()
    const onReasoningDelta = vi.fn()
    const onContentDelta = vi.fn()
    const onArtifact = vi.fn()
    const onMetrics = vi.fn()
    const onSlotError = vi.fn()
    const onAllDone = vi.fn()
    const onFinish = vi.fn()

    const body = makeBody({ billing_mode: 'byok' })
    const result = await streamReplay('proj-1', body, {
      apiBase: '/api/',
      sandboxOrigin: SANDBOX_ORIGIN,
      byokHeader: 'eyJzbG90XzAiOnsiYmFzZV91cmwiOiJodHRwczovL2FwaS5kZWVwc2Vlay5jb20vdjEiLCJhcGlfa2V5IjoiazEifX0=',
      fetchImpl: fetchMock as unknown as typeof fetch,
      callbacks: {
        onEvent: (event) => received.push(event),
        onRunStart,
        onReasoningDelta,
        onContentDelta,
        onArtifact,
        onMetrics,
        onSlotError,
        onAllDone,
        onFinish
      }
    })

    expect(result.status).toBe('completed')
    expect(result.events).toHaveLength(8)
    expect(received.map((evt) => evt.type)).toEqual([
      'run_start',
      'reasoning_delta',
      'content_delta',
      'content_delta',
      'artifact_extracted',
      'run_metrics',
      'run_error',
      'all_done'
    ])

    expect(received[0].type === 'run_start' && received[0].data.slots).toEqual(['slot_0', 'slot_1'])
    expect(received[2]).toEqual({
      type: 'content_delta',
      data: { slot_id: 'slot_0', delta: '```html\n<!DOCTYPE html>' }
    })
    expect(received[4]).toEqual({
      type: 'artifact_extracted',
      data: {
        slot_id: 'slot_0',
        artifact_id: 'art-0',
        artifact_type: 'html',
        sandbox_url: `${SANDBOX_ORIGIN}/render/art-0?t=sig&exp=999`
      }
    })
    expect(onRunStart).toHaveBeenCalledTimes(1)
    expect(onReasoningDelta).toHaveBeenCalledTimes(1)
    expect(onContentDelta).toHaveBeenCalledTimes(2)
    expect(onArtifact).toHaveBeenCalledTimes(1)
    expect(onMetrics).toHaveBeenCalledWith(
      expect.objectContaining({
        slot_id: 'slot_0',
        token_in: 1240,
        token_out: 2150,
        ttft_ms: 420,
        latency_ms: 6800,
        est_cost_cny: 0.031,
        model_filing_no: 'FILING-001'
      })
    )
    expect(onSlotError).toHaveBeenCalledWith(
      expect.objectContaining({ slot_id: 'slot_1', code: 'UPSTREAM_TIMEOUT' })
    )
    expect(onAllDone).toHaveBeenCalledWith({
      balance_after: 192,
      completed_slots: ['slot_0'],
      failed_slots: ['slot_1']
    })
    expect(onFinish).toHaveBeenCalledTimes(1)

    expect(fetchMock).toHaveBeenCalledTimes(1)
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/v1/projects/proj-1/replay/stream')
    expect(init?.method).toBe('POST')
    expect(init?.credentials).toBe('include')
    const headers = init?.headers as Record<string, string>
    expect(headers['Content-Type']).toBe('application/json')
    expect(headers['X-BYOK-Config']).toContain('eyJzbG90XzAi')
    expect(JSON.parse(String(init?.body))).toEqual(body)
    expect(JSON.parse(String(init?.body)).pruned_node_ids).toHaveLength(2)
  })

  it('omits X-BYOK-Config header when not provided', async () => {
    const fetchMock = vi.fn(async () => streamResponse([]))
    await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch
    })
    const [, init] = fetchMock.mock.calls[0]
    const headers = init?.headers as Record<string, string>
    expect(headers['X-BYOK-Config']).toBeUndefined()
  })
})

describe('streamReplay — truncated chunks & malformed frames', () => {
  it('reassembles frames split across arbitrary byte boundaries including multibyte UTF-8', async () => {
    const fullText =
      sseFrame('run_start', { user_node_id: 'u-1', slots: ['slot_0'] }) +
      'event: content_delta\r\ndata: {"slot_id":"slot_0","delta":"第一段：中文内容"}\r\n\r\n' +
      'event: content_delta\ndata: {"slot_id":"slot_0",\ndata: "delta":"第二段🚀"}\n\n' +
      sseFrame('run_metrics', {
        slot_id: 'slot_0',
        assistant_node_id: 'asst-0',
        token_in: 10,
        token_out: 20,
        ttft_ms: 100,
        latency_ms: 900,
        cost_credits: 1,
        est_cost_cny: 0.012,
        model_filing_no: 'F-1'
      }) +
      'event: all_done\ndata: {"balance_after":100,"completed_slots":["slot_0"],"failed_slots":[]}'

    const bytes = encoder.encode(fullText)
    const chunks: Uint8Array[] = []
    for (let offset = 0; offset < bytes.length; offset += 7) {
      chunks.push(bytes.slice(offset, offset + 7))
    }

    const fetchMock = vi.fn(async () => streamResponse(chunks))
    const result = await streamReplay('proj-9', makeBody(), {
      apiBase: 'http://localhost:8080/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch
    })

    expect(result.status).toBe('completed')
    expect(result.events.map((evt) => evt.type)).toEqual([
      'run_start',
      'content_delta',
      'content_delta',
      'run_metrics',
      'all_done'
    ])
    const deltas = result.events
      .filter((evt): evt is Extract<ReplayEvent, { type: 'content_delta' }> => evt.type === 'content_delta')
      .map((evt) => evt.data.delta)
    expect(deltas).toEqual(['第一段：中文内容', '第二段🚀'])
    expect(result.events[4].type === 'all_done' && result.events[4].data.balance_after).toBe(100)
    expect(fetchMock.mock.calls[0][0]).toBe('http://localhost:8080/api/v1/projects/proj-9/replay/stream')
  })

  it('silently drops malformed JSON, bad field types, unknown events and malicious sandbox urls', async () => {
    const frames = [
      'event: content_delta\ndata: {broken json\n\n',
      sseFrame('content_delta', { slot_id: 'slot_0', delta: 123 }),
      sseFrame('content_delta', { delta: 'missing slot' }),
      sseFrame('mystery_event', { foo: 'bar' }),
      sseFrame('run_start', { user_node_id: 'u-1', slots: 'not-an-array' }),
      sseFrame('run_metrics', {
        slot_id: 'slot_0',
        assistant_node_id: 'asst-0',
        token_in: '100',
        token_out: 20,
        ttft_ms: 100,
        latency_ms: 900,
        cost_credits: 1,
        est_cost_cny: 0.01,
        model_filing_no: 'F-1'
      }),
      sseFrame('content_delta', { slot_id: 'slot_0', delta: '合法增量' }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-1',
        artifact_type: 'html',
        sandbox_url: 'javascript:alert(1)'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-2',
        artifact_type: 'html',
        sandbox_url: 'data:text/html,<script>alert(1)</script>'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-3',
        artifact_type: 'html',
        sandbox_url: 'https://evil.example.com/render/evil-3'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-4',
        artifact_type: 'html',
        sandbox_url: 'http://sandbox.example.com/render/evil-4'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-5',
        artifact_type: 'html',
        sandbox_url: 'https://sandbox.example.com.evil.com/render/evil-5'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-6',
        artifact_type: 'html',
        sandbox_url: 'https://sandbox.example.com:8443/render/evil-6'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'evil-7',
        artifact_type: 'html',
        sandbox_url: 'https://sandbox.example.com/render/x?t=1\r\nX-Injected: 1'
      }),
      sseFrame('artifact_extracted', {
        slot_id: 'slot_0',
        artifact_id: 'good-1',
        artifact_type: 'html',
        sandbox_url: `${SANDBOX_ORIGIN}/render/good-1?t=abc&exp=123`
      }),
      sseFrame('all_done', { balance_after: 0, completed_slots: ['slot_0'], failed_slots: [] })
    ]

    const fetchMock = vi.fn(async () => streamResponse(frames))
    const result = await streamReplay('proj-2', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch
    })

    expect(result.status).toBe('completed')
    expect(result.events.map((evt) => evt.type)).toEqual([
      'content_delta',
      'artifact_extracted',
      'all_done'
    ])
    const artifact = result.events[1]
    expect(artifact.type === 'artifact_extracted' && artifact.data.artifact_id).toBe('good-1')
  })
})

describe('validateSandboxUrl & parseReplayEvent', () => {
  it('enforces exact sandbox origin and protocol allowlist', () => {
    expect(validateSandboxUrl(`${SANDBOX_ORIGIN}/render/a?t=1`, SANDBOX_ORIGIN)).toBe(true)
    expect(
      validateSandboxUrl('https://sandbox.example.com/render/a', 'https://sandbox.example.com/')
    ).toBe(true)
    expect(validateSandboxUrl('http://localhost:8081/render/a', 'http://localhost:8081')).toBe(true)
    expect(validateSandboxUrl('http://127.0.0.1:9000/render/a', 'http://127.0.0.1:9000')).toBe(true)
    expect(validateSandboxUrl('http://sandbox.localhost/render/a', 'http://sandbox.localhost')).toBe(
      true
    )

    expect(validateSandboxUrl('https://evil.com/render/a', SANDBOX_ORIGIN)).toBe(false)
    expect(validateSandboxUrl('https://sandbox.example.com.evil.com/render/a', SANDBOX_ORIGIN)).toBe(
      false
    )
    expect(validateSandboxUrl('http://sandbox.example.com/render/a', SANDBOX_ORIGIN)).toBe(false)
    expect(validateSandboxUrl('javascript:alert(1)', SANDBOX_ORIGIN)).toBe(false)
    expect(validateSandboxUrl('data:text/html,hi', SANDBOX_ORIGIN)).toBe(false)
    expect(validateSandboxUrl('https://user:pass@sandbox.example.com/render/a', SANDBOX_ORIGIN)).toBe(
      false
    )
    expect(validateSandboxUrl(`${SANDBOX_ORIGIN}/render/a`, 'javascript:alert(1)')).toBe(false)
    expect(validateSandboxUrl(`${SANDBOX_ORIGIN}/render/a`, 'http://sandbox.example.com')).toBe(
      false
    )
  })

  it('drops invalid JSON frames directly', () => {
    expect(parseReplayEvent('content_delta', '{bad', SANDBOX_ORIGIN)).toBeNull()
    expect(parseReplayEvent('content_delta', '[]', SANDBOX_ORIGIN)).toBeNull()
    expect(parseReplayEvent('unknown', '{"slot_id":"slot_0"}', SANDBOX_ORIGIN)).toBeNull()
    expect(
      parseReplayEvent('content_delta', '{"slot_id":"slot_0","delta":"ok"}', SANDBOX_ORIGIN)
    ).toEqual({
      type: 'content_delta',
      data: { slot_id: 'slot_0', delta: 'ok' }
    })
  })
})

describe('streamReplay — business error codes', () => {
  it('calls onUnauthorized for 40101', async () => {
    const onUnauthorized = vi.fn()
    const fetchMock = vi.fn(async () =>
      jsonResponse({ code: 40101, message: 'unauthorized', request_id: 'r1', data: null }, 401)
    )
    const result = await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch,
      callbacks: { onUnauthorized }
    })
    expect(result.status).toBe('unauthorized')
    expect(result.errorCode).toBe(40101)
    expect(onUnauthorized).toHaveBeenCalledTimes(1)
  })

  it('calls onInsufficientCredits for 40201', async () => {
    const onInsufficientCredits = vi.fn()
    const fetchMock = vi.fn(async () =>
      jsonResponse(
        { code: 40201, message: 'insufficient credit balance', request_id: 'r2', data: null },
        402
      )
    )
    const result = await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch,
      callbacks: { onInsufficientCredits }
    })
    expect(result.status).toBe('insufficient_credits')
    expect(result.errorCode).toBe(40201)
    expect(onInsufficientCredits).toHaveBeenCalledWith('insufficient credit balance')
  })

  it('calls onRateLimited for 42901 and onHttpError for validation errors', async () => {
    const onRateLimited = vi.fn()
    const fetchMock = vi.fn(async () =>
      jsonResponse(
        { code: 42901, message: 'too many concurrent requests', request_id: 'r3', data: null },
        429
      )
    )
    const limited = await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch,
      callbacks: { onRateLimited }
    })
    expect(limited.status).toBe('rate_limited')
    expect(onRateLimited).toHaveBeenCalledTimes(1)

    const onHttpError = vi.fn()
    const badFetch = vi.fn(async () =>
      jsonResponse({ code: 40001, message: 'invalid request parameters', request_id: 'r4' }, 400)
    )
    const bad = await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: badFetch as unknown as typeof fetch,
      callbacks: { onHttpError }
    })
    expect(bad.status).toBe('error')
    expect(bad.errorCode).toBe(40001)
    expect(onHttpError).toHaveBeenCalledWith(400, 40001, 'invalid request parameters')
  })

  it('reports network failures via onNetworkError', async () => {
    const onNetworkError = vi.fn()
    const fetchMock = vi.fn(async () => {
      throw new TypeError('Failed to fetch')
    })
    const result = await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch,
      callbacks: { onNetworkError }
    })
    expect(result.status).toBe('error')
    expect(onNetworkError).toHaveBeenCalledTimes(1)
  })
})

describe('useReplayStream — manual abort', () => {
  it('stop() aborts promptly during streaming and preserves already received events', async () => {
    const received: ReplayEvent[] = []
    const onAbort = vi.fn()
    let streamController: ReadableStreamDefaultController<Uint8Array> | null = null

    const fetchMock = vi.fn(async () => {
      return new Response(
        new ReadableStream<Uint8Array>({
          start(controller) {
            streamController = controller
            controller.enqueue(
              encoder.encode(sseFrame('content_delta', { slot_id: 'slot_0', delta: '已完成一半' }))
            )
          }
        }),
        { status: 200, headers: { 'Content-Type': 'text/event-stream' } }
      )
    })

    const replay = useReplayStream({
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch
    })

    const promise = replay.start('proj-1', makeBody(), '', {
      onEvent: (event) => received.push(event),
      onAbort
    })

    await waitFor(() => received.length === 1)
    expect(replay.isStreaming.value).toBe(true)
    expect(streamController).not.toBeNull()

    const startedAt = Date.now()
    replay.stop()
    const result = await promise
    const elapsed = Date.now() - startedAt

    expect(result.status).toBe('aborted')
    expect(result.aborted).toBe(true)
    expect(elapsed).toBeLessThan(500)
    expect(onAbort).toHaveBeenCalledTimes(1)
    expect(replay.isStreaming.value).toBe(false)
    expect(received).toEqual([
      { type: 'content_delta', data: { slot_id: 'slot_0', delta: '已完成一半' } }
    ])
    expect(result.events).toEqual(received)
  })

  it('returns aborted immediately when external AbortSignal is already aborted', async () => {
    const controller = new AbortController()
    controller.abort()
    const fetchMock = vi.fn(async () => streamResponse([]))
    const onAbort = vi.fn()
    const result = await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      fetchImpl: fetchMock as unknown as typeof fetch,
      signal: controller.signal,
      callbacks: { onAbort }
    })
    expect(result.status).toBe('aborted')
    expect(result.events).toEqual([])
    expect(fetchMock).not.toHaveBeenCalled()
    expect(onAbort).toHaveBeenCalledTimes(1)
  })

  it('does not log request headers or BYOK config to console', async () => {
    const spies = [
      vi.spyOn(console, 'log').mockImplementation(() => {}),
      vi.spyOn(console, 'info').mockImplementation(() => {}),
      vi.spyOn(console, 'warn').mockImplementation(() => {}),
      vi.spyOn(console, 'error').mockImplementation(() => {}),
      vi.spyOn(console, 'debug').mockImplementation(() => {})
    ]
    const fetchMock = vi.fn(async () => streamResponse([sseFrame('all_done', {
      balance_after: 0,
      completed_slots: [],
      failed_slots: []
    })]))
    const fakeHeader = 'eyJzbG90XzAiOnsiYXBpX2tleSI6InNrLW5ldmVyLWxvZy1tZSJ9fQ=='
    await streamReplay('proj-1', makeBody(), {
      apiBase: '/api',
      sandboxOrigin: SANDBOX_ORIGIN,
      byokHeader: fakeHeader,
      fetchImpl: fetchMock as unknown as typeof fetch
    })
    for (const spy of spies) {
      expect(spy).not.toHaveBeenCalled()
    }
    vi.restoreAllMocks()
  })
})
