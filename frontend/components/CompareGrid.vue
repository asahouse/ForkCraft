<script setup lang="ts">
// 模块职责：多模型并排对比网格——效果预览 / 源码 Diff / 文字评述三视图，附耗时/Token/成本指标与「设为默认展示」入口。
// 渲染模式：仅用于 /studio/** 工作台（routeRules 已设 ssr:false），纯 SPA 组件；
//   可使用 setTimeout 等浏览器能力，但定时器仍在 onBeforeUnmount 中显式清理。
// 关键数据流：props.slots（由 SSE 流驱动更新的 CompareSlot 数组）、sandboxOrigin、canPromote/promotedNodeId 输入；
//   emit('promote', nodeId) 输出，实际的持久化与计费由父页面调用 Go 接口完成，本组件不改数据。
// 安全边界：预览 URL 必须通过 validateSandboxUrl 校验（https + 指定沙盒 origin 白名单）才会交给 SandboxFrame；
//   校验失败渲染红色阻断提示，绝不加载来源不明的 iframe。
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { validateSandboxUrl } from '~/composables/useReplayStream'
import { formatModelDisplayName } from '~/utils/models'
import { buildLineDiff, splitNarrativeAndCode } from '~/utils/studio'
import type { CompareSlot, DiffRow, SlotStatus } from '~/utils/studio'

// ==================== 1. 常量与视图定义 ====================
type ViewMode = 'preview' | 'diff' | 'text'

// Diff 行数上限：超长代码全量逐行对比会拖垮渲染，超出部分截断并在模板中明示提示。
const DIFF_ROW_LIMIT = 500

const props = withDefaults(
  defineProps<{
    slots: CompareSlot[]
    sandboxOrigin: string
    canPromote?: boolean
    promotedNodeId?: string
  }>(),
  {
    canPromote: false,
    promotedNodeId: ''
  }
)

// 「设为默认展示」门槛：模板中按钮仅在 canPromote（父页面判定的项目归属/登录权限）
// 且该列 metrics.assistant_node_id 存在（Go 已把该模型输出落库为对话节点）时才渲染；
// 二者缺一则整段隐藏。这里只发 promote 事件，权限与落库的最终裁决都在服务端。
const emit = defineEmits<{
  (e: 'promote', nodeId: string): void
}>()

const viewMode = ref<ViewMode>('preview')

// 每个 slot 独立维护六态状态机：idle→queued→streaming→done/error/stopped。
// 单路模型失败只改自己 slot 的 status/error，其余列照常流式输出（对应后端「单路失败不传染」铁律）。
const STATUS_LABEL: Record<SlotStatus, string> = {
  idle: '待运行',
  queued: '排队中',
  streaming: '生成中',
  done: '已完成',
  error: '生成失败',
  stopped: '已停止'
}

const STATUS_CLASS: Record<SlotStatus, string> = {
  idle: 'bg-[#F4F4F4] text-[#858585]',
  queued: 'bg-[#EEF2FF] text-[#4338CA]',
  streaming: 'bg-[#FFF1F1] text-[#FA5C5C]',
  done: 'bg-[#ECFDF5] text-[#166534]',
  error: 'bg-[#FEF2F2] text-[#B91C1C]',
  stopped: 'bg-[#FFF9E8] text-[#946200]'
}

const VIEW_TABS: Array<{ key: ViewMode; label: string; hint: string }> = [
  { key: 'preview', label: '效果预览', hint: '作品可运行后在此直接体验实际效果' },
  { key: 'diff', label: '源码对比', hint: '以首列为基准逐行标注新增与删除的代码行' },
  { key: 'text', label: '文字评述', hint: '查看模型输出的方案说明与修改思路' }
]

function displayModelName(name: string): string {
  return formatModelDisplayName(name)
}

