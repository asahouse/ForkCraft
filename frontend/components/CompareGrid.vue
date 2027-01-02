<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { validateSandboxUrl } from '~/composables/useReplayStream'
import { formatModelDisplayName } from '~/utils/models'
import { buildLineDiff, splitNarrativeAndCode } from '~/utils/studio'
import type { CompareSlot, DiffRow, SlotStatus } from '~/utils/studio'

type ViewMode = 'preview' | 'diff' | 'text'

const DIFF_ROW_LIMIT = 500

const props = defineProps<{
  slots: CompareSlot[]
  sandboxOrigin: string
}>()

const viewMode = ref<ViewMode>('preview')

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

const gridClass = computed(() => {
  if (props.slots.length <= 1) return 'grid-cols-1'
  if (props.slots.length === 2) return 'grid-cols-1 lg:grid-cols-2'
  return 'grid-cols-1 md:grid-cols-2 lg:grid-cols-3'
})

function statusLabel(status: SlotStatus): string {
  return STATUS_LABEL[status] || '待运行'
}

function statusDotClass(status: SlotStatus): string {
  if (status === 'streaming' || status === 'queued') return 'bg-[#FA5C5C] animate-pulse'
  if (status === 'done') return 'bg-[#16A34A]'
  if (status === 'error') return 'bg-[#DC2626]'
  if (status === 'stopped') return 'bg-[#D9A441]'
  return 'bg-[#B0B0B0]'
}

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

function reasoningLength(slot: CompareSlot): number {
  return slot.reasoning ? Array.from(slot.reasoning).length : 0
}

function placeholderText(slot: CompareSlot): string {
  if (slot.status === 'idle') return '点击上方「开始对比」，这里会实时呈现生成结果。'
  if (slot.status === 'queued') return '排队中，即将开始生成…'
  if (slot.status === 'streaming') return '正在生成，请稍候…'
  if (slot.status === 'error') return '本次未返回可用内容，请查看上方提示后重试。'
  if (slot.status === 'stopped') return '已停止生成，已输出的内容保留在这里。'
  return '暂无内容'
}

const isLive = computed(() =>
  props.slots.some((slot) => slot.status === 'streaming' || slot.status === 'queued')
)

// 流式阶段对文本视图与 Diff 视图做 300ms 节流快照，避免每帧全量重算造成卡顿。
const snapshots = ref<Record<string, string>>({})
let snapshotTimer: ReturnType<typeof setTimeout> | null = null

function syncSnapshotsNow() {
  const next: Record<string, string> = {}
  for (const slot of props.slots) {
    next[slot.slot_id] = slot.content
  }
  snapshots.value = next
}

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

watch(
  () => props.slots.map((slot) => `${slot.slot_id}:${slot.content}`).join('\u0001'),
  () => {
    scheduleSnapshot(!isLive.value)
  },
  { immediate: true }
)

watch(
  () =>
    props.slots
      .map((slot) => `${slot.status === 'streaming' || slot.status === 'queued' ? 'live' : 'settled'}`)
      .join('|'),
  () => {
    if (!isLive.value) scheduleSnapshot(true)
  }
)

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

interface DiffColumn {
  slot: CompareSlot
  rows: DiffRow[]
  truncated: boolean
}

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

function textBlocks(slot: CompareSlot): TextBlock[] {
  return splitNarrativeAndCode(snapshotOf(slot)).map((segment) => ({
    type: segment.type,
    text: segment.text,
    lineCount: segment.type === 'code' ? segment.text.split('\n').length : 0
  }))
}

function canRenderPreview(slot: CompareSlot): boolean {
  if (!slot.artifact) return false
  if (slot.artifact.demo_srcdoc && !slot.artifact.sandbox_url) return true
  return validateSandboxUrl(slot.artifact.sandbox_url, props.sandboxOrigin)
}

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
        <div class="border-b border-black/[0.06] bg-[#FAF9F6] px-3.5 py-3">
          <div class="flex items-center gap-1.5">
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

          <div class="mt-1.5 flex min-h-[20px] items-center justify-between gap-2">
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

          <dl v-if="slot.metrics" class="mt-3 grid grid-cols-3 gap-2 text-[11px]">
            <div class="rounded-[5px] bg-white px-2.5 py-1.5">
              <dt class="text-[10px] text-[#8A8A93]">首字</dt>
              <dd class="fc-num mt-0.5 font-semibold text-[#18181B]">
                {{ formatDuration(slot.metrics?.ttft_ms ?? null) }}
              </dd>
            </div>
            <div class="rounded-[5px] bg-white px-2.5 py-1.5">
              <dt class="text-[10px] text-[#8A8A93]">总耗时</dt>
              <dd class="fc-num mt-0.5 font-semibold text-[#18181B]">
                {{ formatDuration(slot.metrics?.latency_ms ?? null) }}
              </dd>
            </div>
            <div class="rounded-[5px] bg-white px-2.5 py-1.5">
              <dt class="text-[10px] text-[#8A8A93]">Token</dt>
              <dd class="fc-num mt-0.5 font-semibold text-[#18181B]">{{ formatTokens(slot) }}</dd>
            </div>
          </dl>

          <details v-if="slot.reasoning" class="mt-2.5 rounded-[3px] border border-[#EDEDED] bg-white">
            <summary class="cursor-pointer select-none px-2.5 py-1.5 text-[11px] font-semibold text-[#606060] hover:text-[#222222]">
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
        </div>

        <footer
          v-if="slot.artifact || slot.status === 'done' || slot.metrics?.model_filing_no"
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
        </footer>
      </article>
    </div>
  </section>
</template>
