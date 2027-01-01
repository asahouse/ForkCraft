<script setup lang="ts">
type ViewportMode = 'desktop' | 'mobile'

const props = withDefaults(
  defineProps<{
    src: string
    srcdoc?: string
    title?: string
    caption?: string
    initialViewport?: ViewportMode
  }>(),
  {
    srcdoc: '',
    title: 'ForkCraft 作品在线预览',
    caption: '',
    initialViewport: 'desktop'
  }
)

const viewportMode = ref<ViewportMode>(props.initialViewport)
const reloadSeed = ref(0)

const hasRemoteSrc = computed(() => Boolean(props.src && props.src.trim()))
const hasSrcdoc = computed(() => !hasRemoteSrc.value && Boolean(props.srcdoc && props.srcdoc.trim()))

const frameSrc = computed(() => {
  if (!hasRemoteSrc.value) return ''
  if (reloadSeed.value === 0) return props.src
  const separator = props.src.includes('?') ? '&' : '?'
  return `${props.src}${separator}_r=${reloadSeed.value}`
})

const frameKey = computed(() => (hasRemoteSrc.value ? frameSrc.value : `srcdoc-${reloadSeed.value}`))

function setViewport(mode: ViewportMode) {
  viewportMode.value = mode
}

function reload() {
  reloadSeed.value += 1
}

watch(
  () => [props.src, props.srcdoc],
  () => {
    reloadSeed.value = 0
  }
)

defineExpose({ reload, setViewport })
</script>

<template>
  <section class="fc-sandbox overflow-hidden rounded-[3px] border border-[#E8E8E8] bg-white">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-[#E8E8E8] bg-[#FAFAFA] px-3 py-2">
      <div class="flex min-w-0 items-center gap-2 text-xs">
        <span class="h-2 w-2 shrink-0 rounded-full bg-[#16A34A]"></span>
        <span class="font-semibold text-[#222222]">在线运行</span>
        <span v-if="caption" class="fc-num truncate text-[#858585]">{{ caption }}</span>
      </div>

      <div class="flex items-center gap-1.5 text-xs">
        <button
          type="button"
          class="fc-sandbox-btn"
          :class="viewportMode === 'desktop' ? 'fc-sandbox-btn-active' : ''"
          :aria-pressed="viewportMode === 'desktop'"
          @click="setViewport('desktop')"
        >
          桌面
        </button>
        <button
          type="button"
          class="fc-sandbox-btn"
          :class="viewportMode === 'mobile' ? 'fc-sandbox-btn-active' : ''"
          :aria-pressed="viewportMode === 'mobile'"
          @click="setViewport('mobile')"
        >
          手机
        </button>
        <button
          type="button"
          class="fc-sandbox-btn border-[#DADADA] text-[#606060] hover:border-[#BCBCBC] hover:text-[#222222]"
          @click="reload"
        >
          重跑
        </button>
      </div>
    </div>

    <div class="flex justify-center bg-[#F9F9F9] p-3 sm:p-4">
      <div
        v-if="hasRemoteSrc || hasSrcdoc"
        class="overflow-hidden rounded-[3px] border border-[#E8E8E8] bg-white transition-[width] duration-200"
        :class="viewportMode === 'mobile' ? 'h-[620px] w-[375px] max-w-full' : 'h-[460px] w-full'"
      >
        <iframe
          v-if="hasRemoteSrc"
          :key="frameKey"
          :src="frameSrc"
          :title="title"
          sandbox="allow-scripts allow-forms allow-popups"
          referrerpolicy="no-referrer"
          class="h-full w-full border-0 bg-white"
        ></iframe>
        <iframe
          v-else
          :key="frameKey"
          :srcdoc="props.srcdoc"
          :title="title"
          sandbox="allow-scripts"
          referrerpolicy="no-referrer"
          class="h-full w-full border-0 bg-white"
        ></iframe>
      </div>
      <div
        v-else
        class="flex h-[240px] w-full items-center justify-center rounded-[3px] border border-dashed border-[#DADADA] bg-white px-4 text-center text-xs text-[#858585]"
      >
        暂无可在线运行的预览版本
      </div>
    </div>
  </section>
</template>

<style scoped>
.fc-sandbox-btn {
  border: 1px solid transparent;
  border-radius: 3px;
  padding: 3px 9px;
  font-size: 12px;
  font-weight: 600;
  line-height: 1.5;
  background: transparent;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-sandbox-btn:hover {
  background: #f0f0f0;
  color: #222222;
}

.fc-sandbox-btn-active {
  background: #222222;
  color: #ffffff;
}

.fc-sandbox-btn-active:hover {
  background: #222222;
  color: #ffffff;
}
</style>
