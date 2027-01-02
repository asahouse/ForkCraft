<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

export interface CompressPayload {
  optimized_system_prompt: string
  optimized_user_prompt: string
  removed_noise_summary: string[]
  estimated_token_saving_pct: number
  key_constraints_preserved: string[]
}

const props = defineProps<{
  open: boolean
  loading: boolean
  error: string
  result: CompressPayload | null
}>()

const emit = defineEmits<{
  (e: 'close'): void
  (e: 'apply', payload: CompressPayload): void
}>()

const dialogRef = ref<HTMLDialogElement | null>(null)
let downOutside = false

function isOutside(e: PointerEvent, el: HTMLDialogElement): boolean {
  const r = el.getBoundingClientRect()
  return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom
}

function handlePointerDown(e: PointerEvent) {
  const el = dialogRef.value
  if (!el || 'closedBy' in HTMLDialogElement.prototype) return
  downOutside = isOutside(e, el)
}

function handlePointerUp(e: PointerEvent) {
  const el = dialogRef.value
  if (!el || 'closedBy' in HTMLDialogElement.prototype) return
  if (downOutside && isOutside(e, el)) el.close()
  downOutside = false
}

function handleClose() {
  emit('close')
}

watch(
  () => props.open,
  (next) => {
    const el = dialogRef.value
    if (!el) return
    if (next && !el.open) el.showModal()
    else if (!next && el.open) el.close()
  }
)

onMounted(() => {
  const el = dialogRef.value
  if (el && props.open && !el.open) el.showModal()
})

onBeforeUnmount(() => {
  const el = dialogRef.value
  if (el?.open) el.close()
})
</script>

<template>
  <dialog
    ref="dialogRef"
    closedby="any"
    aria-labelledby="opt-drawer-title"
    class="opt-dialog w-[calc(100%-32px)] max-w-[660px] rounded-[8px] border border-black/[0.08] bg-white p-0 text-[#18181B] shadow-xl"
    @pointerdown="handlePointerDown"
    @pointerup="handlePointerUp"
    @cancel.prevent="handleClose"
    @close="handleClose"
  >
    <div class="flex items-center justify-between border-b border-black/[0.07] px-5 py-3.5">
      <h2 id="opt-drawer-title" class="text-base font-bold text-[#18181B]">
        压缩为单轮提示词
      </h2>
      <form method="dialog">
        <button type="submit" class="fc-btn fc-btn-secondary fc-btn-sm">关闭</button>
      </form>
    </div>

    <div class="max-h-[70vh] space-y-4 overflow-auto px-5 py-4">
      <p v-if="loading" class="py-8 text-center text-sm text-[#606060]">
        正在分析历史对话并提炼核心约束，请稍候…
      </p>

      <div
        v-else-if="error"
        class="rounded-[3px] border border-[#FECACA] bg-[#FEF2F2] px-3.5 py-2.5 text-xs text-[#991B1B]"
      >
        {{ error }}
      </div>

      <template v-else-if="result">
        <div class="flex flex-wrap items-center gap-2">
          <span class="fc-badge fc-num bg-[#ECFDF5] text-[#166534]">
            预计精简 Token：-{{ result.estimated_token_saving_pct }}%
          </span>
          <span class="fc-badge bg-[#F4F4F4] text-[#606060]">
            已整理 {{ result.removed_noise_summary.length }} 项冗余说明
          </span>
        </div>

        <div v-if="result.optimized_system_prompt">
          <p class="mb-1 text-xs font-bold text-[#606060]">系统指令（System Prompt）</p>
          <pre class="fc-num whitespace-pre-wrap rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-3 text-xs leading-relaxed text-[#222222]">{{ result.optimized_system_prompt }}</pre>
        </div>

        <div>
          <p class="mb-1 text-xs font-bold text-[#606060]">单轮用户提示词（User Prompt）</p>
          <pre class="fc-num whitespace-pre-wrap rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-3 text-xs leading-relaxed text-[#222222]">{{ result.optimized_user_prompt }}</pre>
        </div>

        <div v-if="result.removed_noise_summary.length > 0">
          <p class="mb-1 text-xs font-bold text-[#606060]">已剔除的冗余内容</p>
          <ul class="list-disc space-y-1 pl-5 text-xs text-[#606060]">
            <li v-for="(item, idx) in result.removed_noise_summary" :key="idx">{{ item }}</li>
          </ul>
        </div>

        <div v-if="result.key_constraints_preserved.length > 0" class="flex flex-wrap gap-1.5">
          <span
            v-for="(c, idx) in result.key_constraints_preserved"
            :key="idx"
            class="fc-badge bg-[#FFF0F0] text-[#FA5C5C]"
          >
            {{ c }}
          </span>
        </div>
      </template>
    </div>

    <div class="flex items-center justify-end gap-2 border-t border-[#E8E8E8] px-5 py-3">
      <form method="dialog">
        <button type="submit" class="fc-btn fc-btn-sm">取消</button>
      </form>
      <button
        v-if="result && !loading"
        type="button"
        class="fc-btn fc-btn-primary fc-btn-sm"
        @click="emit('apply', result)"
      >
        载入并立刻对比验收
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.opt-dialog:modal {
  overscroll-behavior: contain;
}
.opt-dialog::backdrop {
  overflow: hidden;
  overscroll-behavior: contain;
  background: rgba(0, 0, 0, 0.45);
}
</style>