// ==================== 2. 列布局与状态渲染 ====================
// 列头统一为固定高度两行（模型名+状态 / 服务商+优胜徽章），指标、思考过程与错误信息
// 一律移到预览区下方——保证各列 iframe 顶部在任意状态下像素级对齐。
// 响应式列数：1 列独占；2 列大屏并排；3 列中屏两列、大屏三列；小屏一律纵向堆叠保证可读。
const gridClass = computed(() => {
  if (props.slots.length <= 1) return 'grid-cols-1'
  if (props.slots.length === 2) return 'grid-cols-1 lg:grid-cols-2'
  return 'grid-cols-1 md:grid-cols-2 lg:grid-cols-3'
})

function statusLabel(status: SlotStatus): string {
  return STATUS_LABEL[status] || '待运行'
}

// 状态圆点：进行中（排队/流式）用脉冲动画传达「活着」，终态用固定色区分成功/失败/停止。
function statusDotClass(status: SlotStatus): string {
  if (status === 'streaming' || status === 'queued') return 'bg-[#FA5C5C] animate-pulse'
  if (status === 'done') return 'bg-[#16A34A]'
  if (status === 'error') return 'bg-[#DC2626]'
  if (status === 'stopped') return 'bg-[#D9A441]'
  return 'bg-[#B0B0B0]'
}

// ==================== 3. 指标与优胜徽章 ====================
// 只有已拿到 metrics 的列参与「成本最低/最快」评比；不足两列或所有值相同（max<=min）时
// 不产生优胜者，避免并列或无意义场景下出现误导性徽章。
const metricSlots = computed(() => props.slots.filter((slot) => slot.metrics !== null))

const cheapestSlotId = computed(() => {
  if (metricSlots.value.length < 2) return ''
  const costs = metricSlots.value.map((slot) => slot.metrics?.est_cost_cny ?? 0)
  const min = Math.min(...costs)
  const max = Math.max(...costs)
  if (max <= min) return ''
  const winner = metricSlots.value.find((slot) => (slot.metrics?.est_cost_cny ?? 0) === min)
  return winner ? winner.slot_id : ''
})

const fastestSlotId = computed(() => {
  if (metricSlots.value.length < 2) return ''
  const latencies = metricSlots.value.map((slot) => slot.metrics?.latency_ms ?? 0)
  const min = Math.min(...latencies)
  const max = Math.max(...latencies)
  if (max <= min) return ''
  const winner = metricSlots.value.find((slot) => (slot.metrics?.latency_ms ?? 0) === min)
  return winner ? winner.slot_id : ''
})

function isCheapest(slot: CompareSlot): boolean {
  return Boolean(cheapestSlotId.value) && slot.slot_id === cheapestSlotId.value
}

function isFastest(slot: CompareSlot): boolean {
  return Boolean(fastestSlotId.value) && slot.slot_id === fastestSlotId.value
}

function formatDuration(ms: number | null | undefined): string {
  if (ms === null || ms === undefined || !Number.isFinite(ms) || ms < 0) return '—'
  if (ms < 1000) return `${Math.round(ms)} ms`
  return `${(ms / 1000).toFixed(2)} s`
}

function formatTokens(slot: CompareSlot): string {
  if (!slot.metrics) return '—'
  return `${slot.metrics.token_in} / ${slot.metrics.token_out}`
}

// 思考过程字数用 Array.from 按码点统计，与中文直觉一致（不受代理对影响）。
function reasoningLength(slot: CompareSlot): number {
  return slot.reasoning ? Array.from(slot.reasoning).length : 0
}

// 思考过程折叠态：summary 的 aria-expanded 与 details.open 保持同步（读屏可感知）。
const reasoningOpenIds = ref<Set<string>>(new Set())

function onReasoningToggle(slotId: string, event: Event) {
  const open = Boolean((event.target as HTMLDetailsElement | null)?.open)
  const next = new Set(reasoningOpenIds.value)
  if (open) next.add(slotId)
  else next.delete(slotId)
  reasoningOpenIds.value = next
}

