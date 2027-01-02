<script setup lang="ts">
// 模块职责：导入向导第 1 步「选择来源」—— 文件上传 / 分享链接 / 粘贴文本三种入口。
// 渲染模式：SPA（仅在 /import 工作台内使用，该路由 ssr:false）。
// 关键数据流：本组件只负责把原始文本拿到手（本地读文件 / 服务端抓链接 / 直接粘贴），
//   统一通过 emit('analyze', payload) 交给导入页做 UCAS 解析与脱敏，自身不做任何解析。
//   链接抓取失败时降级为「手动辅助导入」：展示平台导出指引，并把来源链接挂到
//   pendingLinkContext，随后续文件/粘贴内容一起带出（保持来源溯源信息不丢失）。
// 安全边界：文件与粘贴内容仅在浏览器内存中读取，提交解析前绝不上传；
//   链接抓取走后端 /v1/import/fetch-link，不携带用户登录态，仅解析公开分享页。
import {
  CHAT_AGENT_PLATFORMS,
  CODING_AGENT_PLATFORMS,
  recognizeShareUrl,
  type ImportPlatformMeta
} from '~/utils/platforms'
import { SAMPLE_DIALOGUE } from '~/utils/importSample'
import type { UCASSourcePlatform } from '~/utils/ucas'

const props = withDefaults(
  defineProps<{
    externalError?: string
    apiBase?: string
  }>(),
  {
    externalError: '',
    apiBase: '/api'
  }
)

type ImportSourceMode = 'file' | 'link' | 'paste'

interface ImportAnalyzePayload {
  content: string
  fileName?: string
  sourceKind: 'file' | 'paste' | 'sample' | 'link'
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
}

const emit = defineEmits<{
  (e: 'analyze', payload: ImportAnalyzePayload): void
}>()

interface PendingLinkContext {
  url: string
  platform: ImportPlatformMeta
  titleHint?: string
}

interface FetchLinkData {
  status?: string
  content?: string | null
  title?: string
  normalized_url?: string
  detected_platform?: UCASSourcePlatform | null
  reason?: string
  title_hint?: string
  export_guide?: string
}

interface FetchLinkEnvelope {
  code?: number
  message?: string
  data?: FetchLinkData | null
}

interface LinkAssistState {
  url: string
  platform: ImportPlatformMeta
  reason: string
  titleHint: string
  exportGuide: string
}

// ==================== 1. 常量、模式定义与响应式状态 ====================
const MAX_FILE_SIZE = 20 * 1024 * 1024
const ALLOWED_EXTENSIONS = ['.json', '.md', '.txt', '.html', '.htm']
const LINK_FETCH_TIMEOUT_MS = 25000
const QUICK_CHAT_IDS: UCASSourcePlatform[] = ['deepseek', 'doubao', 'kimi', 'qwen', 'zhipu', 'yuanbao']

const modes: { id: ImportSourceMode; label: string }[] = [
  { id: 'file', label: '上传文件' },
  { id: 'link', label: '分享链接' },
  { id: 'paste', label: '粘贴文本' }
]

const activeMode = ref<ImportSourceMode>('file')
const fileInputRef = ref<HTMLInputElement | null>(null)
const isDragging = ref(false)
const dragDepth = ref(0)
const localError = ref('')
const pasteText = ref('')

const pendingLinkContext = ref<PendingLinkContext | null>(null)
const linkInput = ref('')
const fetchingLink = ref(false)
const linkError = ref('')
const linkAssist = ref<LinkAssistState | null>(null)
const activeQuickPlatformId = ref<UCASSourcePlatform | null>(null)

const resolvedApiBase = computed(() => (props.apiBase || '/api').replace(/\/+$/, ''))
const displayError = computed(() => localError.value || props.externalError || '')
const errorMessage = computed(() => linkError.value || displayError.value)
const linkRecognition = computed(() => recognizeShareUrl(linkInput.value))
const hasLinkInput = computed(() => linkInput.value.trim().length > 0)
const activeModeHint = computed(() => {
  if (activeMode.value === 'link') return '仅解析公开分享链接，不会携带你的登录态'
  if (activeMode.value === 'paste') return '粘贴内容仅在当前浏览器内存解析'
  return '支持最大 20MB，仅在当前浏览器内存解析，提交前绝不上传服务器'
})
const linkWarnText = computed(() => {
  const error = linkRecognition.value.error || ''
  if (error && error.includes('https://')) {
    return `${error}，建议改用「上传文件」或「粘贴文本」导入。`
  }
  if (error) {
    return `${error}。仅支持 https:// 公开分享链接，建议改用「上传文件」或「粘贴文本」导入。`
  }
  return '仅支持 https:// 公开分享链接，建议改用「上传文件」或「粘贴文本」导入。'
})

