<script setup lang="ts">
// 模块职责：对比实验室工作台 —— 裁剪上游对话上下文后，并发运行最多 3 个模型并排对比效果与成本。
// 渲染模式：SPA（nuxt.config.ts routeRules 对 /studio/** 强制 ssr:false，本组件不依赖 SSR 环境）。
// 关键数据流 / 状态机：
//   loadStudioProject 拉取上游节点 → ContextPruner 裁剪 + anchorMode 计算 effectivePrunedNodeIds
//   → runCompare 组装 targets 经 useReplayStream 发起 SSE → 各 CompareSlot 按
//   idle/queued → streaming → done/error/stopped 状态机推进 → 评分(judge)/压缩(compress)/战报导出。
//   无项目 ID 或 ID 为 demo 时进入演示模式，全部结果来自 ~/utils/demoStudio 的静态数据。
// 安全边界：BYOK 密钥仅经 byok.buildByokHeader 瞬态放入请求头，不落任何持久化存储；
//   真实产物经 CompareGrid → SandboxFrame 的 src 在独立沙盒域名渲染；演示产物走 srcdoc
//   路径，在仅允许脚本的空源（null-origin）沙盒 iframe 中运行，本页不直接执行产物代码。
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import { useAuthModal } from '~/composables/useAuth'
import { useByok } from '~/composables/useByok'
import { useReplayStream } from '~/composables/useReplayStream'
import {
  DEMO_COMPRESS_RESULT,
  DEMO_INITIAL_PROMPT,
  DEMO_JUDGE_RESULT,
  DEMO_UPSTREAM_NODES,
  buildDemoShowcaseSlots
} from '~/utils/demoStudio'
import type { DemoJudgeResult } from '~/utils/demoStudio'
import { estimateTokens, summarizeNodeContent } from '~/utils/studio'
import type { CompareSlot, StudioTreeNode } from '~/utils/studio'
import type { CompressPayload } from '~/components/OptimizeDrawer.vue'
import type { BattleCardModel } from '~/components/BattleCardExporter.vue'

// ==================== 1. 路由、运行时配置与模型选项 ====================
const route = useRoute()
const config = useRuntimeConfig()
const { authUser, openAuthModal } = useAuthModal()
useHead({ title: '对比实验室 — ForkCraft 复刻工坊' })
const byok = useByok()

const projectId = computed(() => String(route.params.id || '').trim())
const sandboxOrigin = computed(() => String(config.public.sandboxOrigin || ''))
const apiBase = computed(() => String(config.public.apiBase || '/api'))

interface ModelOption {
  id: string
  provider: string
  provider_label: string
  model_name: string
  label: string
}

const MODEL_OPTIONS: readonly ModelOption[] = [
  { id: 'deepseek-v3', provider: 'siliconflow', provider_label: '硅基流动', model_name: 'deepseek-ai/DeepSeek-V3', label: 'DeepSeek-V3' },
  { id: 'qwen-max', provider: 'aliyun_bailian', provider_label: '阿里云百炼', model_name: 'qwen-max', label: 'Qwen-Max' },
  { id: 'doubao-pro', provider: 'volcengine', provider_label: '火山方舟', model_name: 'doubao-1-5-pro-32k-250115', label: 'Doubao-1.5-Pro' },
  { id: 'byok', provider: 'byok', provider_label: '我的 API Key', model_name: 'custom-model', label: '自备模型' }
]

// ==================== 2. 上游对话树、上下文裁剪与页面状态 ====================
// 逐节点浅拷贝：避免多次进入演示模式时共享同一份节点对象导致状态串页。
const upstreamNodes = ref<StudioTreeNode[]>(DEMO_UPSTREAM_NODES.map((n) => ({ ...n })))

const prunedNodeIds = ref<string[]>([])
const prunerOpen = ref(false)
const anchorMode = ref<'full' | 'recent2' | 'fresh'>('full')
const ANCHOR_MODES: Array<{ id: 'full' | 'recent2' | 'fresh'; label: string }> = [
  { id: 'full', label: '承接全文' },
  { id: 'recent2', label: '最近 2 轮' },
  { id: 'fresh', label: '从零开始' }
]
const selectedAnchorNodeId = ref('')
const promotedNodeId = ref('')
const promotingNodeId = ref('')
const selectedModelIds = ref<string[]>(['deepseek-v3', 'qwen-max', 'doubao-pro'])
const billingMode = ref<'credits' | 'byok'>('credits')
const branchLabel = ref('compare-v1')
const promptText = ref(DEMO_INITIAL_PROMPT)
const statusBanner = ref<{ type: 'info' | 'warn' | 'error'; text: string; action?: 'auth' | 'reload' } | null>(null)
const slots = ref<CompareSlot[]>([])
const byokSaved = ref(false)

const compressOpen = ref(false)
const compressLoading = ref(false)
const compressError = ref('')
const compressResult = ref<CompressPayload | null>(null)

const judging = ref(false)
const judgeResult = ref<DemoJudgeResult | null>(null)