function placeholderText(slot: CompareSlot): string {
  if (slot.status === 'idle') return '点击上方「开始对比」，这里会实时呈现生成结果。'
  if (slot.status === 'queued') return '排队中，即将开始生成…'
  if (slot.status === 'streaming') return '正在生成，请稍候…'
  if (slot.status === 'error') return '本次未返回可用内容，请查看下方错误信息后重试。'
  if (slot.status === 'stopped') return '已停止生成，已输出的内容保留在这里。'
  return '暂无内容'
}

// 只要有任一列仍在排队/流式，就视为「直播中」，驱动下方的节流策略。
const isLive = computed(() =>
  props.slots.some((slot) => slot.status === 'streaming' || slot.status === 'queued')
)

// ==================== 4. 流式快照节流 ====================
// 流式阶段对文本视图与 Diff 视图做 300ms 节流快照，避免每帧全量重算造成卡顿。
// 注意：预览视图的原始文本不走快照（直接绑 slot.content），保证流式打字机效果不被节流拖慢。
const snapshots = ref<Record<string, string>>({})
let snapshotTimer: ReturnType<typeof setTimeout> | null = null

function syncSnapshotsNow() {
  const next: Record<string, string> = {}
  for (const slot of props.slots) {
    next[slot.slot_id] = slot.content
  }
  snapshots.value = next
}

// 每次内容变化都重置计时器（防抖式实现，输出间隙≥300ms 才刷新快照）；
// immediate=true（全部落定）时跳过等待立即同步，保证最终完整内容不被延迟吞掉。
function scheduleSnapshot(immediate: boolean) {
  if (snapshotTimer) {
    clearTimeout(snapshotTimer)
    snapshotTimer = null
  }
  if (immediate) {
    syncSnapshotsNow()
    return
  }
  snapshotTimer = setTimeout(() => {
    snapshotTimer = null
    syncSnapshotsNow()
  }, 300)
}

// watch 源用 slot_id:content 拼接串（\u0001 分隔防碰撞）：任一列内容变化都能触发，
// 且避免深度 watch 整个 slots 数组带来的额外开销。
watch(
  () => props.slots.map((slot) => `${slot.slot_id}:${slot.content}`).join('\u0001'),
  () => {
    scheduleSnapshot(!isLive.value)
  },
  { immediate: true }
)

// 第二路 watch 只盯「live/settled」状态串：全部列落定的瞬间强制同步一次，
// 兜住防抖计时器尚未触发就结束流式的边界，确保终稿快照不缺失。
watch(
  () =>
    props.slots
      .map((slot) => `${slot.status === 'streaming' || slot.status === 'queued' ? 'live' : 'settled'}`)
      .join('|'),
  () => {
    if (!isLive.value) scheduleSnapshot(true)
  }
)

// 切到 Diff/文字视图时立即补一次快照，用户切视图当下就能看到最新内容而非旧快照。
watch(viewMode, (mode) => {
  if (mode !== 'preview') syncSnapshotsNow()
})

onBeforeUnmount(() => {
  if (snapshotTimer) {
    clearTimeout(snapshotTimer)
    snapshotTimer = null
  }
})

function snapshotOf(slot: CompareSlot): string {
  const cached = snapshots.value[slot.slot_id]
  return typeof cached === 'string' ? cached : slot.content
}

// ==================== 5. Diff 与文本切分 ====================
interface DiffColumn {
  slot: CompareSlot
  rows: DiffRow[]
  truncated: boolean
}

// 首列固定为基准：与自身 diff 得到全等行；其余列与基准逐行对比。
// 多请求一行（LIMIT+1）用来探测是否超限，超限时截断并置 truncated 标记供模板提示。
const diffColumns = computed<DiffColumn[]>(() => {
  const baseline = props.slots[0]
  if (!baseline) return []
  const baselineText = snapshotOf(baseline)
  return props.slots.map((slot, index) => {
    const text = snapshotOf(slot)
    const source = index === 0 ? baselineText : text
    const full = index === 0 ? buildLineDiff(baselineText, baselineText, DIFF_ROW_LIMIT + 1) : buildLineDiff(baselineText, source, DIFF_ROW_LIMIT + 1)
    const truncated = full.length > DIFF_ROW_LIMIT
    return {
      slot,
      rows: truncated ? full.slice(0, DIFF_ROW_LIMIT) : full,
      truncated
    }
  })
})

