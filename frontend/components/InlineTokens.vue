<script setup lang="ts">
import type { InlineToken } from '~/utils/markdown'

defineProps<{
  tokens: InlineToken[]
}>()
</script>

<template>
  <template v-for="(token, index) in tokens" :key="index">
    <code
      v-if="token.type === 'code'"
      class="fc-num rounded-[2px] bg-[#F1F3F5] px-1 py-0.5 text-[0.9em] text-[#334155]"
    >{{ token.text }}</code>
    <strong v-else-if="token.type === 'strong'" class="font-semibold text-[#222222]">{{ token.text }}</strong>
    <em v-else-if="token.type === 'em'" class="italic">{{ token.text }}</em>
    <a
      v-else-if="token.type === 'link' && token.href"
      :href="token.href"
      target="_blank"
      rel="noopener noreferrer nofollow"
      class="text-[#FA5C5C] underline underline-offset-2"
    >{{ token.text }}</a>
    <span v-else>{{ token.text }}</span>
  </template>
</template>
