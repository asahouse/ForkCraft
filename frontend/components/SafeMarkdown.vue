<script setup lang="ts">
import { parseMarkdownBlocks } from '~/utils/markdown'
import type { MarkdownBlock, MarkdownHeading } from '~/utils/markdown'

const props = defineProps<{
  source: string
}>()

const blocks = computed<MarkdownBlock[]>(() => parseMarkdownBlocks(props.source || ''))
const headingLevelMap: Record<number, string> = {
  1: 'text-xl',
  2: 'text-lg',
  3: 'text-base',
  4: 'text-sm',
  5: 'text-sm',
  6: 'text-sm'
}

function headingTag(block: MarkdownHeading): string {
  return `h${Math.min(6, block.level + 1)}`
}

function headingClass(block: MarkdownHeading): string {
  return headingLevelMap[block.level] || 'text-base'
}
</script>

<template>
  <div class="fc-markdown space-y-4 text-[14px] leading-[1.82] text-[#27272A]">
    <template v-for="(block, index) in blocks" :key="index">
      <component
        :is="headingTag(block)"
        v-if="block.type === 'heading'"
        :id="block.id"
        class="scroll-mt-20 pt-2.5 font-bold tracking-tight text-[#18181B]"
        :class="headingClass(block)"
      >
        <InlineTokens :tokens="block.tokens" />
      </component>

      <p v-else-if="block.type === 'paragraph'">
        <InlineTokens :tokens="block.tokens" />
      </p>

      <pre
        v-else-if="block.type === 'code'"
        class="overflow-x-auto rounded-[8px] border border-black/[0.06] bg-[#FAF9F6] p-3.5 font-mono text-xs leading-relaxed text-[#334155]"
      ><code>{{ block.code }}</code></pre>

      <ul v-else-if="block.type === 'list' && !block.ordered" class="list-disc space-y-1.5 pl-5">
        <li v-for="(item, itemIndex) in block.items" :key="itemIndex">
          <InlineTokens :tokens="item" />
        </li>
      </ul>

      <ol v-else-if="block.type === 'list' && block.ordered" class="list-decimal space-y-1.5 pl-5">
        <li v-for="(item, itemIndex) in block.items" :key="itemIndex">
          <InlineTokens :tokens="item" />
        </li>
      </ol>

      <blockquote
        v-else-if="block.type === 'quote'"
        class="rounded-r-[6px] border-l-[3px] border-[#E5484D]/70 bg-[#FAF8F4] px-3.5 py-2.5 text-[#52525B]"
      >
        <p v-for="(line, lineIndex) in block.lines" :key="lineIndex" :class="{ 'mt-1': lineIndex > 0 }">
          <InlineTokens :tokens="line" />
        </p>
      </blockquote>

      <div v-else-if="block.type === 'table'" class="space-y-1.5">
        <p class="text-[11px] text-[#8A8A93] sm:hidden">左右滑动查看完整表格 →</p>
        <div class="overflow-x-auto rounded-[6px] border border-black/[0.08]">
          <table class="w-full min-w-[440px] border-collapse text-xs">
            <thead>
              <tr class="bg-[#FAF9F6]">
                <th
                  v-for="(cell, cellIndex) in block.headers"
                  :key="cellIndex"
                  class="border-b border-black/[0.08] px-3.5 py-2.5 text-left font-semibold text-[#18181B]"
                >
                  <InlineTokens :tokens="cell" />
                </th>
              </tr>
            </thead>
            <tbody>
              <tr v-for="(row, rowIndex) in block.rows" :key="rowIndex" class="border-b border-black/[0.05] last:border-b-0 hover:bg-[#FAF9F6]/60">
                <td
                  v-for="(cell, cellIndex) in row"
                  :key="cellIndex"
                  class="px-3.5 py-2.5 align-top text-[#27272A]"
                >
                  <InlineTokens :tokens="cell" />
                </td>
              </tr>
            </tbody>
          </table>
        </div>
      </div>

      <hr v-else-if="block.type === 'hr'" class="border-black/[0.08]" />
    </template>
  </div>
</template>