interface TextBlock {
  type: 'text' | 'code'
  text: string
  lineCount: number
}

// 文字评述视图：把输出切成叙述段与代码段，代码段在模板中折叠为「约 N 行」提示条，
// 引导用户去源码对比视图看细节，避免长代码淹没评述文字。
function textBlocks(slot: CompareSlot): TextBlock[] {
  return splitNarrativeAndCode(snapshotOf(slot)).map((segment) => ({
    type: segment.type,
    text: segment.text,
    lineCount: segment.type === 'code' ? segment.text.split('\n').length : 0
  }))
}

// ==================== 6. 预览可用性判定（安全门） ====================
// 允许渲染的两种情况：内置演示（有 demo_srcdoc 且无远程地址，走 SandboxFrame 的 srcdoc 路径）；
// 或远程 sandbox_url 通过 origin/协议白名单校验。其余一律拒绝。
function canRenderPreview(slot: CompareSlot): boolean {
  if (!slot.artifact) return false
  if (slot.artifact.demo_srcdoc && !slot.artifact.sandbox_url) return true
  return validateSandboxUrl(slot.artifact.sandbox_url, props.sandboxOrigin)
}

// 「有产物但被安全校验拦下」与「压根没有产物」是两种状态：前者显式红色报错，
// 后者回退展示模型输出原文——不静默吞掉配置问题。
function hasBlockedArtifact(slot: CompareSlot): boolean {
  return Boolean(slot.artifact) && !canRenderPreview(slot)
}

function diffRowClass(row: DiffRow): string {
  if (row.type === 'add') return 'bg-[#ECFDF5] text-[#166534]'
  if (row.type === 'del') return 'bg-[#FEF2F2] text-[#991B1B]'
  return 'text-[#606060]'
}

function diffSign(row: DiffRow): string {
  if (row.type === 'add') return '+'
  if (row.type === 'del') return '-'
  return ''
}
</script>

