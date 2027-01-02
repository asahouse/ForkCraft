<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useAuthModal } from '~/composables/useAuth'
import { useByok } from '~/composables/useByok'
import { useReplayStream } from '~/composables/useReplayStream'
import { estimateTokens, summarizeNodeContent } from '~/utils/studio'
import type { CompareSlot, StudioTreeNode } from '~/utils/studio'
import type { CompressPayload } from '~/components/OptimizeDrawer.vue'
import type { BattleCardModel } from '~/components/BattleCardExporter.vue'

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

const upstreamNodes = ref<StudioTreeNode[]>([
  { id: 'node-1', role: 'user', branch_label: 'main', label: '初始需求', preview: '请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放。', tokens: estimateTokens('请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放。') },
  { id: 'node-2', role: 'assistant', branch_label: 'main', label: '第 1 版草稿', preview: '已生成基础椭圆轨道与行星公转动画，引入了外部脚本依赖。', tokens: estimateTokens('已生成基础椭圆轨道与行星公转动画，引入了外部脚本依赖。') + 640 },
  { id: 'node-3', role: 'user', branch_label: 'main', label: '修复问题', preview: '刚才外部依赖无法加载，请改成零依赖单文件版本并适配 375px 手机屏幕。', tokens: estimateTokens('刚才外部依赖无法加载，请改成零依赖单文件版本并适配 375px 手机屏幕。') }
])

const prunedNodeIds = ref<string[]>([])
const prunerOpen = ref(false)
const anchorMode = ref<'full' | 'recent2' | 'fresh'>('full')
const selectedModelIds = ref<string[]>(['deepseek-v3', 'qwen-max', 'doubao-pro'])
const billingMode = ref<'credits' | 'byok'>('credits')
const branchLabel = ref('compare-v1')
const promptText = ref('请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放、手机 375px 无横向滚动条，并在右上角提供重置视角按钮。')
const statusBanner = ref<{ type: 'info' | 'warn' | 'error'; text: string } | null>(null)
const slots = ref<CompareSlot[]>([])
const byokSaved = ref(false)

const compressOpen = ref(false)
const compressLoading = ref(false)
const compressError = ref('')
const compressResult = ref<CompressPayload | null>(null)

const judging = ref(false)
const judgeResult = ref<{
  winner_node_id: string
  battle_card_headline: string
  prompt_diagnosis?: { weaknesses?: string[]; suggested_prompt_diff?: string }
  model_rankings: Array<{
    node_id: string
    model_name: string
    overall_score: number
    dimensions: Record<string, number>
    verdict: string
  }>
} | null>(null)

const effectivePrunedNodeIds = computed<string[]>(() => {
  const nodes = upstreamNodes.value
  if (anchorMode.value === 'fresh') {
    return nodes.filter((n) => n.role !== 'system').map((n) => n.id)
  }
  if (anchorMode.value === 'recent2') {
    const nonSystem = nodes.filter((n) => n.role !== 'system')
    const keepIds = new Set(nonSystem.slice(-2).map((n) => n.id))
    return nonSystem.filter((n) => !keepIds.has(n.id)).map((n) => n.id)
  }
  return prunedNodeIds.value
})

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

const projectTitle = ref('AI 对话作品对比')
const battleOpen = ref(false)
const shareUrl = computed(() => {
  if (typeof window === 'undefined') return ''
  return `${window.location.origin}/studio/${encodeURIComponent(projectId.value || 'demo')}`
})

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

