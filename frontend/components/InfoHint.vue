<script setup lang="ts">
const props = withDefaults(
  defineProps<{
    text: string
    label?: string
    align?: 'left' | 'right' | 'center'
  }>(),
  {
    label: '查看说明',
    align: 'left'
  }
)

const open = ref(false)
const pinned = ref(false)
const shift = ref(0)
const rootRef = ref<HTMLElement | null>(null)
const panelRef = ref<HTMLElement | null>(null)
const tooltipId = useId()

const alignClass = computed(() => {
  if (props.align === 'right') return 'right-0'
  if (props.align === 'center') return 'left-1/2 -translate-x-1/2'
  return 'left-0'
})

async function clampToViewport() {
  shift.value = 0
  await nextTick()
  const panel = panelRef.value
  if (!panel || typeof window === 'undefined') return
  const rect = panel.getBoundingClientRect()
  const margin = 8
  if (rect.left < margin) {
    shift.value = margin - rect.left
  } else if (rect.right > window.innerWidth - margin) {
    shift.value = window.innerWidth - margin - rect.right
  }
}

function show() {
  open.value = true
  void clampToViewport()
}

function hide() {
  if (pinned.value) return
  open.value = false
}

function close() {
  pinned.value = false
  open.value = false
}

function toggle() {
  if (open.value && pinned.value) {
    close()
  } else {
    pinned.value = true
    show()
  }
}

function onDocumentPointerDown(event: PointerEvent) {
  if (!open.value) return
  const root = rootRef.value
  if (root && event.target instanceof Node && !root.contains(event.target)) close()
}

function onDocumentKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && open.value) close()
}

onMounted(() => {
  document.addEventListener('pointerdown', onDocumentPointerDown)
  document.addEventListener('keydown', onDocumentKeydown)
})

onBeforeUnmount(() => {
  document.removeEventListener('pointerdown', onDocumentPointerDown)
  document.removeEventListener('keydown', onDocumentKeydown)
})
</script>

<template>
  <span
    ref="rootRef"
    class="relative inline-flex items-center"
    @mouseenter="show"
    @mouseleave="hide"
  >
    <button
      type="button"
      :aria-label="label"
      :aria-describedby="open ? tooltipId : undefined"
      :aria-expanded="open"
      class="inline-flex h-[18px] w-[18px] items-center justify-center rounded-full border border-[#D8D8D8] bg-white text-[11px] font-bold leading-none text-[#858585] transition-colors hover:border-[#FA5C5C] hover:text-[#FA5C5C] focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[rgba(250,92,92,0.5)]"
      @focus="show"
      @blur="hide"
      @click="toggle"
    >
      ?
    </button>
    <span
      v-show="open"
      :id="tooltipId"
      ref="panelRef"
      role="tooltip"
      :class="[
        'absolute top-full z-50 mt-2 w-64 max-w-[calc(100vw-2rem)] rounded-[4px] border border-[#E2E2E2] bg-white px-3 py-2.5 text-xs font-normal leading-relaxed text-[#555555] shadow-[0_6px_20px_rgba(0,0,0,0.08)]',
        alignClass
      ]"
      :style="shift ? { marginLeft: `${shift}px` } : undefined"
    >
      {{ text }}
    </span>
  </span>
</template>