<template>
  <section class="fc-card overflow-hidden">
    <div class="flex flex-wrap items-center justify-between gap-3 border-b border-black/[0.07] px-4 py-3">
      <div class="flex flex-wrap items-center gap-2.5">
        <h2 class="text-sm font-bold text-[#18181B]">并排对比</h2>
        <div class="flex items-center gap-1 rounded-[6px] bg-[#F2F1ED] p-1" role="tablist" aria-label="对比视图切换">
          <button
            v-for="tab in VIEW_TABS"
            :key="tab.key"
            type="button"
            role="tab"
            :aria-selected="viewMode === tab.key"
            class="rounded-[5px] px-3 py-1.5 text-xs font-semibold transition-colors"
            :class="
              viewMode === tab.key
                ? 'bg-white text-[#18181B] shadow-sm'
                : 'text-[#71717A] hover:text-[#18181B]'
            "
            @click="viewMode = tab.key"
          >
            {{ tab.label }}
          </button>
        </div>
      </div>
      <p class="text-[11px] text-[#8A8A93]">
        {{ VIEW_TABS.find((tab) => tab.key === viewMode)?.hint }}
      </p>
    </div>

    <div v-if="slots.length === 0" class="px-4 py-12 text-center text-xs leading-relaxed text-[#8A8A93]">
      在上方勾选 2–3 个模型，点击「开始对比」即可并排查看效果、源码差异与文字说明。
    </div>

    <div v-else class="grid gap-4 p-4" :class="gridClass">
      <article
        v-for="slot in slots"
        :key="slot.slot_id"
        class="min-w-0 flex flex-col overflow-hidden rounded-[8px] border border-black/[0.07] bg-white"
      >
        <!-- 统一固定高度列头（74px）：任何状态下各列预览区顶部严格对齐 -->
        <div class="h-[74px] overflow-hidden border-b border-black/[0.06] bg-[#FAF9F6] px-3.5 py-3">
          <div class="flex h-6 items-center gap-1.5">
            <ModelCostBadge
              :model-name="slot.model_name"
              :cost="slot.metrics ? slot.metrics.est_cost_cny : null"
              size="sm"
            />
            <span class="min-w-0 flex-1 truncate text-xs font-semibold text-[#18181B]" :title="slot.model_name">
              {{ displayModelName(slot.model_name) }}
            </span>
            <span
              class="fc-badge shrink-0 flex items-center gap-1 px-1.5 text-[10px] font-semibold"
              :class="STATUS_CLASS[slot.status]"
            >
              <span class="h-1.5 w-1.5 rounded-full" :class="statusDotClass(slot.status)"></span>
              {{ statusLabel(slot.status) }}
            </span>
          </div>

          <div class="mt-1.5 flex h-5 items-center justify-between gap-2">
            <p class="truncate text-[11px] text-[#8A8A93]">
              {{ slot.provider_label }}
            </p>
            <div class="flex shrink-0 items-center gap-1">
              <span
                v-if="isCheapest(slot)"
                class="fc-badge bg-[#ECFDF5] px-1.5 text-[10px] font-semibold text-[#15803D]"
              >
                成本最低
              </span>
              <span
                v-if="isFastest(slot)"
                class="fc-badge bg-[#FFF1F2] px-1.5 text-[10px] font-semibold text-[#E5484D]"
              >
                最快
              </span>
            </div>
          </div>
        </div>

        <div class="flex min-w-0 flex-1 flex-col p-3">
          <!-- 效果预览 -->
          <template v-if="viewMode === 'preview'">
            <SandboxFrame
              v-if="canRenderPreview(slot) && slot.artifact"
              :src="slot.artifact.sandbox_url"
              :srcdoc="slot.artifact.demo_srcdoc || ''"
              :caption="displayModelName(slot.model_name)"
              :title="`${displayModelName(slot.model_name)} 作品在线预览`"
            />
            <div
              v-else-if="hasBlockedArtifact(slot)"
              class="rounded-[3px] border border-[#F5C2C2] bg-[#FEF2F2] px-3 py-4 text-xs leading-relaxed text-[#991B1B]"
            >
              预览地址未通过来源校验，已阻止加载，请联系管理员确认预览服务配置。
            </div>
            <div
              v-else
              class="relative min-h-[220px] rounded-[6px] border border-black/[0.06] bg-[#FAF9F6] p-3.5"
            >
              <pre
                v-if="slot.content"
                class="fc-num max-h-[420px] overflow-auto whitespace-pre-wrap break-words font-mono text-[11px] leading-relaxed text-[#27272A]"
              >{{ slot.content }}<span
                v-if="slot.status === 'streaming'"
                class="ml-0.5 inline-block h-3 w-1.5 animate-pulse bg-[#E5484D] align-middle"
              ></span></pre>
              <div
                v-else
                class="flex min-h-[184px] flex-col items-center justify-center gap-2 text-center"
              >
                <span class="flex h-8 w-8 items-center justify-center rounded-full bg-white text-[#8A8A93] shadow-sm" aria-hidden="true">
                  <svg class="h-3.5 w-3.5" viewBox="0 0 16 16" fill="currentColor">
                    <path d="M5 3.5v9L12.5 8 5 3.5z" />
                  </svg>
                </span>
                <p class="max-w-[200px] text-xs leading-relaxed text-[#8A8A93]">
                  {{ placeholderText(slot) }}
                </p>
              </div>
            </div>
            <p v-if="!canRenderPreview(slot) && slot.content" class="mt-2 text-[11px] leading-relaxed text-[#858585]">
              <template v-if="slot.status === 'streaming'">
                正在接收模型输出，生成完成后会自动切换为可运行预览。
              </template>
              <template v-else-if="slot.status === 'done'">
                本次结果未包含可预览的网页文件，以上为模型输出原文。
              </template>
              <template v-else>
                以上为当前已接收的模型输出原文。
              </template>
            </p>
          </template>

          <!-- 源码对比 -->
          <template v-else-if="viewMode === 'diff'">
            <div class="overflow-hidden rounded-[3px] border border-[#EDEDED]">
              <div class="flex flex-wrap items-center justify-between gap-2 border-b border-[#EDEDED] bg-[#FAFAFA] px-2.5 py-1.5 text-[10.5px] text-[#858585]">
                <span>
                  {{ slot.slot_id === slots[0]?.slot_id ? '基准列（首列模型输出）' : `与 ${displayModelName(slots[0]?.model_name || '') || '首列'} 逐行对比` }}
                </span>
                <span v-if="slot.status === 'streaming'" class="text-[#FA5C5C]">生成中，对比结果每 0.3 秒刷新</span>
              </div>
              <div
                v-if="(diffColumns.find((col) => col.slot.slot_id === slot.slot_id)?.rows.length || 0) === 0"
                class="flex min-h-[180px] items-center justify-center px-3 text-center text-xs leading-relaxed text-[#858585]"
              >
                {{ snapshotOf(slot) ? '当前内容为空' : placeholderText(slot) }}
              </div>
              <div v-else class="max-h-[520px] overflow-auto bg-white py-1">
                <div
                  v-for="(row, rowIndex) in diffColumns.find((col) => col.slot.slot_id === slot.slot_id)?.rows || []"
                  :key="rowIndex"
                  class="flex items-start px-1.5 font-mono text-[11px] leading-5"
                  :class="diffRowClass(row)"
                >
                  <span class="w-9 shrink-0 select-none pr-1 text-right text-[10px] text-[#A3A3A3]">
                    {{ row.newNo ?? row.oldNo ?? '' }}
                  </span>
                  <span class="w-4 shrink-0 select-none text-center font-bold">{{ diffSign(row) }}</span>
                  <span class="min-w-0 flex-1 whitespace-pre-wrap break-all">{{ row.text }}</span>
                </div>
              </div>
            </div>
            <p
              v-if="diffColumns.find((col) => col.slot.slot_id === slot.slot_id)?.truncated"
              class="mt-2 text-[11px] text-[#946200]"
            >
              差异行数较多，仅展示前 {{ DIFF_ROW_LIMIT }} 行。
            </p>
          </template>

          <!-- 文字评述 -->
          <template v-else>
            <div
              v-if="textBlocks(slot).length === 0"
              class="flex min-h-[180px] items-center justify-center rounded-[3px] border border-[#EDEDED] bg-[#FAFAFA] px-3 text-center text-xs leading-relaxed text-[#858585]"
            >
              {{ snapshotOf(slot) ? '当前输出仅包含代码内容，可切换到「源码对比」逐行查看。' : placeholderText(slot) }}
            </div>
            <div v-else class="max-h-[520px] space-y-3 overflow-auto rounded-[3px] border border-[#EDEDED] bg-[#FAFAFA] p-3">
              <template v-for="(block, blockIndex) in textBlocks(slot)" :key="blockIndex">
                <p
                  v-if="block.type === 'text'"
                  class="whitespace-pre-wrap break-words text-xs leading-relaxed text-[#333333]"
                >
                  {{ block.text }}
                </p>
                <div
                  v-else
                  class="rounded-[3px] border border-dashed border-[#DADADA] bg-white px-3 py-2 text-[11px] leading-relaxed text-[#858585]"
                >
                  此处包含一段代码（约 {{ block.lineCount }} 行），可切换到「源码对比」逐行查看差异。
                </div>
              </template>
            </div>
          </template>

          <!-- 指标 / 思考过程 / 错误信息统一放在预览区下方，不占用列头高度 -->
          <dl v-if="slot.metrics" class="mt-3 grid grid-cols-3 gap-2 text-[11px]">
            <div class="rounded-[5px] bg-[#FAF9F6] px-2.5 py-1.5">
              <dt class="text-[10px] text-[#8A8A93]">首字</dt>
              <dd class="fc-num mt-0.5 font-semibold text-[#18181B]">
                {{ formatDuration(slot.metrics?.ttft_ms ?? null) }}
              </dd>
            </div>
            <div class="rounded-[5px] bg-[#FAF9F6] px-2.5 py-1.5">
              <dt class="text-[10px] text-[#8A8A93]">总耗时</dt>
              <dd class="fc-num mt-0.5 font-semibold text-[#18181B]">
                {{ formatDuration(slot.metrics?.latency_ms ?? null) }}
              </dd>
            </div>
            <div class="rounded-[5px] bg-[#FAF9F6] px-2.5 py-1.5">
              <dt class="text-[10px] text-[#8A8A93]">Token</dt>
              <dd class="fc-num mt-0.5 font-semibold text-[#18181B]">{{ formatTokens(slot) }}</dd>
            </div>
          </dl>

          <details
            v-if="slot.reasoning"
            class="mt-2.5 rounded-[3px] border border-[#EDEDED] bg-white"
            @toggle="onReasoningToggle(slot.slot_id, $event)"
          >
            <summary
              class="cursor-pointer select-none px-2.5 py-1.5 text-[11px] font-semibold text-[#606060] hover:text-[#222222]"
              :aria-expanded="reasoningOpenIds.has(slot.slot_id)"
            >
              思考过程（{{ reasoningLength(slot) }} 字）
            </summary>
            <pre class="max-h-56 overflow-y-auto whitespace-pre-wrap break-words border-t border-[#EDEDED] px-2.5 py-2 font-sans text-[11px] leading-relaxed text-[#606060]">{{ slot.reasoning }}</pre>
          </details>

          <div
            v-if="slot.error"
            class="mt-2.5 rounded-[6px] border border-[#F5C2C2] bg-[#FEF2F2] px-2.5 py-2 text-[11px] leading-relaxed text-[#991B1B]"
          >
            <span class="fc-num font-semibold">{{ slot.error.code }}</span>
            <span> · {{ slot.error.message }}</span>
          </div>
        </div>

        <footer
          v-if="slot.artifact || slot.status === 'done' || slot.metrics?.model_filing_no || (canPromote && slot.metrics?.assistant_node_id)"
          class="flex flex-wrap items-center justify-between gap-2 border-t border-black/[0.06] bg-[#FAF9F6] px-3.5 py-2 text-[10.5px] text-[#8A8A93]"
        >
          <span v-if="slot.artifact" class="fc-num">
            已生成 {{ slot.artifact.artifact_type.toUpperCase() }} 产物
          </span>
          <span v-else-if="slot.status === 'done'">
            纯文本结果
          </span>
          <span v-if="slot.metrics?.model_filing_no" class="fc-num truncate text-[10px] text-[#A1A1AA]">
            {{ slot.metrics.model_filing_no }}
          </span>
          <template v-if="canPromote && slot.metrics?.assistant_node_id">
            <span
              v-if="promotedNodeId === slot.metrics.assistant_node_id"
              class="inline-flex items-center gap-1 rounded-[6px] bg-[#ECFDF5] px-2 py-0.5 text-[10.5px] font-semibold text-[#15803D]"
            >
              ✓ 已设为默认展示
            </span>
            <button
              v-else
              type="button"
              class="fc-btn fc-btn-secondary px-2 py-0.5 text-[10.5px]"
              @click="emit('promote', slot.metrics.assistant_node_id)"
            >
              设为默认展示
            </button>
          </template>
        </footer>
      </article>
    </div>
  </section>
</template>
