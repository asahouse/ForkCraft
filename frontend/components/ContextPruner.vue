<script setup lang="ts">
// 模块职责：上下文裁剪面板——逐轮勾选要从对比上下文中剔除的对话轮次，实时估算 Token 节省，并可指定分叉起点。
// 渲染模式：仅用于 /studio/** 工作台（SPA）；脚本为纯 props/computed/emit，无浏览器 API 依赖。
// 关键数据流：v-model（modelValue = 被剔除节点 id 的黑名单数组）双向绑定；
//   nodes/anchorNodeId/disabled 输入；update:modelValue 与 select-anchor 事件输出，
//   实际的上下文组装与计费由父页面/Go 后端完成。
import { computePruneStats } from '~/utils/studio'
import type { StudioTreeNode } from '~/utils/studio'

const props = withDefaults(
  defineProps<{
    nodes: StudioTreeNode[]
    modelValue?: string[]
    disabled?: boolean
    anchorNodeId?: string
  }>(),
  {
    modelValue: () => [],
    disabled: false,
    anchorNodeId: ''
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: string[]): void
  (e: 'select-anchor', nodeId: string): void
}>()

// Token 统计口径：按每轮消息正文字符量估算（非精确 tokenizer），只用于裁剪前后的横向比较；
// savedPercent = 被剔除 Token / 总 Token，驱动模板中的绿色进度条与百分比。
const stats = computed(() => computePruneStats(props.nodes, props.modelValue))

// 语义注意：勾选 = 剔除（黑名单），与常见「勾选 = 保留」相反；
// modelValue 里存的是被剔除的 id，未出现在数组中的轮次才会带入对比上下文。
function isPruned(id: string): boolean {
  return props.modelValue.includes(id)
}

function isAnchor(id: string): boolean {
  return Boolean(props.anchorNodeId) && props.anchorNodeId === id
}

function roleLabel(role: string): string {
  if (role === 'assistant') return '模型'
  if (role === 'system') return 'System Prompt'
  return '用户'
}

// 切换剔除：Set 增删后按 nodes 原始顺序重建数组再 emit——
// 既保证 id 顺序稳定（利于父层 diff/持久化），也顺带过滤掉已不在当前 nodes 中的残留 id。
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

// 分叉起点（anchor）与剔除是两个独立维度：起点决定从哪一轮之后继续生成，剔除决定哪些历史轮次不进上下文。
// 已是当前起点时不重复 emit；模板中按钮用 .prevent.stop 阻止冒泡，避免误触外层 label 的剔除勾选框。
function selectAnchor(id: string) {
  if (props.disabled || isAnchor(id)) return
  emit('select-anchor', id)
}

// 恢复全部 = 清空黑名单（emit 空数组），所有轮次重新进入上下文。
function restoreAll() {
  if (props.disabled) return
  emit('update:modelValue', [])
}
</script>

