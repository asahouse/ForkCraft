<script setup lang="ts">
// 模块职责：作品详情页右侧栏的「AI 5 维评分」展示卡片（纯展示，无交互、无请求）。
// 渲染模式：SSR / SPA 通用（随 /p/[slug] 服务端渲染，纯 props 驱动）。
// 关键数据流：父页面用 extractEvalScorecards(timelineNodes) 从各轮 eval_scores
//   解析出 EvalScorecard[]（已按总分降序），本组件只负责按暖色编辑风样式渲染条形分。
// 安全边界：所有文本均走插值输出（无原始 HTML 注入）；模型名经 formatModelDisplayName 归一化。
import { formatModelDisplayName } from '~/utils/models'
import type { EvalScorecard } from '~/utils/evalScores'

defineProps<{
  cards: EvalScorecard[]
}>()
</script>

<template>
  <section class="fc-card p-4">
    <h2 class="text-sm font-bold text-[#18181B]">AI 5 维评分</h2>
    <ul class="mt-3 space-y-2.5">
      <li
        v-for="card in cards"
        :key="card.nodeId"
        class="fc-subpanel px-3 py-2.5"
      >
        <div class="flex items-center justify-between gap-2">
          <p class="min-w-0 truncate text-xs font-semibold text-[#18181B]" :title="card.modelName">
            {{ formatModelDisplayName(card.modelName) }}
          </p>
          <span class="fc-num shrink-0 text-xs font-bold text-[#E5484D]">{{ card.overallScore.toFixed(1) }} / 10</span>
        </div>
        <div class="mt-2 space-y-1.5">
          <div v-for="dim in card.dimensions" :key="dim.key" class="flex items-center gap-2">
            <span class="w-[62px] shrink-0 text-[10.5px] leading-tight text-[#8A8A93]">{{ dim.label }}</span>
            <div class="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-[#F2F1ED]">
              <div
                class="h-full rounded-full bg-[#E5484D]"
                :style="{ width: `${dim.score * 10}%` }"
              ></div>
            </div>
            <span class="fc-num w-6 shrink-0 text-right text-[10.5px] font-semibold text-[#52525B]">{{ dim.score.toFixed(1) }}</span>
          </div>
        </div>
        <p v-if="card.verdict" class="mt-2 truncate text-[11px] text-[#71717A]" :title="card.verdict">
          {{ card.verdict }}
        </p>
      </li>
    </ul>
  </section>
</template>