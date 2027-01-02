<script setup lang="ts">
import { computed, defineAsyncComponent, nextTick, onBeforeUnmount, ref, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    open: boolean
    mode: 'html' | 'markdown'
    title: string
    content: string
    sandboxUrl?: string
  }>(),
  {
    sandboxUrl: ''
  }
)

const emit = defineEmits<{
  (e: 'close'): void
}>()

const activeTab = ref<'primary' | 'secondary'>('primary')
const copied = ref(false)
const editorHost = ref<HTMLElement | null>(null)
let editorView: { destroy: () => void } | null = null

const AsyncMdPreview = defineAsyncComponent(async () => {
  const mod = await import('md-editor-v3')
  await import('md-editor-v3/lib/preview.css')
  return mod.MdPreview
})

const lineCount = computed(() => (props.content ? props.content.split(/\r?\n/).length : 0))
const charCount = computed(() => (props.content ? props.content.length : 0))
const previewId = computed(() => `fc-ro-md-${props.title.replace(/[^a-zA-Z0-9]/g, '').slice(0, 12) || 'doc'}`)

function destroyEditor() {
  if (editorView) {
    try {
      editorView.destroy()
    } catch {
      // ignore teardown errors
    }
    editorView = null
  }
}

async function mountCodeMirror() {
  if (!import.meta.client) return
  if (!props.open || props.mode !== 'html' || activeTab.value !== 'primary') return
  await nextTick()
  if (!editorHost.value) return
  destroyEditor()

  const [{ EditorView, basicSetup }, { EditorState }, { html }] = await Promise.all([
    import('codemirror'),
    import('@codemirror/state'),
    import('@codemirror/lang-html')
  ])

  if (!editorHost.value || !props.open || props.mode !== 'html' || activeTab.value !== 'primary') return

  const state = EditorState.create({
    doc: props.content || '',
    extensions: [
      basicSetup,
      html(),
      EditorState.readOnly.of(true),
      EditorView.editable.of(false),
      EditorView.lineWrapping,
      EditorView.theme({
        '&': {
          height: '100%',
          fontSize: '13px',
          backgroundColor: '#FFFFFF'
        },
        '.cm-scroller': {
          fontFamily: 'ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace',
          overflow: 'auto'
        },
        '.cm-gutters': {
          backgroundColor: '#F7F8FA',
          borderRight: '1px solid #E8E8E8',
          color: '#94A3B8'
        },
        '.cm-activeLine': {
          backgroundColor: '#F9FAFB'
        }
      })
    ]
  })

  editorView = new EditorView({
    state,
    parent: editorHost.value
  })
}

async function copyContent() {
  if (!import.meta.client || !props.content) return
  try {
    await navigator.clipboard.writeText(props.content)
    copied.value = true
    window.setTimeout(() => {
      copied.value = false
    }, 1800)
  } catch {
    copied.value = false
  }
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && props.open) {
    emit('close')
  }
}

watch(
  () => [props.open, props.mode, props.content, activeTab.value],
  ([open]) => {
    if (open) {
      if (props.mode === 'html' && activeTab.value === 'primary') {
        void mountCodeMirror()
      } else {
        destroyEditor()
      }
    } else {
      destroyEditor()
      activeTab.value = 'primary'
      copied.value = false
    }
  }
)

watch(
  () => props.open,
  (open) => {
    if (!import.meta.client) return
    if (open) {
      document.addEventListener('keydown', handleKeydown)
      document.body.style.overflow = 'hidden'
    } else {
      document.removeEventListener('keydown', handleKeydown)
      document.body.style.overflow = ''
    }
  }
)