const formatHints = [
  { ext: '.json', label: '对话导出' },
  { ext: '.md', label: '研报 / 对话' },
  { ext: '.html', label: '单文件网页' },
  { ext: '.txt', label: '纯文本对话' }
]

const quickPlatforms: ImportPlatformMeta[] = [
  ...CODING_AGENT_PLATFORMS,
  ...CHAT_AGENT_PLATFORMS.filter((item) => QUICK_CHAT_IDS.includes(item.id))
]

const activeQuickPlatform = computed(
  () => quickPlatforms.find((item) => item.id === activeQuickPlatformId.value) ?? null
)

const trustGroups = [
  { key: 'coding', title: '编程智能体', items: CODING_AGENT_PLATFORMS },
  {
    key: 'chat',
    title: '国内对话平台',
    items: CHAT_AGENT_PLATFORMS.filter((item) => item.id !== 'manual')
  }
]

// ==================== 2. 模式切换与来源链接关联 ====================
// 把「已识别但需手动导出」的链接上下文挂起，并切换到文件/粘贴模式；
// 后续 emit('analyze') 时经 linkAnalysisMeta() 合并进 payload，保留来源 URL 与平台线索。
function linkAnalysisMeta(): {
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
} {
  const context = pendingLinkContext.value
  if (!context) return {}
  const meta: { sourceUrl?: string; platformHint?: UCASSourcePlatform | null; titleHint?: string } = {
    sourceUrl: context.url,
    platformHint: context.platform.id
  }
  if (context.titleHint?.trim()) meta.titleHint = context.titleHint.trim()
  return meta
}

function clearPendingLink() {
  pendingLinkContext.value = null
}

function switchMode(mode: ImportSourceMode) {
  if (activeMode.value === mode) return
  activeMode.value = mode
  localError.value = ''
  linkError.value = ''
  if (mode !== 'link') linkAssist.value = null
}

function onTabKeydown(event: KeyboardEvent, index: number) {
  if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return
  event.preventDefault()
  const direction = event.key === 'ArrowRight' ? 1 : -1
  const next = modes[(index + direction + modes.length) % modes.length]
  if (!next) return
  switchMode(next.id)
  if (typeof document !== 'undefined') {
    document.getElementById(`import-tab-${next.id}`)?.focus()
  }
}

watch(linkInput, () => {
  linkAssist.value = null
  linkError.value = ''
})

function attachPendingLink(
  url: string,
  platform: ImportPlatformMeta,
  nextMode: 'file' | 'paste',
  titleHint = ''
) {
  pendingLinkContext.value = titleHint.trim()
    ? { url, platform, titleHint: titleHint.trim() }
    : { url, platform }
  linkAssist.value = null
  linkError.value = ''
  localError.value = ''
  activeMode.value = nextMode
}

function toggleQuickPlatform(id: UCASSourcePlatform) {
  activeQuickPlatformId.value = activeQuickPlatformId.value === id ? null : id
}

function showManualAssist(options: {
  url: string
  platform: ImportPlatformMeta
  reason: string
  titleHint: string
  exportGuide: string
}) {
  linkAssist.value = {
    url: options.url,
    platform: options.platform,
    reason: options.reason,
    titleHint: options.titleHint,
    exportGuide: options.exportGuide || options.platform.exportGuide
  }
}