// anchorMode 是比手动裁剪更高优先级的「一键上下文范围」：fresh 裁掉全部、
// recent2 只保留起点之前最近 2 轮非 system 节点；full 时才回落到用户在裁剪器里勾选的 prunedNodeIds。
// 分叉起点（selectedAnchorNodeId）在所有模式下都会截断上下文：起点之后的非 system 轮次
// 一律视为已剔除，保证「携带 X/Y 轮」与 Token 统计在点击起点的瞬间同步。
const effectivePrunedNodeIds = computed<string[]>(() => {
  const nodes = upstreamNodes.value
  const anchorIndex = nodes.findIndex((n) => n.id === selectedAnchorNodeId.value)
  const cutoff = anchorIndex >= 0 ? anchorIndex : nodes.length - 1
  const afterAnchorIds = new Set(
    nodes.filter((n, idx) => idx > cutoff && n.role !== 'system').map((n) => n.id)
  )
  const nonSystem = nodes.filter((n) => n.role !== 'system')
  if (anchorMode.value === 'fresh') {
    return nonSystem.map((n) => n.id)
  }
  if (anchorMode.value === 'recent2') {
    const inScope = nonSystem.filter((n) => !afterAnchorIds.has(n.id))
    const keepIds = new Set(inScope.slice(-2).map((n) => n.id))
    return nonSystem.filter((n) => !keepIds.has(n.id)).map((n) => n.id)
  }
  const merged = new Set([...prunedNodeIds.value, ...afterAnchorIds])
  return nodes.filter((n) => merged.has(n.id)).map((n) => n.id)
})

// 顶栏紧凑「分叉起点」徽标：裁剪面板在窄屏折叠时，用户仍能看清当前从第几轮分叉。
const anchorTurnNumber = computed(() => {
  const idx = upstreamNodes.value.findIndex((n) => n.id === selectedAnchorNodeId.value)
  return idx >= 0 ? idx + 1 : 0
})

// 分叉起点默认锚定最新一轮；节点列表刷新后若原起点不存在则回退到最新一轮。
watch(
  upstreamNodes,
  (nodes) => {
    if (nodes.length === 0) {
      selectedAnchorNodeId.value = ''
      return
    }
    if (!nodes.some((n) => n.id === selectedAnchorNodeId.value)) {
      selectedAnchorNodeId.value = nodes[nodes.length - 1].id
    }
  },
  { immediate: true }
)

// ==================== 3. 交互操作：默认展示、模型选择与登录意图续接 ====================
function onPrunerUpdate(ids: string[]) {
  anchorMode.value = 'full'
  prunedNodeIds.value = ids
}