<template>
  <aside class="fc-card flex flex-col p-4">
    <div class="flex items-center justify-between gap-2 border-b border-black/[0.08] pb-3">
      <h2 class="text-sm font-bold text-[#18181B]">上游对话轮次</h2>
      <span class="text-[11px] text-[#8A8A93]">勾选需要剔除的轮次</span>
    </div>

    <div class="fc-subpanel mt-3 p-3">
      <div class="flex items-baseline justify-between gap-2">
        <span class="text-xs font-medium text-[#18181B]">裁剪后预计节省 Token</span>
        <span class="fc-num text-lg font-bold text-[#16A34A]">{{ stats.savedPercent }}%</span>
      </div>
      <div class="mt-2 h-1.5 w-full overflow-hidden rounded-[6px] bg-[#F2F1ED]">
        <div
          class="h-full bg-[#16A34A] transition-[width] duration-200"
          :style="{ width: `${stats.savedPercent}%` }"
        ></div>
      </div>
      <p v-if="stats.totalCount > 0" class="mt-2 text-[11px] leading-relaxed text-[#8A8A93]">
        基准：当前上游共 {{ stats.totalCount }} 轮、约 {{ stats.totalTokens }} Token；已剔除
        {{ stats.prunedCount }} 轮（约 {{ stats.prunedTokens }} Token），保留约
        {{ stats.keptTokens }} Token。
      </p>
      <p v-else class="mt-2 text-[11px] leading-relaxed text-[#8A8A93]">
        暂未加载到历史对话轮次，本次对比将从对话根节点开始。
      </p>
      <p v-if="stats.totalCount > 0" class="mt-1 text-[10.5px] leading-relaxed text-[#A1A1AA]">
        Token 按每轮消息正文的字符量估算，仅用于横向比较裁剪前后差异。
      </p>
    </div>

    <div class="mt-3 flex-1 space-y-2.5">
      <p v-if="nodes.length === 0" class="text-xs leading-relaxed text-[#8A8A93]">
        上传作品并加载历史对话后，可在这里逐轮勾选需要从上下文中剔除的内容。
      </p>

      <label
        v-for="(node, index) in nodes"
        :key="node.id"
        class="flex cursor-pointer items-start gap-2.5 rounded-[6px] border p-3 transition-colors"
        :class="[
          node && isPruned(node.id)
            ? 'border-[#F3DFA8] bg-[#FFF9E8] text-[#8A8A93]'
            : isAnchor(node.id)
              ? 'border-[#E5484D]/40 bg-[#FFF5F5] text-[#18181B]'
              : 'border-black/[0.08] bg-[#FAF9F6] text-[#18181B] hover:border-black/[0.16]',
          disabled ? 'cursor-not-allowed opacity-70' : ''
        ]"
      >
        <input
          type="checkbox"
          class="mt-0.5 h-4 w-4 shrink-0 rounded border-black/[0.16] accent-[#E5484D]"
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
                :class="node.role === 'assistant' ? 'text-[#E5484D]' : 'text-[#52525B]'"
              >
                {{ roleLabel(node.role) }}
              </span>
              <span class="text-[10.5px] text-[#A1A1AA]">第 {{ index + 1 }} 轮</span>
              <span
                v-if="node.branch_label && node.branch_label !== 'main'"
                class="fc-badge bg-[#F2F1ED] px-1.5 text-[10px] text-[#71717A]"
              >
                {{ node.branch_label }}
              </span>
            </span>
            <span class="fc-num text-[11px] text-[#8A8A93]">≈ {{ node.tokens }} Token</span>
          </div>
          <p
            class="mt-1 font-medium leading-relaxed"
            :class="isPruned(node.id) ? 'line-through decoration-[#B0B0B0]' : ''"
          >
            {{ node.label || '（空内容）' }}
          </p>
          <p
            v-if="node.preview && node.preview !== node.label"
            class="mt-0.5 line-clamp-2 text-[11px] leading-relaxed text-[#8A8A93]"
            :class="isPruned(node.id) ? 'line-through decoration-[#C8C8C8]' : ''"
          >
            {{ node.preview }}
          </p>
          <p v-if="isPruned(node.id)" class="mt-1 text-[10.5px] font-medium text-[#946200]">
            已勾选剔除，不会带入本次对比上下文
          </p>
          <div class="mt-1.5 flex items-center gap-1.5">
            <span
              v-if="isAnchor(node.id)"
              class="inline-flex items-center gap-1 rounded-[6px] border border-[#E5484D]/30 bg-white px-2 py-0.5 text-[10.5px] font-semibold text-[#BE123C]"
            >
              <span class="h-1 w-1 rounded-full bg-[#E5484D]" aria-hidden="true"></span>
              当前起点
            </span>
            <button
              v-else
              type="button"
              class="rounded-[6px] border border-black/[0.08] bg-white px-2 py-0.5 text-[10.5px] font-medium text-[#52525B] transition-colors hover:border-[#E5484D]/40 hover:text-[#BE123C] disabled:cursor-not-allowed disabled:opacity-60"
              :disabled="disabled"
              @click.prevent.stop="selectAnchor(node.id)"
            >
              设为分叉起点
            </button>
          </div>
        </div>
      </label>
    </div>

    <div class="mt-3 flex items-center justify-between gap-2 border-t border-black/[0.08] pt-3">
      <span class="text-[11px] text-[#8A8A93]">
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