// ==================== 3. 分享链接解析（服务端抓取 + 手动辅助降级） ====================
async function submitLink() {
  if (fetchingLink.value) return
  if (!linkInput.value.trim()) return
  localError.value = ''
  linkError.value = ''
  linkAssist.value = null

  const recognition = linkRecognition.value
  const platform = recognition.platform
  if (!recognition.valid || !recognition.normalizedUrl) {
    linkError.value = recognition.error || '链接格式不正确，请检查后重试'
    return
  }
  const normalizedUrl = recognition.normalizedUrl || linkInput.value.trim()
  const extractedTitleHint = recognition.extractedTitle || ''

  fetchingLink.value = true
  // 25s 超时兜底：服务端动态渲染抓取可能较慢，超时后走 catch 分支降级为手动辅助导入。
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), LINK_FETCH_TIMEOUT_MS)
  try {
    const response = await fetch(`${resolvedApiBase.value}/v1/import/fetch-link`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ url: normalizedUrl }),
      signal: controller.signal
    })

    let envelope: FetchLinkEnvelope | null = null
    try {
      envelope = (await response.json()) as FetchLinkEnvelope
    } catch {
      envelope = null
    }

    if (envelope && typeof envelope.code === 'number' && envelope.code !== 0) {
      linkError.value = envelope.message || '链接解析失败，请稍后重试或改用文件上传。'
      return
    }

    const data = envelope && envelope.code === 0 ? envelope.data : undefined
    const mergedTitleHint = data?.title_hint || extractedTitleHint
    if (data?.status === 'extracted' && data.content) {
      emit('analyze', {
        content: data.content,
        fileName: data.title || '分享链接导入',
        sourceKind: 'link',
        sourceUrl: data.normalized_url || normalizedUrl,
        platformHint: data.detected_platform || platform?.id || null,
        titleHint: mergedTitleHint || undefined
      })
      return
    }

    if (data?.status === 'manual_assist' && platform) {
      showManualAssist({
        url: data.normalized_url || normalizedUrl,
        platform,
        reason: data.reason || '该分享页依赖浏览器动态渲染或登录态，暂无法服务端直抓正文。',
        titleHint: mergedTitleHint,
        exportGuide: data.export_guide || ''
      })
      return
    }

    if (platform) {
      showManualAssist({
        url: normalizedUrl,
        platform,
        reason: data?.reason || '服务端暂时无法直接抓取该分享页正文，请按平台指引导出后上传或粘贴。',
        titleHint: mergedTitleHint,
        exportGuide: data?.export_guide || ''
      })
      return
    }

    linkError.value = envelope?.message || '链接解析失败，请稍后重试或改用文件上传。'
  } catch {
    if (platform) {
      showManualAssist({
        url: normalizedUrl,
        platform,
        reason: '解析请求超时或网络暂不可达，已为你准备好该平台的导出指引，可先导出文件或粘贴对话继续导入。',
        titleHint: extractedTitleHint,
        exportGuide: ''
      })
      return
    }
    linkError.value = '网络异常，暂时无法解析该链接，请检查网络后重试。'
  } finally {
    clearTimeout(timer)
    fetchingLink.value = false
  }
}

function onLinkKeydown(event: KeyboardEvent) {
  if (event.isComposing || event.shiftKey) return
  event.preventDefault()
  void submitLink()
}

// ==================== 4. 文件读取（拖拽 / 选择）与粘贴提交 ====================
function triggerFilePicker() {
  fileInputRef.value?.click()
}

function onDropzoneKeydown(event: KeyboardEvent) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    triggerFilePicker()
  }
}

// dragDepth 计数器：dragenter/dragleave 会在子元素间冒泡成对触发，
// 只有计数归零才真正退出高亮，避免拖拽经过内部图标时闪烁。
function onDragEnter(event: DragEvent) {
  event.preventDefault()
  dragDepth.value += 1
  isDragging.value = true
}

function onDragOver(event: DragEvent) {
  event.preventDefault()
}

function onDragLeave(event: DragEvent) {
  event.preventDefault()
  dragDepth.value = Math.max(0, dragDepth.value - 1)
  if (dragDepth.value === 0) isDragging.value = false
}

function onDrop(event: DragEvent) {
  event.preventDefault()
  dragDepth.value = 0
  isDragging.value = false
  const file = event.dataTransfer?.files?.[0]
  if (file) void readFile(file)
}

function onFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) void readFile(file)
  input.value = ''
}

function hasAllowedExtension(name: string): boolean {
  const lower = name.toLowerCase()
  return ALLOWED_EXTENSIONS.some(ext => lower.endsWith(ext))
}

async function readFile(file: File) {
  localError.value = ''
  if (!hasAllowedExtension(file.name)) {
    localError.value = `不支持的文件类型：${file.name}。仅支持 .json / .md / .txt / .html / .htm 文件。`
    return
  }
  if (file.size > MAX_FILE_SIZE) {
    localError.value = `文件过大：${file.name}（${(file.size / 1024 / 1024).toFixed(1)}MB），请控制在 20MB 以内。`
    return
  }
  try {
    const content = await file.text()
    if (!content.trim()) {
      localError.value = `文件内容为空：${file.name}，请更换包含对话记录的文件。`
      return
    }
    emit('analyze', {
      content,
      fileName: file.name,
      sourceKind: 'file',
      ...linkAnalysisMeta()
    })
  } catch {
    localError.value = `读取文件失败：${file.name}，请重试或改用直接粘贴文本。`
  }
}

