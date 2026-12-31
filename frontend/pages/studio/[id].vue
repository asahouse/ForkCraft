<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { useAuthModal } from '~/composables/useAuth'
import { useByok } from '~/composables/useByok'
import { useReplayStream } from '~/composables/useReplayStream'
import { estimateTokens, summarizeNodeContent } from '~/utils/studio'
import type { CompareSlot, StudioTreeNode } from '~/utils/studio'

const route = useRoute()
const config = useRuntimeConfig()
const { openAuthModal } = useAuthModal()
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
const selectedModelIds = ref<string[]>(['deepseek-v3', 'qwen-max', 'doubao-pro'])
const billingMode = ref<'credits' | 'byok'>('credits')
const branchLabel = ref('compare-v1')
const promptText = ref('请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放、手机 375px 无横向滚动条，并在右上角提供重置视角按钮。')
const statusBanner = ref<{ type: 'info' | 'warn' | 'error'; text: string } | null>(null)
const slots = ref<CompareSlot[]>([])
const byokSaved = ref(false)

const selectedOptions = computed(() =>
  MODEL_OPTIONS.filter((item) => selectedModelIds.value.includes(item.id))
)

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
      pruned_node_ids: prunedNodeIds.value,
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
        statusBanner.value = {
          type: 'info',
          text: `对比完成：成功 ${data.completed_slots.length} 路，失败 ${data.failed_slots.length} 路，当前余额 ${data.balance_after} 积分。`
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
    const nodes = payload?.data?.nodes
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
  <div class="mx-auto max-w-[1440px] px-5 py-6">
    <div class="mb-4 flex flex-wrap items-center justify-between gap-3">
      <div>
        <div class="flex flex-wrap items-center gap-2">
          <h1 class="text-xl font-black text-[#222222]">对比实验室</h1>
          <span class="fc-badge fc-num bg-[#F4F4F4] text-[#606060]">{{ branchLabel }}</span>
        </div>
        <p class="mt-1 text-xs text-[#606060]">
          从任意历史轮次分叉，勾选剔除冗余对话后，并发运行最多 3 个模型并排对比效果与花费。
        </p>
      </div>
      <div class="flex items-center gap-2">
        <NuxtLink to="/settings" class="fc-btn fc-btn-sm">配置我的 API Key</NuxtLink>
        <NuxtLink to="/" class="fc-btn fc-btn-sm">返回发现页</NuxtLink>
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

    <div class="grid gap-4 lg:grid-cols-[280px_minmax(0,1fr)]">
      <ContextPruner
        v-model="prunedNodeIds"
        :nodes="upstreamNodes"
        :disabled="replay.isStreaming.value"
      />

      <main class="min-w-0 space-y-4">
        <section class="fc-card p-4">
          <div class="mb-3 flex flex-wrap items-center justify-between gap-3">
            <div class="flex flex-wrap items-center gap-2">
              <span class="text-xs font-bold text-[#606060]">选择模型（最多 3 个）：</span>
              <button
                v-for="opt in MODEL_OPTIONS"
                :key="opt.id"
                type="button"
                class="fc-btn fc-btn-sm"
                :class="selectedModelIds.includes(opt.id) ? '!border-[#FA5C5C] !bg-[#FFF0F0] !text-[#FA5C5C]' : ''"
                :disabled="replay.isStreaming.value"
                @click="toggleModel(opt.id)"
              >
                <ModelCostBadge :model-name="opt.model_name" />
                <span>{{ opt.label }}</span>
              </button>
            </div>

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
                class="fc-btn fc-btn-primary fc-btn-sm"
                @click="runCompare"
              >
                并发运行
              </button>
              <button
                v-else
                type="button"
                class="fc-btn fc-btn-sm !border-[#DC2626] !bg-[#DC2626] !text-white"
                @click="stopCompare"
              >
                停止生成
              </button>
            </div>
          </div>

          <label class="block text-xs font-bold text-[#222222]" for="studio-prompt">
            本轮提示词
          </label>
          <textarea
            id="studio-prompt"
            v-model="promptText"
            rows="3"
            class="fc-textarea mt-1.5"
            placeholder="输入要让多个模型同时对比执行的提示词..."
            :disabled="replay.isStreaming.value"
          ></textarea>
        </section>

        <CompareGrid :slots="slots" :sandbox-origin="sandboxOrigin" />
      </main>
    </div>
  </div>
</template>
