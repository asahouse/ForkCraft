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
  <div class="fc-markdown space-y-3.5 text-[13.5px] leading-[1.85] text-[#333333]">
    <template v-for="(block, index) in blocks" :key="index">
      <component
        :is="headingTag(block)"
        v-if="block.type === 'heading'"
        :id="block.id"
        class="scroll-mt-20 pt-2 font-bold tracking-tight text-[#222222]"
        :class="headingClass(block)"
      >
        <InlineTokens :tokens="block.tokens" />
      </component>

      <p v-else-if="block.type === 'paragraph'">
        <InlineTokens :tokens="block.tokens" />
      </p>

      <pre
        v-else-if="block.type === 'code'"
        class="overflow-x-auto rounded-[6px] border border-black/[0.06] bg-[#F7F6F3] p-3 font-mono text-xs leading-relaxed text-[#334155]"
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
        class="rounded-r-[3px] border-l-[3px] border-[#FA5C5C] bg-[#F7F8FA] px-3 py-2 text-[#4B5563]"
      >
        <p v-for="(line, lineIndex) in block.lines" :key="lineIndex" :class="{ 'mt-1': lineIndex > 0 }">
          <InlineTokens :tokens="line" />
        </p>
      </blockquote>

      <div v-else-if="block.type === 'table'" class="-mx-1 overflow-x-auto px-1">
        <table class="w-full min-w-[440px] border-collapse text-xs">
          <thead>
            <tr class="bg-[#F7F8FA]">
              <th
                v-for="(cell, cellIndex) in block.headers"
                :key="cellIndex"
                class="border border-[#E8E8E8] px-3 py-2 text-left font-bold text-[#222222]"
              >
                <InlineTokens :tokens="cell" />
              </th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="(row, rowIndex) in block.rows" :key="rowIndex">
              <td
                v-for="(cell, cellIndex) in row"
                :key="cellIndex"
                class="border border-[#E8E8E8] px-3 py-2 align-top text-[#333333]"
              >
                <InlineTokens :tokens="cell" />
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <hr v-else-if="block.type === 'hr'" class="border-[#E8E8E8]" />
    </template>
  </div>
</template>