function submitPaste() {
  const content = pasteText.value
  if (!content.trim()) return
  localError.value = ''
  emit('analyze', { content, sourceKind: 'paste', ...linkAnalysisMeta() })
}

function clearPaste() {
  pasteText.value = ''
  localError.value = ''
}

function useSample() {
  localError.value = ''
  linkError.value = ''
  emit('analyze', {
    content: SAMPLE_DIALOGUE,
    fileName: '3d-solar-system-sample.md',
    sourceKind: 'sample',
    titleHint: '3D 太阳系交互网页'
  })
}
</script>

<template>
  <section class="fc-card mx-auto max-w-[780px] p-5 sm:p-8">
    <div
      v-if="pendingLinkContext"
      class="mb-4 flex flex-wrap items-center gap-x-2 gap-y-1.5 rounded-[4px] border border-[#CDE5D5] bg-[#F3FAF5] px-3 py-2 text-[11px] leading-relaxed text-[#2F6B4A]"
    >
      <span class="shrink-0 font-semibold">已关联来源链接：</span>
      <span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
        <span class="inline-flex min-w-0 items-center gap-1.5">
          <img
            :src="pendingLinkContext.platform.iconUrl"
            alt=""
            width="16"
            height="16"
            class="h-4 w-4 shrink-0 object-contain"
            decoding="async"
          >
          <span class="shrink-0 font-medium text-[#222222]">{{ pendingLinkContext.platform.label }}</span>
        </span>
        <span
          v-if="pendingLinkContext.titleHint"
          class="min-w-0 max-w-full break-all rounded-[3px] bg-white px-1.5 py-0.5 text-[11px] font-medium text-[#2F6B4A]"
        >
          标题线索：{{ pendingLinkContext.titleHint }}
        </span>
        <span
          class="min-w-0 max-w-full break-all font-mono text-[11px] text-[#606060]"
          :title="pendingLinkContext.url"
        >
          {{ pendingLinkContext.url }}
        </span>
      </span>
      <button
        type="button"
        class="shrink-0 rounded-[3px] px-2 py-1 text-[11px] font-semibold text-[#2F6B4A] transition-colors hover:bg-[#E3F3E9]"
        @click="clearPendingLink"
      >
        解除关联
      </button>
    </div>

    <div
      role="tablist"
      aria-label="导入来源方式"
      class="grid grid-cols-3 gap-1 rounded-[8px] bg-[#F2F1ED] p-1"
    >
      <button
        v-for="(mode, index) in modes"
        :id="`import-tab-${mode.id}`"
        :key="mode.id"
        type="button"
        role="tab"
        :aria-selected="activeMode === mode.id"
        :aria-controls="`import-panel-${mode.id}`"
        :tabindex="activeMode === mode.id ? 0 : -1"
        class="min-w-0 rounded-[6px] px-2 py-2 text-xs font-semibold transition-all"
        :class="activeMode === mode.id
          ? 'bg-white text-[#18181B] shadow-sm'
          : 'text-[#52525B] hover:text-[#18181B]'"
        @click="switchMode(mode.id)"
        @keydown="onTabKeydown($event, index)"
      >
        {{ mode.label }}
      </button>
    </div>

    <div
      v-if="activeMode === 'file'"
      id="import-panel-file"
      role="tabpanel"
      aria-labelledby="import-tab-file"
      class="mt-4 min-w-0"
    >
      <div
        role="button"
        tabindex="0"
        :aria-label="isDragging ? '松开鼠标导入文件' : '拖拽对话导出文件到这里，或点击选择文件'"
        class="flex min-h-[250px] cursor-pointer flex-col items-center justify-center gap-4 rounded-[8px] border-2 border-dashed px-4 py-8 text-center transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[rgba(229,72,77,0.45)]"
        :class="isDragging
          ? 'border-[#E5484D] bg-[#FFF5F5]'
          : 'border-[#DCDAD4] bg-[#FAF9F6] hover:border-[#E5484D]/55 hover:bg-[#FFF9F9]'"
        @click="triggerFilePicker"
        @keydown="onDropzoneKeydown"
        @dragenter="onDragEnter"
        @dragover="onDragOver"
        @dragleave="onDragLeave"
        @drop="onDrop"
      >
        <div class="flex h-[52px] w-[52px] items-center justify-center rounded-full bg-[#FFF1F2] text-[#E5484D]">
          <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
            <path d="M14 3v5h5" />
            <path d="M12 17v-5" />
            <path d="M9.5 14.5 12 12l2.5 2.5" />
          </svg>
        </div>

        <p class="max-w-[520px] text-sm font-medium leading-relaxed text-[#18181B] sm:text-base">
          {{ isDragging ? '松开鼠标，立即在本地智能识别' : '拖拽对话导出文件到这里，或点击选择文件' }}
        </p>

        <div class="flex flex-wrap justify-center gap-2">
          <span
            v-for="item in formatHints"
            :key="item.ext"
            class="inline-flex items-center gap-1.5 rounded-full border border-black/[0.08] bg-white px-2.5 py-1 text-[11px] leading-none text-[#52525B]"
          >
            <code class="font-mono text-[11px] font-semibold text-[#E5484D]">{{ item.ext }}</code>
            <span>{{ item.label }}</span>
          </span>
        </div>

        <p class="text-xs leading-relaxed text-[#8A8A93]">
          最大 20MB，文件仅在当前浏览器内存解析
        </p>

        <input
          ref="fileInputRef"
          type="file"
          accept=".json,.md,.txt,.html,.htm,application/json,text/markdown,text/html,text/plain"
          class="hidden"
          @click.stop
          @change="onFileChange"
        >
      </div>
    </div>

    <div
      v-else-if="activeMode === 'link'"
      id="import-panel-link"
      role="tabpanel"
      aria-labelledby="import-tab-link"
      class="mt-4 min-w-0"
    >
      <div class="flex flex-col gap-2 sm:flex-row sm:items-start">
        <div class="flex min-w-0 flex-1 items-start gap-2 rounded-[6px] border border-[#DCDAD4] bg-white px-2.5 py-2 focus-within:border-[#E5484D] focus-within:ring-2 focus-within:ring-[rgba(229,72,77,0.14)]">
          <span class="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center">
            <img
              v-if="linkRecognition.platform"
              :src="linkRecognition.platform.iconUrl"
              alt=""
              width="20"
              height="20"
              class="h-5 w-5 object-contain"
              decoding="async"
            >
            <svg
              v-else
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="#858585"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
              class="h-5 w-5"
            >
              <path d="M10 13a5 5 0 0 0 7.07 0l2.12-2.12a5 5 0 0 0-7.07-7.07L10.9 4.9" />
              <path d="M14 11a5 5 0 0 0-7.07 0L4.81 13.12a5 5 0 0 0 7.07 7.07l1.22-1.22" />
            </svg>
          </span>
          <label for="share-link-input" class="sr-only">分享链接或分享口令</label>
          <textarea
            id="share-link-input"
            v-model="linkInput"
            rows="2"
            autocomplete="off"
            spellcheck="false"
            class="min-h-[40px] min-w-0 flex-1 resize-none border-0 bg-transparent p-0 text-[13px] leading-relaxed text-[#222222] outline-none placeholder:text-[#A3A3A3]"
            placeholder="直接粘贴分享链接，或整段分享口令，如：【WorkBuddy】标题 + https://workbuddy.link/..."
            @keydown.enter="onLinkKeydown"
          />
        </div>
        <button
          type="button"
          class="fc-btn fc-btn-primary w-full shrink-0 whitespace-normal sm:w-auto"
          :disabled="fetchingLink || !linkInput.trim()"
          @click="submitLink"
        >
          {{ fetchingLink ? '智能解析中（支持动态渲染）…' : '分析并抓取链接 →' }}
        </button>
      </div>

      <div v-if="hasLinkInput" class="mt-2" role="status" aria-live="polite">
        <div
          v-if="linkRecognition.valid && linkRecognition.platform"
          class="min-w-0 rounded-[3px] bg-[#ECFDF5] px-2.5 py-2 text-[11px] leading-relaxed"
        >
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span class="fc-badge inline-flex shrink-0 items-center gap-1 bg-white text-[#15803D]">
              <img
                :src="linkRecognition.platform.iconUrl"
                alt=""
                width="14"
                height="14"
                class="h-3.5 w-3.5 shrink-0 object-contain"
                decoding="async"
              >
              已识别为 {{ linkRecognition.platform.label }}
            </span>
            <span
              v-if="linkRecognition.fromRichText && linkRecognition.extractedTitle"
              class="fc-badge min-w-0 max-w-full break-all bg-white text-[#2F6B4A]"
            >
              提取标题：{{ linkRecognition.extractedTitle }}
            </span>
          </div>
          <p
            v-if="linkRecognition.fromRichText && linkRecognition.normalizedUrl"
            class="mt-1.5 break-all font-mono text-[11px] leading-relaxed text-[#444444]"
          >
            提取链接：{{ linkRecognition.normalizedUrl }}
          </p>
          <p class="mt-1.5 break-words text-[#2F6B4A]">
            {{ linkRecognition.platform.exportGuide }}
          </p>
        </div>
        <div
          v-else
          class="flex items-start gap-1.5 rounded-[3px] bg-[#FFF6E0] px-2.5 py-2 text-[11px] leading-relaxed text-[#B45309]"
        >
          <svg class="mt-0.5 h-3.5 w-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <circle cx="12" cy="12" r="9" />
            <path d="M12 8v5" />
            <path d="M12 16h.01" />
          </svg>
          <span class="min-w-0 break-words">{{ linkWarnText }}</span>
        </div>
      </div>

      <div
        v-if="linkAssist"
        class="mt-4 min-w-0 rounded-[6px] border border-[#E5E7EB] bg-[#FBFBFC] p-4"
      >
        <div class="flex items-start gap-3">
          <img
            :src="linkAssist.platform.iconUrl"
            alt=""
            width="24"
            height="24"
            class="mt-0.5 h-6 w-6 shrink-0 object-contain"
            decoding="async"
          >
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span class="text-sm font-semibold text-[#222222]">{{ linkAssist.platform.label }}</span>
              <span class="fc-badge bg-[#FFF6E0] text-[#B45309]">需手动辅助导入</span>
            </div>
            <p v-if="linkAssist.titleHint" class="mt-1 break-words text-xs font-medium leading-relaxed text-[#222222]">
              标题线索：{{ linkAssist.titleHint }}
            </p>
            <p class="mt-1 break-all font-mono text-[11px] leading-relaxed text-[#606060]">
              {{ linkAssist.url }}
            </p>
          </div>
        </div>

        <p class="mt-3 break-words text-xs leading-relaxed text-[#606060]">{{ linkAssist.reason }}</p>

        <div class="mt-3 rounded-[4px] border border-[#E8E8E8] bg-white p-3">
          <p class="text-[11px] font-semibold text-[#222222]">专属导出指引</p>
          <p class="mt-1 break-words text-[11px] leading-relaxed text-[#606060]">{{ linkAssist.exportGuide }}</p>
        </div>

        <div class="mt-3 flex flex-col gap-2 sm:flex-row sm:flex-wrap">
          <button
            type="button"
            class="fc-btn fc-btn-sm fc-btn-primary w-full whitespace-normal text-center sm:w-auto"
            @click="attachPendingLink(linkAssist.url, linkAssist.platform, 'file', linkAssist.titleHint)"
          >
            上传导出文件并关联此链接 →
          </button>
          <button
            type="button"
            class="fc-btn fc-btn-sm fc-btn-secondary w-full whitespace-normal text-center sm:w-auto"
            @click="attachPendingLink(linkAssist.url, linkAssist.platform, 'paste', linkAssist.titleHint)"
          >
            粘贴对话内容并关联此链接 →
          </button>
        </div>
      </div>

      <div class="mt-5 min-w-0">
        <p class="text-xs font-semibold text-[#606060]">主流智能体导出与分享速查</p>
        <div class="mt-2 flex flex-wrap gap-1.5">
          <button
            v-for="platform in quickPlatforms"
            :key="platform.id"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] leading-none transition-colors"
            :class="activeQuickPlatformId === platform.id
              ? 'border-[#FA5C5C] bg-[#FFF5F5] text-[#222222]'
              : 'border-[#E8E8E8] bg-white text-[#606060] hover:border-[#CFCFCF] hover:bg-[#FAFAFA]'"
            :aria-pressed="activeQuickPlatformId === platform.id"
            @click="toggleQuickPlatform(platform.id)"
          >
            <img
              :src="platform.iconUrl"
              alt=""
              width="16"
              height="16"
              class="h-4 w-4 shrink-0 object-contain"
              loading="lazy"
              decoding="async"
            >
            <span>{{ platform.label }}</span>
          </button>
        </div>

        <div
          v-if="activeQuickPlatform"
          class="mt-2 min-w-0 rounded-[4px] border border-[#EFEFEF] bg-[#FAFAFA] px-3 py-2.5"
        >
          <p class="flex items-center gap-1.5 text-[11px] font-semibold text-[#222222]">
            <img
              :src="activeQuickPlatform.iconUrl"
              alt=""
              width="16"
              height="16"
              class="h-4 w-4 shrink-0 object-contain"
              loading="lazy"
              decoding="async"
            >
            <span>{{ activeQuickPlatform.label }} 导出与分享</span>
          </p>
          <p class="mt-1.5 break-words text-[11px] leading-relaxed text-[#606060]">
            <span class="font-semibold text-[#222222]">导出：</span>{{ activeQuickPlatform.exportGuide }}
          </p>
          <p
            v-if="activeQuickPlatform.shareExample"
            class="mt-1 break-all font-mono text-[11px] leading-relaxed text-[#606060]"
          >
            分享示例：{{ activeQuickPlatform.shareExample }}
          </p>
        </div>
      </div>
    </div>

    <div
      v-else
      id="import-panel-paste"
      role="tabpanel"
      aria-labelledby="import-tab-paste"
      class="mt-4 min-w-0"
    >
      <div class="rounded-[6px] border border-[#EFEFEF] bg-[#FAFAFA] p-3 sm:p-4">
        <label for="paste-dialogue-input" class="mb-2 block text-xs font-semibold text-[#222222]">
          粘贴对话内容或导出源码
        </label>
        <textarea
          id="paste-dialogue-input"
          v-model="pasteText"
          rows="10"
          class="fc-input font-mono text-xs"
          placeholder="粘贴 User: / Assistant: 对话记录、导出的 JSON、Markdown 研报或单文件 HTML 源码…"
        />
        <div class="mt-3 flex flex-wrap items-center justify-between gap-3">
          <button
            type="button"
            class="fc-btn fc-btn-sm fc-btn-ghost"
            :disabled="!pasteText"
            @click="clearPaste"
          >
            清空
          </button>
          <button
            type="button"
            class="fc-btn fc-btn-primary"
            :disabled="!pasteText.trim()"
            @click="submitPaste"
          >
            开始智能识别 →
          </button>
        </div>
      </div>
    </div>

    <div
      v-if="errorMessage"
      role="alert"
      class="mt-4 flex items-start gap-2 rounded-[6px] border border-[#F5C2C2] bg-[#FFF5F5] px-3.5 py-3 text-xs leading-relaxed text-[#B42318] sm:text-sm"
    >
      <svg class="mt-0.5 h-4 w-4 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="12" cy="12" r="9" />
        <path d="M12 8v5" />
        <path d="M12 16h.01" />
      </svg>
      <span class="min-w-0 break-words">{{ errorMessage }}</span>
    </div>

    <div class="mt-5 flex flex-wrap items-center justify-between gap-3">
      <p v-if="activeMode !== 'file'" class="min-w-0 flex-1 text-[11px] leading-relaxed text-[#8A8A93]">{{ activeModeHint }}</p>
      <span v-else class="text-xs text-[#8A8A93]">手头没有现成文件？</span>
      <button
        type="button"
        class="fc-btn fc-btn-sm fc-btn-secondary shrink-0"
        @click="useSample"
      >
        体验示例对话
      </button>
    </div>

    <div v-if="activeMode !== 'link'" class="mt-6 border-t border-black/[0.06] pt-5">
      <p class="text-xs font-semibold text-[#52525B]">支持自动识别主流平台导出</p>
      <div class="mt-3 space-y-3">
        <div v-for="group in trustGroups" :key="group.key" class="min-w-0">
          <p class="text-[11px] font-medium text-[#8A8A93]">{{ group.title }}</p>
          <div class="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-2">
            <span
              v-for="platform in group.items"
              :key="platform.id"
              class="inline-flex items-center gap-1.5 text-xs text-[#52525B]"
            >
              <img
                :src="platform.iconUrl"
                :alt="platform.label"
                width="18"
                height="18"
                loading="lazy"
                decoding="async"
                class="h-[18px] w-[18px] shrink-0 object-contain"
              >
              <span>{{ platform.label }}</span>
            </span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