// 「设为默认展示」：未登录/登录过期时通过 openAuthModal 的 onSuccess 回调自动续跑，
// 用户登录成功后无需再点一次按钮（登录意图续接模式，全页所有写操作同理）。
async function promoteDefaultNode(nodeId: string) {
  if (!nodeId || promotingNodeId.value) return
  if (isDemoMode.value) {
    statusBanner.value = { type: 'info', text: '示例作品不支持设置默认展示，请从「我的作品」进入自己的作品后再试。' }
    return
  }
  if (!authUser.value) {
    openAuthModal({
      reason: '登录后即可将该模型结果设为作品的默认展示版本。',
      onSuccess: () => {
        void promoteDefaultNode(nodeId)
      }
    })
    return
  }
  promotingNodeId.value = nodeId
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(projectId.value)}`, {
      method: 'PATCH',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ default_node_id: nodeId })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal({
        reason: '登录状态已过期，重新登录后将自动完成设置。',
        onSuccess: () => {
          void promoteDefaultNode(nodeId)
        }
      })
      return
    }
    if (!res.ok || payload?.code !== 0) {
      statusBanner.value = { type: 'error', text: payload?.message || '设置默认展示失败，请稍后重试。' }
      return
    }
    promotedNodeId.value = nodeId
    statusBanner.value = { type: 'info', text: '已将该模型结果设为作品默认展示版本，访客打开详情页将优先看到这一版。' }
  } catch {
    statusBanner.value = { type: 'error', text: '网络异常，设置默认展示未生效，请稍后重试。' }
  } finally {
    promotingNodeId.value = ''
  }
}

const activeContextStats = computed(() => {
  const prunedSet = new Set(effectivePrunedNodeIds.value)
  const kept = upstreamNodes.value.filter((n) => !prunedSet.has(n.id))
  const contextTokens = kept.reduce((sum, n) => sum + (n.tokens || 0), 0)
  const promptTokens = estimateTokens(promptText.value)
  return {
    keptCount: kept.length,
    totalCount: upstreamNodes.value.length,
    totalTokens: contextTokens + promptTokens
  }
})

const selectedOptions = computed(() =>
  MODEL_OPTIONS.filter((item) => selectedModelIds.value.includes(item.id))
)

const isDemoMode = computed(() => !projectId.value || projectId.value === 'demo')
const projectSlug = ref('')
const projectTitle = ref('3D 交互太阳系网页对比')
// 项目归属：仅当 Go 返回 is_owner=true 时才允许把某路结果「设为默认展示」，
// 防止访客在他人作品的实验室里看到无效的写操作入口（服务端仍会二次校验）。
const projectIsOwner = ref(false)
const projectLoading = ref(false)
const battleOpen = ref(false)
const shareUrl = computed(() => {
  if (typeof window === 'undefined') return ''
  if (isDemoMode.value) return `${window.location.origin}/p/solar-system-3d`
  if (projectSlug.value) return `${window.location.origin}/p/${encodeURIComponent(projectSlug.value)}`
  return `${window.location.origin}/studio/${encodeURIComponent(projectId.value)}`
})

const hasCompletedCompare = computed(() =>
  slots.value.some((slot) => slot.metrics !== null || slot.content.trim() !== '' || slot.artifact !== null)
)

const battleModels = computed<BattleCardModel[]>(() => {
  const rankings = judgeResult.value?.model_rankings || []
  const activeSlots = slots.value.filter(
    (slot) => slot.metrics !== null || slot.content.trim() !== '' || slot.artifact !== null
  )
  const sourceSlots = activeSlots.length > 0
    ? activeSlots
    : selectedOptions.value.map((opt, idx) => ({
        slot_id: `slot_${idx}`,
        provider: opt.provider,
        provider_label: opt.provider_label,
        model_name: opt.model_name,
        status: 'idle' as const,
        reasoning: '',
        content: '',
        artifact: null,
        metrics: null,
        error: null
      }))
  return sourceSlots.slice(0, 3).map((slot) => {
    const ranking = rankings.find(
      (item) =>
        (slot.metrics?.assistant_node_id && item.node_id === slot.metrics.assistant_node_id) ||
        item.model_name === slot.model_name
    )
    return {
      model_name: slot.model_name,
      cost_cny: slot.metrics ? slot.metrics.est_cost_cny : null,
      overall_score: ranking ? ranking.overall_score : null,
      dimensions: ranking ? ranking.dimensions : null
    }
  })
})

// ==================== 4. SSE 并发回放（useReplayStream）与对比主流程 ====================
// 出错/中断时把仍在排队或流式中的槽位回收到终态，避免 UI 永远转圈。
function resetPendingSlots(targetStatus: 'idle' | 'error' = 'idle') {
  for (const s of slots.value) {
    if (s.status === 'queued' || s.status === 'streaming') {
      s.status = targetStatus
    }
  }
}

const replay = useReplayStream({
  apiBase: apiBase.value,
  sandboxOrigin: sandboxOrigin.value,
  onUnauthorized: () => {
    resetPendingSlots('idle')
    statusBanner.value = { type: 'warn', text: '请先登录后再发起真实模型并发对比，已填写的提示词会自动保留。' }
    openAuthModal({
      reason: '登录后即可并发运行你的提示词，并排对比多款模型的真实效果与成本。',
      onSuccess: () => {
        void runCompare()
      }
    })
  },
  onInsufficientCredits: (message) => {
    resetPendingSlots('idle')
    statusBanner.value = { type: 'warn', text: message || '平台积分余额不足，请前往「账号与密钥」兑换卡密，或切换为「使用我的 API Key」。' }
  },
  onRateLimited: () => {
    resetPendingSlots('idle')
    statusBanner.value = { type: 'warn', text: '当前已有正在运行的对比任务，请等待完成或点击「停止」。' }
  },
  onHttpError: (_status, code, message) => {
    resetPendingSlots('error')
    if (code === 40101 || code === 40201 || code === 42901) return
    statusBanner.value = { type: 'error', text: message || '发起对比失败，请稍后重试。' }
  },
  onNetworkError: () => {
    resetPendingSlots('error')
    statusBanner.value = { type: 'error', text: '网络连接中断，请检查网络或服务状态后重试。' }
  }
})

function buildInitialSlots(): CompareSlot[] {
  const saved = byok.load()
  return selectedOptions.value.map((opt, idx) => ({
    slot_id: `slot_${idx}`,
    provider: opt.provider,
    provider_label: opt.provider_label,
    model_name: opt.id === 'byok' && saved?.model_name ? saved.model_name : opt.model_name,
    status: 'idle',
    reasoning: '',
    content: '',
    artifact: null,
    metrics: null,
    error: null
  }))
}

function toggleModel(id: string) {
  if (replay.isStreaming.value) return
  const exists = selectedModelIds.value.includes(id)
  if (exists) {
    if (selectedModelIds.value.length <= 1) return
    selectedModelIds.value = selectedModelIds.value.filter((item) => item !== id)
    return
  }
  if (selectedModelIds.value.length >= 3) {
    statusBanner.value = { type: 'warn', text: '最多同时选择 3 个模型进行并发对比。' }
    return
  }
  selectedModelIds.value = [...selectedModelIds.value, id]
}

async function runCompare() {
  statusBanner.value = null
  const prompt = promptText.value.trim()
  if (!prompt) {
    statusBanner.value = { type: 'warn', text: '请输入本轮要对比的提示词。' }
    return
  }
  if (selectedOptions.value.length === 0) {
    statusBanner.value = { type: 'warn', text: '请至少选择 1 个目标模型。' }
    return
  }

  if (isDemoMode.value) {
    // 演示模式：先短暂置为 streaming 再落到 done，模拟真实流式的视觉节奏（无网络请求）。
    const demoSlots = buildDemoShowcaseSlots(selectedOptions.value, byok.load()?.model_name)
    slots.value = demoSlots.map((slot) => ({ ...slot, status: 'streaming' as const }))
    await new Promise((resolve) => setTimeout(resolve, 260))
    slots.value = demoSlots
    judgeResult.value = DEMO_JUDGE_RESULT
    statusBanner.value = {
      type: 'info',
      text: authUser.value
        ? '当前为示例沙盒演示；如需用真实模型对比自定义提示词，请从任意公开作品点「复刻」或先「发布作品」进入专属实验室。'
        : '已为你模拟演示 3 路模型并发对比结果；登录后上传或复刻任意作品，即可发起真实多模型对比。'
    }
    return
  }

  if (!authUser.value) {
    openAuthModal({
      reason: '登录后即可并发运行你的提示词，已填写的内容会自动保留。',
      onSuccess: () => {
        void runCompare()
      }
    })
    return
  }

  const savedByok = byok.load()
  const needsByok = billingMode.value === 'byok' || selectedOptions.value.some((item) => item.id === 'byok')
  if (needsByok && !savedByok) {
    statusBanner.value = { type: 'warn', text: '尚未在本地配置可用的 API Key，请先前往「账号与密钥」填写。' }
    return
  }

  const nextSlots = buildInitialSlots().map((slot) => ({ ...slot, status: 'queued' as const }))
  slots.value = nextSlots

  const byokSlotMap: Record<string, { base_url: string; api_key: string }> = {}
  const targets = nextSlots.map((slot) => {
    const provider = billingMode.value === 'byok' ? 'byok' : slot.provider
    if (provider === 'byok' && savedByok) {
      byokSlotMap[slot.slot_id] = { base_url: savedByok.base_url, api_key: savedByok.api_key }
    }
    return {
      slot_id: slot.slot_id,
      provider,
      model_name: slot.model_name
    }
  })

  // BYOK 密钥按槽位组装成一次性请求头（X-BYOK-Config），只存在于本次请求，绝不写入本地存储或日志。
  const byokHeader = Object.keys(byokSlotMap).length > 0 ? byok.buildByokHeader(byokSlotMap) : ''
  const parentNodeId =
    selectedAnchorNodeId.value ||
    (upstreamNodes.value.length > 0 ? upstreamNodes.value[upstreamNodes.value.length - 1].id : '')

  const findSlot = (slotId: string) => slots.value.find((item) => item.slot_id === slotId)

  const result = await replay.start(
    projectId.value,
    {
      parent_node_id: parentNodeId,
      pruned_node_ids: effectivePrunedNodeIds.value,
      branch_label: branchLabel.value.trim() || 'compare-v1',
      user_prompt: prompt,
      billing_mode: billingMode.value,
      targets
    },
    byokHeader,
    {
      onRunStart: () => {
        for (const s of slots.value) {
          if (s.status === 'queued') s.status = 'streaming'
        }
      },
      onReasoningDelta: (data) => {
        const s = findSlot(data.slot_id)
        if (!s) return
        s.status = 'streaming'
        s.reasoning += data.delta
      },
      onContentDelta: (data) => {
        const s = findSlot(data.slot_id)
        if (!s) return
        s.status = 'streaming'
        s.content += data.delta
      },
      onArtifact: (data) => {
        const s = findSlot(data.slot_id)
        if (!s) return
        s.artifact = {
          artifact_id: data.artifact_id,
          artifact_type: data.artifact_type,
          sandbox_url: data.sandbox_url
        }
      },
      onMetrics: (data) => {
        const s = findSlot(data.slot_id)
        if (!s) return
        s.status = 'done'
        s.metrics = {
          assistant_node_id: data.assistant_node_id,
          token_in: data.token_in,
          token_out: data.token_out,
          ttft_ms: data.ttft_ms,
          latency_ms: data.latency_ms,
          cost_credits: data.cost_credits,
          est_cost_cny: data.est_cost_cny,
          model_filing_no: data.model_filing_no
        }
      },
      onSlotError: (data) => {
        const s = findSlot(data.slot_id)
        if (!s) return
        s.status = 'error'
        s.error = { code: data.code, message: data.message }
      },
      onAllDone: (data) => {
        for (const s of slots.value) {
          if (s.status === 'streaming' || s.status === 'queued') s.status = 'done'
        }
        if (billingMode.value === 'byok') {
          if (authUser.value && data.balance_after > 0) {
            authUser.value.credit_balance = data.balance_after
          }
          statusBanner.value = {
            type: 'info',
            text: `对比完成：成功 ${data.completed_slots.length} 路，失败 ${data.failed_slots.length} 路（走自有密钥，不扣平台积分）。`
          }
        } else {
          if (authUser.value) {
            authUser.value.credit_balance = data.balance_after
          }
          statusBanner.value = {
            type: 'info',
            text: `对比完成：成功 ${data.completed_slots.length} 路，失败 ${data.failed_slots.length} 路，当前余额 ${data.balance_after} 积分。`
          }
        }
        // 真实回放成功后刷新上游节点（保留已填写的提示词与结果），供下一轮迭代继续分叉。
        void loadStudioProject({ preserveDraft: true })
      },
      onAbort: () => {
        for (const s of slots.value) {
          if (s.status === 'streaming' || s.status === 'queued') s.status = 'stopped'
        }
        statusBanner.value = { type: 'warn', text: '已停止生成，已输出内容保留在页面中。' }
      }
    }
  )

  if (result.status === 'error' && !statusBanner.value) {
    statusBanner.value = { type: 'error', text: result.errorMessage || '对比运行失败，请稍后重试。' }
  }
}

function stopCompare() {
  replay.stop()
}

function buildSingleByokHeader(): string {
  const saved = byok.load()
  if (!saved) return ''
  // 槽位名固定为 optimizer：与 Go /optimize/* 接口读取 X-BYOK-Config 的键名对齐。
  return byok.buildByokHeader({ optimizer: { base_url: saved.base_url, api_key: saved.api_key } })
}

function openBattleExport() {
  if (!hasCompletedCompare.value) {
    statusBanner.value = { type: 'warn', text: '请先完成至少一轮模型对比，再导出对比战报长图。' }
    return
  }
  battleOpen.value = true
}

// ==================== 5. AI 优化：提示词压缩与 5 维评分 ====================
async function handleCompress() {
  if (compressLoading.value) return
  if (isDemoMode.value) {
    compressOpen.value = true
    compressLoading.value = false
    compressError.value = ''
    compressResult.value = DEMO_COMPRESS_RESULT
    return
  }
  if (!authUser.value) {
    openAuthModal({
      reason: '登录后即可使用 AI 压缩冗余上下文，生成单轮直出提示词。',
      onSuccess: () => {
        void handleCompress()
      }
    })
    return
  }
  compressOpen.value = true
  compressLoading.value = true
  compressError.value = ''
  compressResult.value = null
  const saved = byok.load()
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (billingMode.value === 'byok' && saved) {
    const hdr = buildSingleByokHeader()
    if (hdr) headers['X-BYOK-Config'] = hdr
  }
  const lastNodeId = upstreamNodes.value.length > 0 ? upstreamNodes.value[upstreamNodes.value.length - 1].id : ''
  // 压缩目标优先取当前分叉起点：与对比主流程的 parent_node_id 口径一致。
  const targetNodeId = selectedAnchorNodeId.value || lastNodeId
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(projectId.value)}/optimize/compress`, {
      method: 'POST',
      credentials: 'include',
      headers,
      body: JSON.stringify({
        target_node_id: targetNodeId,
        mode: billingMode.value,
        model_name: billingMode.value === 'byok' ? (saved?.model_name || selectedOptions.value[0]?.model_name || '') : undefined
      })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      compressOpen.value = false
      openAuthModal({
        reason: '登录后即可使用 AI 压缩冗余上下文。',
        onSuccess: () => {
          void handleCompress()
        }
      })
      return
    }
    if (!res.ok || payload?.code !== 0 || !payload?.data) {
      compressError.value = payload?.message || '当前无法完成压缩，请检查登录状态或模型配置后重试。'
      return
    }
    compressResult.value = payload.data as CompressPayload
  } catch {
    compressError.value = '网络异常，请稍后重试。'
  } finally {
    compressLoading.value = false
  }
}

