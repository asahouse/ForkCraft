<script setup lang="ts">
import type { UCASSourcePlatform } from '~/utils/ucas'
import { CHAT_AGENT_PLATFORMS, CODING_AGENT_PLATFORMS } from '~/utils/platforms'
import type { ImportPlatformMeta } from '~/utils/platforms'

const props = withDefaults(
  defineProps<{
    modelValue: UCASSourcePlatform | null
    detectedPlatform?: UCASSourcePlatform | null
    platformReason?: string
  }>(),
  {
    detectedPlatform: null,
    platformReason: ''
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', value: UCASSourcePlatform): void
}>()

const groups: { key: string; title: string; options: ImportPlatformMeta[] }[] = [
  { key: 'coding_agent', title: '编程与开发智能体', options: CODING_AGENT_PLATFORMS },
  { key: 'chat_agent', title: '国内主流对话智能体与其他', options: CHAT_AGENT_PLATFORMS }
]

function isSelected(id: UCASSourcePlatform): boolean {
  return props.modelValue === id
}

function select(id: UCASSourcePlatform) {
  emit('update:modelValue', id)
}

function optionClass(id: UCASSourcePlatform): string {
  if (isSelected(id)) {
    return 'border-[#FA5C5C] bg-[#FFF5F5] text-[#222222] shadow-[0_0_0_1px_#FA5C5C]'
  }
  return 'border-[#E0E0E0] bg-white text-[#222222] hover:border-[#BDBDBD] hover:bg-[#FAFAFA]'
}
</script>

<template>
  <fieldset class="min-w-0 border-0 p-0">
    <legend class="mb-2 w-full p-0">
      <span class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
        <span class="text-xs font-semibold text-[#222222]">来源平台</span>

        <span
          v-if="props.detectedPlatform"
          class="flex min-w-0 flex-wrap items-center gap-1.5 text-[11px] leading-snug text-[#606060]"
        >
          <span class="fc-badge shrink-0 bg-[#ECFDF5] text-[#15803D]">自动识别</span>
          <span v-if="props.platformReason" class="min-w-0 break-words">{{ props.platformReason }}</span>
        </span>

        <span
          v-else-if="props.modelValue === null"
          class="inline-flex items-center rounded-[3px] bg-[#FFF6E0] px-1.5 py-0.5 text-[11px] font-medium leading-snug text-[#B45309]"
        >
          未检测到明确平台，请点选来源平台
        </span>
      </span>
    </legend>

    <div class="space-y-4">
      <div v-for="group in groups" :key="group.key" class="min-w-0">
        <p class="mb-1.5 text-[11px] font-semibold text-[#858585]">{{ group.title }}</p>

        <div class="grid grid-cols-2 gap-2 sm:grid-cols-3">
          <label
            v-for="item in group.options"
            :key="item.id"
            class="relative flex min-w-0 cursor-pointer items-center gap-2 rounded-[3px] border px-2.5 py-2.5 transition-colors focus-within:outline focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-[rgba(250,92,92,0.5)]"
            :class="optionClass(item.id)"
          >
            <input
              class="sr-only"
              type="radio"
              name="import-source-platform"
              :value="item.id"
              :checked="isSelected(item.id)"
              @change="select(item.id)"
            />

            <img
              :src="item.iconUrl"
              alt=""
              class="h-[22px] w-[22px] shrink-0 object-contain"
              width="22"
              height="22"
              loading="lazy"
              decoding="async"
            />

            <span class="flex min-w-0 flex-1 flex-col items-start gap-0.5">
              <span class="max-w-full break-words text-xs font-semibold leading-tight">{{ item.label }}</span>
              <span
                v-if="props.detectedPlatform === item.id"
                class="inline-flex rounded-[2px] bg-[#ECFDF5] px-1 py-px text-[10px] font-semibold leading-tight text-[#15803D]"
              >
                自动识别
              </span>
            </span>

            <span
              v-if="isSelected(item.id)"
              class="absolute -right-1.5 -top-1.5 z-10 flex h-4 w-4 items-center justify-center rounded-full bg-[#FA5C5C] ring-2 ring-white"
              aria-hidden="true"
            >
              <svg viewBox="0 0 16 16" class="h-2.5 w-2.5" fill="none">
                <path
                  d="M3.5 8.5L6.5 11.5L12.5 4.5"
                  stroke="#FFFFFF"
                  stroke-width="2.2"
                  stroke-linecap="round"
                  stroke-linejoin="round"
                />
              </svg>
            </span>
          </label>
        </div>
      </div>
    </div>
  </fieldset>
</template>