const replay = useReplayStream({
  apiBase: apiBase.value,
  sandboxOrigin: sandboxOrigin.value,
  onUnauthorized: () => {
    statusBanner.value = { type: 'warn', text: '请先登录后再发起多模型并发对比。' }
    openAuthModal()
  },
  onInsufficientCredits: (message) => {
    statusBanner.value = { type: 'warn', text: message || '平台积分余额不足，请前往「账号与密钥」兑换卡密，或切换为「使用我的 API Key」。' }
  },
  onRateLimited: () => {
    statusBanner.value = { type: 'warn', text: '当前已有正在运行的对比任务，请等待完成或点击「停止」。' }
  },
  onHttpError: (_status, code, message) => {
    if (code === 40101 || code === 40201 || code === 42901) return
    statusBanner.value = { type: 'error', text: message || '发起对比失败，请稍后重试。' }
  },
  onNetworkError: () => {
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

  const byokHeader = Object.keys(byokSlotMap).length > 0 ? byok.buildByokHeader(byokSlotMap) : ''
  const parentNodeId = upstreamNodes.value.length > 0 ? upstreamNodes.value[upstreamNodes.value.length - 1].id : ''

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
  return byok.buildByokHeader({ optimize: { base_url: saved.base_url, api_key: saved.api_key } })
}

async function handleCompress() {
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
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(projectId.value)}/optimize/compress`, {
      method: 'POST',
      credentials: 'include',
      headers,
      body: JSON.stringify({ target_node_id: lastNodeId, mode: billingMode.value })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      compressOpen.value = false
      openAuthModal()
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

function applyCompressedPrompt(payload: CompressPayload) {
  compressOpen.value = false
  promptText.value = payload.optimized_user_prompt
  prunedNodeIds.value = upstreamNodes.value.map((n) => n.id)
  branchLabel.value = 'oneshot-v1'
  statusBanner.value = { type: 'info', text: '已载入压缩后的单轮提示词并剔除历史冗余轮次，点击「并发运行」即可验收。' }
}

async function handleJudge() {
  const candidateIds = slots.value
    .map((s) => s.metrics?.assistant_node_id || '')
    .filter(Boolean)
  if (candidateIds.length < 2) {
    statusBanner.value = { type: 'warn', text: '请先至少完成 2 路模型对比，再发起 5 维自动评分。' }
    return
  }
  judging.value = true
  statusBanner.value = null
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
      body: JSON.stringify({ candidate_node_ids: candidateIds, mode: billingMode.value })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0 || !payload?.data) {
      statusBanner.value = { type: 'error', text: payload?.message || '自动评分失败，请稍后重试。' }
      return
    }
    judgeResult.value = payload.data
  } catch {
    statusBanner.value = { type: 'error', text: '网络异常，请稍后重试。' }
  } finally {
    judging.value = false
  }
}

onMounted(async () => {
  byokSaved.value = Boolean(byok.load())
  slots.value = buildInitialSlots()

  // 尝试从公开详情接口拉取当前项目真实上游节点（失败时保留示例节点方便预览）
  if (!projectId.value || projectId.value === 'demo') return
  try {
    const res = await fetch(`${apiBase.value}/v1/public/projects/${encodeURIComponent(projectId.value)}`, {
      credentials: 'include'
    })
    if (!res.ok) return
    const payload = await res.json()
    if (typeof payload?.data?.title === 'string' && payload.data.title.trim()) {
      projectTitle.value = payload.data.title.trim()
    }
    const nodes = payload?.data?.conversation_nodes ?? payload?.data?.nodes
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
    // 忽略读取失败，保留默认上游节点
  }
})
</script>

<template>
  <div class="mx-auto w-full max-w-7xl px-4 py-6 sm:px-6 lg:px-8">
    <div class="mb-5 flex flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-2">
        <h1 class="text-xl font-bold tracking-tight text-[#18181B]">对比实验室</h1>
        <span
          v-if="branchLabel && branchLabel !== 'compare-v1' && branchLabel !== 'main'"
          class="fc-badge bg-[#F2F1ED] text-[#52525B]"
        >{{ branchLabel }}</span>
        <InfoHint text="从任意历史轮次分叉，裁剪冗余上下文后并发运行最多 3 个模型并排对比效果与花费。" />
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm" @click="battleOpen = true">
          导出战报
        </button>
        <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm" :disabled="judging || replay.isStreaming.value" @click="handleJudge">
          {{ judging ? '评分中…' : 'AI 评分' }}
        </button>
        <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm" :disabled="replay.isStreaming.value" @click="handleCompress">
          压缩提示词
        </button>
      </div>
    </div>

    <div
      v-if="statusBanner"
      class="mb-4 rounded-[3px] border px-3.5 py-2.5 text-xs"
      :class="{
        'border-[#BBF7D0] bg-[#ECFDF5] text-[#166534]': statusBanner.type === 'info',
        'border-[#F3DFA8] bg-[#FFFBEB] text-[#92400E]': statusBanner.type === 'warn',
        'border-[#FECACA] bg-[#FEF2F2] text-[#991B1B]': statusBanner.type === 'error'
      }"
      role="status"
    >
      {{ statusBanner.text }}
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

    <div class="grid gap-4 lg:grid-cols-[280px_minmax(0,1fr)]">
      <div :class="prunerOpen ? 'block' : 'hidden lg:block'" class="min-w-0">
        <ContextPruner
          v-model="prunedNodeIds"
          :nodes="upstreamNodes"
          :disabled="replay.isStreaming.value"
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
                v-for="mode in [
                  { id: 'full', label: '承接全文' },
                  { id: 'recent2', label: '最近 2 轮' },
                  { id: 'fresh', label: '从零开始' }
                ]"
                :key="mode.id"
                type="button"
                class="rounded-[5px] px-2.5 py-0.5 transition-colors"
                :class="anchorMode === mode.id
                  ? 'bg-white font-semibold text-[#18181B] shadow-sm'
                  : 'text-[#52525B] hover:text-[#18181B]'"
                :disabled="replay.isStreaming.value"
                @click="anchorMode = mode.id as any"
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

        <CompareGrid :slots="slots" :sandbox-origin="sandboxOrigin" />

        <section v-if="judgeResult" class="fc-card p-4">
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