// 应用压缩结果 = 单轮直出：切到 fresh 并裁掉全部历史节点，防止旧上下文再次混入。
function applyCompressedPrompt(payload: CompressPayload) {
  compressOpen.value = false
  const sysPrefix = payload.optimized_system_prompt?.trim()
    ? `【系统设定】${payload.optimized_system_prompt.trim()}\n\n`
    : ''
  promptText.value = `${sysPrefix}${payload.optimized_user_prompt}`
  anchorMode.value = 'fresh'
  prunedNodeIds.value = upstreamNodes.value.map((n) => n.id)
  branchLabel.value = 'oneshot-v1'
  statusBanner.value = { type: 'info', text: '已载入压缩后的单轮提示词并切换为「从零开始」，点击「开始对比」即可验收。' }
}

// 评分结果渲染后平滑滚动到结果卡，避免用户点完「AI 评分」不知道结果出现在页面下方。
async function scrollToJudgeSummary() {
  await nextTick()
  document.getElementById('studio-judge-summary')?.scrollIntoView({ behavior: 'smooth', block: 'nearest' })
}

async function handleJudge() {
  if (isDemoMode.value) {
    judgeResult.value = DEMO_JUDGE_RESULT
    statusBanner.value = { type: 'info', text: '已展示 3 路示例结果的 5 维 AI 评分与改进建议。' }
    void scrollToJudgeSummary()
    return
  }
  if (!authUser.value) {
    openAuthModal({
      reason: '登录后即可发起 AI 5 维评分与提示词诊断。',
      onSuccess: () => {
        void handleJudge()
      }
    })
    return
  }
  const candidateIds = slots.value
    .map((s) => s.metrics?.assistant_node_id || '')
    .filter(Boolean)
  if (candidateIds.length < 2) {
    statusBanner.value = { type: 'warn', text: '请先至少完成 2 路模型对比，再发起 5 维自动评分。' }
    return
  }
  judging.value = true
  statusBanner.value = null
  const saved = byok.load()
  const headers: Record<string, string> = { 'Content-Type': 'application/json' }
  if (billingMode.value === 'byok') {
    const hdr = buildSingleByokHeader()
    if (hdr) headers['X-BYOK-Config'] = hdr
  }
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(projectId.value)}/optimize/judge`, {
      method: 'POST',
      credentials: 'include',
      headers,
      body: JSON.stringify({
        candidate_node_ids: candidateIds,
        mode: billingMode.value,
        model_name: billingMode.value === 'byok' ? (saved?.model_name || selectedOptions.value[0]?.model_name || '') : undefined
      })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal({
        reason: '登录后即可发起 AI 5 维评分。',
        onSuccess: () => {
          void handleJudge()
        }
      })
      return
    }
    if (!res.ok || payload?.code !== 0 || !payload?.data) {
      statusBanner.value = { type: 'error', text: payload?.message || '自动评分失败，请稍后重试。' }
      return
    }
    judgeResult.value = payload.data
    void scrollToJudgeSummary()
  } catch {
    statusBanner.value = { type: 'error', text: '网络异常，请稍后重试。' }
  } finally {
    judging.value = false
  }
}

// ==================== 6. 项目上下文加载与生命周期 ====================
// preserveDraft=true 用于「对比完成后刷新上游节点」与「登录后重载」：
// 只更新对话树，不清空用户已填写的提示词与已生成的对比结果。
// 模式切换必须彻底重置：演示模式恢复整套演示上下文；真实项目在非 preserveDraft 时
// 清空全部演示残留（对话树/标题/默认展示/评分/裁剪），杜绝「示例上下文串进真实项目」。
async function loadStudioProject(options?: { preserveDraft?: boolean }) {
  const preserveDraft = Boolean(options?.preserveDraft)
  if (isDemoMode.value) {
    upstreamNodes.value = DEMO_UPSTREAM_NODES.map((n) => ({ ...n }))
    projectTitle.value = '3D 交互太阳系网页对比'
    projectSlug.value = ''
    projectIsOwner.value = false
    promotedNodeId.value = ''
    prunedNodeIds.value = []
    anchorMode.value = 'full'
    if (!preserveDraft) promptText.value = DEMO_INITIAL_PROMPT
    slots.value = buildDemoShowcaseSlots(selectedOptions.value, byok.load()?.model_name)
    judgeResult.value = DEMO_JUDGE_RESULT
    return
  }
  projectLoading.value = true
  if (!preserveDraft) {
    upstreamNodes.value = []
    projectTitle.value = '对比实验室'
    projectSlug.value = ''
    projectIsOwner.value = false
    promotedNodeId.value = ''
    judgeResult.value = null
    prunedNodeIds.value = []
    anchorMode.value = 'full'
    promptText.value = ''
    slots.value = buildInitialSlots()
  }
  try {
    const res = await fetch(`${apiBase.value}/v1/public/projects/${encodeURIComponent(projectId.value)}`, {
      credentials: 'include'
    })
    if (!res.ok) {
      // 所有非 2xx 都必须给出可见反馈与恢复入口，绝不静默返回留下空工作台。
      if ((res.status === 404 || res.status === 401 || res.status === 403) && !authUser.value) {
        statusBanner.value = {
          type: 'warn',
          text: '该作品为私密草稿或需登录后查看，请登录创作者账号继续实验。',
          action: 'auth'
        }
      } else if (res.status === 404 || res.status === 403) {
        statusBanner.value = {
          type: 'error',
          text: '未找到该作品或你暂无访问权限，请返回「我的作品」重新选择，或点击重新加载。',
          action: 'reload'
        }
      } else {
        statusBanner.value = {
          type: 'error',
          text: `加载作品上下文失败（HTTP ${res.status}），服务可能暂时不可用，请点击重新加载。`,
          action: 'reload'
        }
      }
      return
    }
    const payload = await res.json().catch(() => null)
    if (!payload || payload.code !== 0 || !payload.data) {
      statusBanner.value = {
        type: 'error',
        text: payload?.message || '作品上下文返回异常，请点击重新加载。',
        action: 'reload'
      }
      return
    }
    if (typeof payload.data.title === 'string' && payload.data.title.trim()) {
      projectTitle.value = payload.data.title.trim()
    }
    if (typeof payload.data.slug === 'string' && payload.data.slug.trim()) {
      projectSlug.value = payload.data.slug.trim()
    }
    if (typeof payload.data.default_node_id === 'string') {
      promotedNodeId.value = payload.data.default_node_id
    }
    projectIsOwner.value = payload.data.is_owner === true
    const nodes = payload.data.conversation_nodes ?? payload.data.nodes
    if (Array.isArray(nodes) && nodes.length > 0) {
      upstreamNodes.value = nodes.slice(-20).map((n: Record<string, unknown>, idx: number) => {
        const content = typeof n.content === 'string' ? n.content : ''
        return {
          id: typeof n.id === 'string' ? n.id : `node-${idx}`,
          role: typeof n.role === 'string' ? n.role : 'user',
          branch_label: typeof n.branch_label === 'string' ? n.branch_label : 'main',
          label: typeof n.model_name === 'string' && n.model_name ? n.model_name : `第 ${idx + 1} 轮`,
          preview: summarizeNodeContent(content, 80),
          tokens: typeof n.token_out === 'number' && n.token_out > 0 ? n.token_out : estimateTokens(content)
        }
      })
    }
  } catch {
    statusBanner.value = { type: 'error', text: '网络异常，加载作品上下文失败，请点击重新加载。', action: 'reload' }
  } finally {
    projectLoading.value = false
  }
}

// 状态横幅内联恢复动作：登录（带登录成功后自动重载）或原地重新加载。
function onBannerAction() {
  if (!statusBanner.value) return
  if (statusBanner.value.action === 'auth') {
    openAuthModal({
      reason: '登录后即可加载该作品的上游对话上下文，继续对比实验。',
      onSuccess: () => {
        statusBanner.value = null
        void loadStudioProject({ preserveDraft: true })
      }
    })
    return
  }
  statusBanner.value = null
  void loadStudioProject({ preserveDraft: true })
}

// 登录成功（从未登录 → 已登录）后自动重载私有草稿上下文，保留用户已填写内容。
watch(authUser, (user, prevUser) => {
  if (user && !prevUser && !isDemoMode.value) {
    statusBanner.value = null
    void loadStudioProject({ preserveDraft: true })
  }
})

watch(projectId, () => {
  statusBanner.value = null
  projectSlug.value = ''
  void loadStudioProject({ preserveDraft: false })
})

onMounted(() => {
  byokSaved.value = Boolean(byok.load())
  void loadStudioProject()
})
</script>

<template>
  <div class="mx-auto w-full max-w-7xl px-4 py-6 sm:px-6 lg:px-8 xl:max-w-[1400px]">
    <div class="mb-5 flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <h1 class="text-xl font-bold tracking-tight text-[#18181B]">对比实验室</h1>
        <span
          v-if="branchLabel && branchLabel !== 'compare-v1' && branchLabel !== 'main'"
          class="fc-badge bg-[#F2F1ED] text-[#52525B]"
        >{{ branchLabel }}</span>
        <span
          v-if="anchorTurnNumber > 0"
          class="fc-num fc-badge border border-[#E5484D]/25 bg-[#FFF5F5] text-[#BE123C]"
        >
          分叉起点：第 {{ anchorTurnNumber }} 轮
        </span>
        <InfoHint text="从任意历史轮次分叉，裁剪冗余上下文后并发运行最多 3 个模型并排对比效果与花费。" />
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <NuxtLink
          v-if="projectSlug"
          :to="`/p/${encodeURIComponent(projectSlug)}`"
          class="fc-btn fc-btn-secondary fc-btn-sm"
        >
          作品详情
        </NuxtLink>
        <span
          v-else-if="isDemoMode"
          class="fc-badge bg-[#FEF3C7] text-[#92400E]"
        >
          可交互示例
        </span>
        <button
          type="button"
          class="fc-btn fc-btn-secondary fc-btn-sm"
          :disabled="!hasCompletedCompare"
          @click="openBattleExport"
        >
          导出战报
        </button>
        <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm" :disabled="judging || replay.isStreaming.value" @click="handleJudge">
          {{ judging ? '评分中…' : 'AI 评分' }}
        </button>
        <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm" :disabled="compressLoading || replay.isStreaming.value" @click="handleCompress">
          {{ compressLoading ? '压缩中…' : '压缩提示词' }}
        </button>
      </div>
    </div>

    <div
      v-if="projectLoading"
      class="mb-4 rounded-[6px] border border-black/[0.07] bg-white px-3.5 py-2.5 text-xs text-[#71717A]"
      role="status"
    >
      正在加载作品上游对话上下文…
    </div>

    <div
      v-if="statusBanner"
      class="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-[6px] border px-3.5 py-2.5 text-xs"
      :class="{
        'border-[#BBF7D0] bg-[#ECFDF5] text-[#166534]': statusBanner.type === 'info',
        'border-[#F3DFA8] bg-[#FFFBEB] text-[#92400E]': statusBanner.type === 'warn',
        'border-[#FECACA] bg-[#FEF2F2] text-[#991B1B]': statusBanner.type === 'error'
      }"
      role="status"
    >
      <span class="min-w-0 flex-1">{{ statusBanner.text }}</span>
      <button
        v-if="statusBanner.action"
        type="button"
        class="fc-btn fc-btn-secondary fc-btn-sm shrink-0"
        :disabled="projectLoading"
        @click="onBannerAction"
      >
        {{ statusBanner.action === 'auth' ? '登录账号' : projectLoading ? '加载中…' : '重新加载' }}
      </button>
    </div>

    <button
      type="button"
      class="mb-3 flex w-full items-center justify-between gap-2 rounded-[6px] border border-black/[0.08] bg-white px-3.5 py-2.5 text-xs font-semibold text-[#52525B] transition-colors hover:bg-[#FAF9F6] lg:hidden"
      :aria-expanded="prunerOpen"
      @click="prunerOpen = !prunerOpen"
    >
      <span>{{ prunerOpen ? '收起上游对话裁剪' : '展开上游对话裁剪（' + upstreamNodes.length + ' 轮）' }}</span>
      <span class="fc-num inline-flex items-center gap-1 text-[11px] text-[#8A8A8A]">
        {{ upstreamNodes.length }}
        <svg
          class="h-3.5 w-3.5 transition-transform"
          :class="prunerOpen ? 'rotate-180' : ''"
          viewBox="0 0 20 20"
          fill="currentColor"
          aria-hidden="true"
        >
          <path fill-rule="evenodd" d="M5.23 7.21a.75.75 0 011.06.02L10 11.06l3.71-3.83a.75.75 0 111.08 1.04l-4.25 4.39a.75.75 0 01-1.08 0L5.21 8.27a.75.75 0 01.02-1.06z" clip-rule="evenodd" />
        </svg>
      </span>
    </button>

    <div class="grid gap-4 lg:grid-cols-[256px_minmax(0,1fr)]">
      <div :class="prunerOpen ? 'block' : 'hidden lg:block'" class="min-w-0">
        <ContextPruner
          :model-value="effectivePrunedNodeIds"
          :nodes="upstreamNodes"
          :disabled="replay.isStreaming.value"
          :anchor-node-id="selectedAnchorNodeId"
          @update:model-value="onPrunerUpdate"
          @select-anchor="selectedAnchorNodeId = $event"
        />
      </div>

      <div class="min-w-0 space-y-4">
        <section class="fc-card p-4 sm:p-5">
          <div class="mb-3.5 flex flex-wrap items-center gap-2">
            <span class="mr-1 text-xs font-semibold text-[#52525B]">选择模型（最多 3 个）</span>
            <button
              v-for="opt in MODEL_OPTIONS"
              :key="opt.id"
              type="button"
              class="fc-btn fc-btn-sm"
              :class="selectedModelIds.includes(opt.id) ? '!border-[#E5484D] !bg-[#FFF5F5] !text-[#BE123C] ring-1 ring-[#E5484D]/20' : 'fc-btn-secondary'"
              :aria-pressed="selectedModelIds.includes(opt.id)"
              :disabled="replay.isStreaming.value"
              @click="toggleModel(opt.id)"
            >
              <ModelCostBadge :model-name="opt.model_name" />
              <span>{{ opt.label }}</span>
            </button>
          </div>

          <div class="fc-subpanel mb-3.5 flex flex-wrap items-center justify-between gap-2 px-3 py-2 text-[11px]">
            <div class="flex flex-wrap items-center gap-1.5">
              <span class="font-semibold text-[#52525B]">上下文范围</span>
              <button
                v-for="mode in ANCHOR_MODES"
                :key="mode.id"
                type="button"
                class="rounded-[5px] px-2.5 py-0.5 transition-colors"
                :class="anchorMode === mode.id
                  ? 'bg-white font-semibold text-[#18181B] shadow-sm'
                  : 'text-[#52525B] hover:text-[#18181B]'"
                :aria-pressed="anchorMode === mode.id"
                :disabled="replay.isStreaming.value"
                @click="anchorMode = mode.id"
              >
                {{ mode.label }}
              </button>
            </div>
            <div class="flex flex-wrap items-center gap-2 text-[#52525B]">
              <span v-if="billingMode === 'byok'" class="rounded-[4px] bg-[#ECFDF5] px-1.5 py-0.5 font-medium text-[#15803D]">
                自有密钥（不扣积分）
              </span>
              <span class="fc-num">
                携带 <strong>{{ activeContextStats.keptCount }}/{{ activeContextStats.totalCount }}</strong> 轮，约 <strong>{{ activeContextStats.totalTokens }}</strong> Token
              </span>
            </div>
          </div>

          <label class="block text-xs font-semibold text-[#18181B]" for="studio-prompt">
            本轮提示词
          </label>
          <textarea
            id="studio-prompt"
            v-model="promptText"
            rows="3"
            class="fc-textarea mt-1.5 w-full"
            placeholder="输入想让多个模型同时执行的提示词…"
            :disabled="replay.isStreaming.value"
          ></textarea>

          <div class="mt-3.5 flex flex-wrap items-center justify-between gap-3 border-t border-black/[0.06] pt-3.5">
            <p class="text-[11.5px] text-[#8A8A93]">
              已选 <strong class="fc-num text-[#18181B]">{{ selectedModelIds.length }}</strong> 个模型并发运行，结果将在下方并排呈现
            </p>
            <div class="flex flex-wrap items-center gap-2">
              <select
                v-model="billingMode"
                class="fc-select !w-auto !py-1.5 text-xs"
                :disabled="replay.isStreaming.value"
                aria-label="选择计费方式"
              >
                <option value="credits">使用余额积分</option>
                <option value="byok">使用我的 API Key{{ byokSaved ? '（已配置）' : '（未配置）' }}</option>
              </select>

              <button
                v-if="!replay.isStreaming.value"
                type="button"
                class="fc-btn fc-btn-primary fc-btn-sm px-4 py-1.5"
                @click="runCompare"
              >
                开始对比
              </button>
              <button
                v-else
                type="button"
                class="fc-btn fc-btn-sm !border-[#DC2626] !bg-[#DC2626] !text-white px-4 py-1.5"
                @click="stopCompare"
              >
                停止生成
              </button>
            </div>
          </div>
        </section>

        <CompareGrid
          :slots="slots"
          :sandbox-origin="sandboxOrigin"
          :can-promote="!isDemoMode && projectIsOwner"
          :promoted-node-id="promotedNodeId"
          @promote="promoteDefaultNode"
        />

        <section v-if="judgeResult" id="studio-judge-summary" class="fc-card scroll-mt-20 p-4">
          <div class="mb-3 flex flex-wrap items-center justify-between gap-2 border-b border-[#E8E8E8] pb-2">
            <h2 class="text-sm font-bold text-[#222222]">5 维自动评分结果</h2>
            <span v-if="judgeResult.battle_card_headline" class="fc-badge bg-[#ECFDF5] text-[#166534]">
              {{ judgeResult.battle_card_headline }}
            </span>
          </div>
          <div class="grid gap-3 md:grid-cols-3">
            <article
              v-for="item in judgeResult.model_rankings"
              :key="item.node_id"
              class="fc-subpanel p-3 text-xs"
            >
              <div class="mb-2 flex items-center justify-between gap-2">
                <ModelCostBadge :model-name="item.model_name" />
                <span class="fc-num font-bold text-[#16A34A]">{{ Number(item.overall_score).toFixed(1) }} 分</span>
              </div>
              <p class="leading-relaxed text-[#606060]">{{ item.verdict }}</p>
            </article>
          </div>
          <div v-if="judgeResult.prompt_diagnosis?.suggested_prompt_diff" class="mt-3 rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-3 text-xs text-[#606060]">
            <strong class="text-[#222222]">改进建议：</strong>{{ judgeResult.prompt_diagnosis.suggested_prompt_diff }}
          </div>
        </section>
      </div>
    </div>

    <OptimizeDrawer
      :open="compressOpen"
      :loading="compressLoading"
      :error="compressError"
      :result="compressResult"
      @close="compressOpen = false"
      @apply="applyCompressedPrompt"
    />

    <BattleCardExporter
      :open="battleOpen"
      :title="projectTitle"
      :models="battleModels"
      :share-url="shareUrl"
      @close="battleOpen = false"
    />
  </div>
</template>
