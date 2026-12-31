<script setup lang="ts">
import { computePruneStats } from '~/utils/studio'
import type { StudioTreeNode } from '~/utils/studio'

const props = withDefaults(
  defineProps<{
    nodes: StudioTreeNode[]
    modelValue?: string[]
    disabled?: boolean
  }>(),
  {
    modelValue: () => [],
    disabled: false
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: string[]): void
}>()

const stats = computed(() => computePruneStats(props.nodes, props.modelValue))

function isPruned(id: string): boolean {
  return props.modelValue.includes(id)
}

function roleLabel(role: string): string {
  if (role === 'assistant') return '模型'
  if (role === 'system') return 'System Prompt'
  return '用户'
}

function toggle(id: string) {
  if (props.disabled) return
  const next = new Set(props.modelValue)
  if (next.has(id)) next.delete(id)
  else next.add(id)
  emit(
    'update:modelValue',
    props.nodes.filter((node) => next.has(node.id)).map((node) => node.id)
  )
}

function restoreAll() {
  if (props.disabled) return
  emit('update:modelValue', [])
}
</script>

<template>
  <aside class="fc-card flex flex-col p-4">
    <div class="flex items-center justify-between gap-2 border-b border-[#E8E8E8] pb-3">
      <h2 class="text-sm font-bold text-[#222222]">上游对话轮次</h2>
      <span class="text-[11px] text-[#858585]">勾选需要剔除的轮次</span>
    </div>

    <div class="fc-subpanel mt-3 p-3">
      <div class="flex items-baseline justify-between gap-2">
        <span class="text-xs font-medium text-[#222222]">裁剪后预计节省 Token</span>
        <span class="fc-num text-lg font-bold text-[#16A34A]">{{ stats.savedPercent }}%</span>
      </div>
      <div class="mt-2 h-1.5 w-full overflow-hidden rounded-[3px] bg-[#E8E8E8]">
        <div
          class="h-full bg-[#16A34A] transition-[width] duration-200"
          :style="{ width: `${stats.savedPercent}%` }"
        ></div>
      </div>
      <p v-if="stats.totalCount > 0" class="mt-2 text-[11px] leading-relaxed text-[#858585]">
        基准：当前上游共 {{ stats.totalCount }} 轮、约 {{ stats.totalTokens }} Token；已剔除
        {{ stats.prunedCount }} 轮（约 {{ stats.prunedTokens }} Token），保留约
        {{ stats.keptTokens }} Token。
      </p>
      <p v-else class="mt-2 text-[11px] leading-relaxed text-[#858585]">
        暂未加载到历史对话轮次，本次对比将从对话根节点开始。
      </p>
      <p v-if="stats.totalCount > 0" class="mt-1 text-[10.5px] leading-relaxed text-[#A3A3A3]">
        Token 按每轮消息正文的字符量估算，仅用于横向比较裁剪前后差异。
      </p>
    </div>

    <div class="mt-3 flex-1 space-y-2.5">
      <p v-if="nodes.length === 0" class="text-xs leading-relaxed text-[#858585]">
        上传作品并加载历史对话后，可在这里逐轮勾选需要从上下文中剔除的内容。
      </p>

      <label
        v-for="(node, index) in nodes"
        :key="node.id"
        class="flex cursor-pointer items-start gap-2.5 rounded-[3px] border p-3 transition-colors"
        :class="[
          node && isPruned(node.id)
            ? 'border-[#F3DFA8] bg-[#FFF9E8] text-[#858585]'
            : 'border-[#E8E8E8] bg-[#F9F9F9] text-[#222222] hover:border-[#DADADA]',
          disabled ? 'cursor-not-allowed opacity-70' : ''
        ]"
      >
        <input
          type="checkbox"
          class="mt-0.5 h-4 w-4 shrink-0 rounded border-[#DADADA] accent-[#FA5C5C]"
          :checked="isPruned(node.id)"
          :disabled="disabled"
          :aria-label="`剔除第 ${index + 1} 轮 ${roleLabel(node.role)} 对话`"
          @change="toggle(node.id)"
        />
        <div class="min-w-0 flex-1 text-xs">
          <div class="flex flex-wrap items-center justify-between gap-1.5">
            <span class="flex items-center gap-1.5">
              <span
                class="font-semibold"
                :class="node.role === 'assistant' ? 'text-[#FA5C5C]' : 'text-[#606060]'"
              >
                {{ roleLabel(node.role) }}
              </span>
              <span class="text-[10.5px] text-[#A3A3A3]">第 {{ index + 1 }} 轮</span>
              <span
                v-if="node.branch_label"
                class="fc-badge fc-num bg-[#F4F4F4] px-1.5 text-[10px] text-[#858585]"
              >
                {{ node.branch_label.includes('对话分支') ? node.branch_label : `${node.branch_label}对话分支` }}
              </span>
            </span>
            <span class="fc-num text-[11px] text-[#858585]">≈ {{ node.tokens }} Token</span>
          </div>
          <p
            class="mt-1 font-medium leading-relaxed"
            :class="isPruned(node.id) ? 'line-through decoration-[#B0B0B0]' : ''"
          >
            {{ node.label || '（空内容）' }}
          </p>
          <p
            v-if="node.preview && node.preview !== node.label"
            class="mt-0.5 line-clamp-2 text-[11px] leading-relaxed text-[#858585]"
            :class="isPruned(node.id) ? 'line-through decoration-[#C8C8C8]' : ''"
          >
            {{ node.preview }}
          </p>
          <p v-if="isPruned(node.id)" class="mt-1 text-[10.5px] font-medium text-[#946200]">
            已勾选剔除，不会带入本次对比上下文
          </p>
        </div>
      </label>
    </div>

    <div class="mt-3 flex items-center justify-between gap-2 border-t border-[#E8E8E8] pt-3">
      <span class="text-[11px] text-[#858585]">
        已剔除 {{ stats.prunedCount }} / {{ stats.totalCount }} 轮
      </span>
      <button
        v-if="stats.prunedCount > 0"
        type="button"
        class="fc-btn fc-btn-secondary px-2.5 py-1 text-[11px]"
        :disabled="disabled"
        @click="restoreAll"
      >
        恢复全部轮次
      </button>
    </div>
  </aside>
</template>