onBeforeUnmount(() => {
  destroyEditor()
  if (import.meta.client) {
    document.removeEventListener('keydown', handleKeydown)
    document.body.style.overflow = ''
  }
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="open"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-3 sm:p-6"
      role="dialog"
      aria-modal="true"
      :aria-label="title"
      @click.self="emit('close')"
    >
      <div class="flex h-[85vh] w-full max-w-5xl flex-col overflow-hidden rounded-[4px] border border-[#DADADA] bg-white shadow-xl">
        <div class="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-[#E8E8E8] bg-[#FAFAFA] px-4 py-3">
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <span
              class="fc-badge"
              :class="mode === 'html'
                ? 'border border-[#FED7AA] bg-[#FFF7ED] text-[#C2410C]'
                : 'border border-[#BFDBFE] bg-[#EFF6FF] text-[#1D4ED8]'"
            >
              {{ mode === 'html' ? 'HTML' : 'Markdown' }}
            </span>
            <h3 class="truncate text-sm font-bold text-[#222222]">{{ title }}</h3>
            <span class="fc-badge border border-[#E2E2E2] bg-white text-[#606060]">只读模式</span>
            <span class="fc-num text-[11px] text-[#858585]">{{ lineCount }} 行 · {{ charCount.toLocaleString() }} 字符</span>
          </div>

          <div class="flex shrink-0 items-center gap-1.5">
            <template v-if="mode === 'html' && sandboxUrl">
              <button
                type="button"
                class="fc-btn fc-btn-sm"
                :class="activeTab === 'primary' ? '!border-[#222222] !bg-[#222222] !text-white' : ''"
                :aria-pressed="activeTab === 'primary'"
                @click="activeTab = 'primary'"
              >
                源码视图
              </button>
              <button
                type="button"
                class="fc-btn fc-btn-sm"
                :class="activeTab === 'secondary' ? '!border-[#FA5C5C] !bg-[#FA5C5C] !text-white' : ''"
                :aria-pressed="activeTab === 'secondary'"
                @click="activeTab = 'secondary'"
              >
                沙箱预览
              </button>
            </template>

            <template v-else-if="mode === 'markdown'">
              <button
                type="button"
                class="fc-btn fc-btn-sm"
                :class="activeTab === 'primary' ? '!border-[#222222] !bg-[#222222] !text-white' : ''"
                :aria-pressed="activeTab === 'primary'"
                @click="activeTab = 'primary'"
              >
                阅读模式
              </button>
              <button
                type="button"
                class="fc-btn fc-btn-sm"
                :class="activeTab === 'secondary' ? '!border-[#222222] !bg-[#222222] !text-white' : ''"
                :aria-pressed="activeTab === 'secondary'"
                @click="activeTab = 'secondary'"
              >
                原始文本
              </button>
            </template>

            <button type="button" class="fc-btn fc-btn-sm" @click="copyContent">
              {{ copied ? '已复制' : '复制内容' }}
            </button>
            <button type="button" class="fc-btn fc-btn-sm" aria-label="关闭" @click="emit('close')">
              关闭
            </button>
          </div>
        </div>

        <div class="min-h-0 flex-1 overflow-auto bg-white">
          <!-- HTML: CodeMirror 6 只读编辑器 -->
          <template v-if="mode === 'html'">
            <div v-show="activeTab === 'primary'" ref="editorHost" class="h-full w-full" />
            <div v-if="activeTab === 'secondary' && sandboxUrl" class="h-full w-full bg-[#F4F4F4]">
              <SandboxFrame :src="sandboxUrl" :title="title" />
            </div>
          </template>

          <!-- Markdown: md-editor-v3 MdPreview 只读阅读模式 -->
          <template v-else>
            <div v-if="activeTab === 'primary'" class="mx-auto max-w-4xl px-5 py-4">
              <ClientOnly>
                <component
                  :is="AsyncMdPreview"
                  :id="previewId"
                  :model-value="content"
                  theme="light"
                  preview-theme="default"
                />
                <template #fallback>
                  <SafeMarkdown :source="content" />
                </template>
              </ClientOnly>
            </div>
            <pre
              v-else
              class="fc-num h-full overflow-auto bg-[#F7F8FA] p-4 text-xs leading-relaxed text-[#334155]"
            ><code>{{ content }}</code></pre>
          </template>
        </div>
      </div>
    </div>
  </Teleport>
</template>
