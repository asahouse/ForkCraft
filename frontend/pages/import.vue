<script setup lang="ts">
import { maskText, maskUCAS, scanText } from '~/composables/useRedactor'
import { getImportPlatformMeta } from '~/utils/platforms'
import { analyzeImportFile } from '~/utils/ucas'
import type {
  ImportAnalysisResult,
  UCASCategory,
  UCASDocument,
  UCASSourcePlatform
} from '~/utils/ucas'

useHead({ title: '上传作品 — ForkCraft 复刻工坊' })

type StepId = 1 | 2 | 3
type DocNode = UCASDocument['nodes'][number]
type DetectedArtifact = ImportAnalysisResult['detectedArtifacts'][number]

interface ImportAnalyzePayload {
  content: string
  fileName?: string
  sourceKind: 'file' | 'paste' | 'sample' | 'link'
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
}

interface FieldErrorItem {
  field: string
  message: string
}

interface ImportEnvelope {
  code?: number
  message?: string
  request_id?: string
  data?: {
    project_id?: string
    slug?: string
    errors?: FieldErrorItem[]
  } | null
}

interface PreviewNode {
  key: string | number
  index: number
  role: DocNode['role']
  modelName: string
  summary: string
  artifacts: DetectedArtifact[]
}

const config = useRuntimeConfig()
const { openAuthModal } = useAuthModal()

const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

const steps: { id: StepId; title: string }[] = [
  { id: 1, title: '导入来源' },
  { id: 2, title: '智能识别与确认' },
  { id: 3, title: '隐私脱敏与创建' }
]

const categoryOptions: { id: UCASCategory; label: string; hint: string }[] = [
  { id: 'html_app', label: '可运行 HTML 网页', hint: '单文件交互页面、可视化大屏、小游戏等' },
  { id: 'doc_report', label: '商业研报与图文', hint: '结构化长文、行业研报、图文分析等' },
  { id: 'image_gallery', label: '图文对比画廊', hint: '多图对比、设计稿评审、分步骤图文等' }
]

const currentStep = ref<StepId>(1)
const analysis = ref<ImportAnalysisResult | null>(null)
const workingDoc = ref<UCASDocument | null>(null)
const rawSourceText = ref('')
const sourceLabel = ref('')
const loadedFromExtension = ref(false)
const sourceError = ref('')
const workTitle = ref('')
const selectedPlatform = ref<UCASSourcePlatform | null>(null)
const selectedCategory = ref<UCASCategory | null>(null)
const platformStepWarning = ref('')
const maskNotice = ref('')
const redactionConfirmed = ref(false)
const submitting = ref(false)
const submitError = ref('')
const fieldErrors = ref<FieldErrorItem[]>([])

const pageHeadingRef = ref<HTMLElement | null>(null)
const platformSectionRef = ref<HTMLElement | null>(null)

watch(selectedPlatform, (value) => {
  if (value) platformStepWarning.value = ''
})

const selectedPlatformInfo = computed(() => {
  const meta = getImportPlatformMeta(selectedPlatform.value)
  if (!meta) return { label: '未选择平台', iconUrl: '' }
  return { label: meta.label, iconUrl: meta.iconUrl }
})

const sourceUrlHref = computed(() => {
  const url = (workingDoc.value?.source_url || '').trim()
  return /^https:\/\//i.test(url) ? url : ''
})

const selectedCategoryLabel = computed(() => {
  const current = selectedCategory.value || analysis.value?.detectedCategory
  const found = categoryOptions.find((item) => item.id === current)
  return found?.label || '未分类'
})

const categoryReasonText = computed(() => {
  const result = analysis.value
  if (!result) return ''
  return selectedCategory.value === result.detectedCategory
    ? result.categoryReason
    : '已按你的选择调整'
})

const totalHitCount = computed(() => {
  let total = scanText(workTitle.value).length
  const doc = workingDoc.value
  if (!doc) return total
  for (const node of doc.nodes) {
    total += scanText(node.content).length
    if (node.reasoning) total += scanText(node.reasoning).length
    for (const artifact of node.artifacts ?? []) {
      if (artifact.source_code) total += scanText(artifact.source_code).length
    }
  }
  return total
})

const previewNodes = computed<PreviewNode[]>(() => {
  const doc = workingDoc.value
  if (!doc) return []
  const detected = analysis.value?.detectedArtifacts ?? []
  return doc.nodes.slice(0, 8).map((node, index) => {
    const detectedForNode = detected.filter((item) => item.nodeIndex === index)
    const artifacts: DetectedArtifact[] =
      detectedForNode.length > 0
        ? detectedForNode
        : (node.artifacts ?? []).map((artifact) => ({
            type: artifact.artifact_type,
            title: artifact.title,
            nodeIndex: index
          }))
    return {
      key: node.client_id || index,
      index,
      role: node.role,
      modelName: node.model_name ?? '',
      summary: summarizeContent(node.content),
      artifacts
    }
  })
})

const formattedFieldErrors = computed(() =>
  fieldErrors.value.map((item) => ({
    field: describeField(item.field),
    message: translateMessage(item.message)
  }))
)

const fieldMessageMap: Record<string, string> = {
  'schema_version must be 1.0': '版本号必须为 1.0',
  'unsupported source_platform': '来源平台不在支持范围内',
  'unsupported category': '作品类型不在支持范围内',
  'title must not be empty': '作品标题不能为空',
  'title exceeds 200 characters': '作品标题不能超过 200 个字符',
  'nodes count must be between 1 and 100': '对话节点数量需在 1 至 100 之间',
  'client_id must not be empty': '节点编号不能为空',
  'duplicate client_id': '存在重复的节点编号',
  'unsupported role': '对话角色不受支持',
  'content must not be empty': '对话内容不能为空',
  'unsupported artifact_type': '产物类型不受支持',
  'source_code exceeds 524288 bytes': '产物源码超过 512KB 限制',
  'node must not be its own parent': '节点不能指向自身作为上一轮',
  'parent_client_id references an unknown node': '上一轮引用的节点不存在',
  'parent chain contains a cycle': '对话节点之间存在循环引用',
  'redaction_confirmed must be true': '请先勾选“我已确认完成隐私脱敏检查”',
  'invalid JSON body': '提交数据格式有误',
  'request body exceeds 20MB limit': '导入内容超过 20MB 限制'
}

function translateMessage(message: string): string {
  return fieldMessageMap[message] || message || '内容格式不正确，请检查后重试'
}

function describeField(field: string): string {
  if (field === 'schema_version') return '协议版本'
  if (field === 'source_platform') return '来源平台'
  if (field === 'category') return '作品类型'
  if (field === 'title') return '作品标题'
  if (field === 'nodes') return '对话节点'
  if (field === 'redaction_confirmed') return '脱敏确认'
  if (field === 'document') return '导入内容'

  const nodeMatch = /^nodes\[(\d+)\](?:\.(.+))?$/.exec(field)
  if (nodeMatch) {
    const index = Number(nodeMatch[1]) + 1
    const sub = nodeMatch[2] || ''
    if (sub === 'client_id') return `第 ${index} 个对话节点的节点编号`
    if (sub === 'role') return `第 ${index} 个对话节点的角色`
    if (sub === 'content') return `第 ${index} 个对话节点的内容`
    if (sub === 'parent_client_id') return `第 ${index} 个对话节点的上一轮引用`
    if (sub === 'artifacts') return `第 ${index} 个对话节点的产物列表`
    if (sub.startsWith('artifacts[')) {
      const artMatch = /^artifacts\[(\d+)\](?:\.(.+))?$/.exec(sub)
      if (artMatch) {
        const artIndex = Number(artMatch[1]) + 1
        const artSub = artMatch[2] || ''
        if (artSub === 'artifact_type') return `第 ${index} 个对话节点的第 ${artIndex} 个产物类型`
        if (artSub === 'source_code') return `第 ${index} 个对话节点的第 ${artIndex} 个产物源码`
        return `第 ${index} 个对话节点的第 ${artIndex} 个产物`
      }
    }
    return `第 ${index} 个对话节点`
  }
  return '内容'
}

function summarizeContent(content: string): string {
  const normalized = (content ?? '').replace(/\s+/g, ' ').trim()
  if (!normalized) return '（无文本内容）'
  return normalized.length > 120 ? `${normalized.slice(0, 120)}…` : normalized
}

function roleLabel(role: DocNode['role']): string {
  if (role === 'system') return 'System Prompt'
  if (role === 'user') return '用户'
  return '模型回复'
}

function roleBadgeClass(role: DocNode['role']): string {
  if (role === 'system') return 'bg-[#F1F1F1] text-[#606060]'
  if (role === 'user') return 'bg-[#FFF0F0] text-[#FA5C5C]'
  return 'bg-[#ECFDF5] text-[#15803D]'
}

function artifactLabel(artifact: DetectedArtifact): string {
  const typeLabel = artifact.type.toUpperCase()
  const title = (artifact.title || '').trim()
  return title ? `${typeLabel} · ${title}` : typeLabel
}

function isStepUnlocked(step: StepId): boolean {
  if (step === 1) return true
  if (!analysis.value || !workingDoc.value) return false
  if (step === 3) return Boolean(selectedPlatform.value)
  return true
}

function stepButtonClass(step: StepId): string {
  if (step === currentStep.value) return 'border-[#FA5C5C] bg-[#FFF5F5] text-[#222222]'
  if (!isStepUnlocked(step)) return 'border-[#ECECEC] bg-[#FAFAFA] text-[#A3A3A3] cursor-not-allowed'
  return 'border-[#E0E0E0] bg-white text-[#222222] hover:border-[#BDBDBD] hover:bg-[#FAFAFA]'
}

function stepIndexClass(step: StepId): string {
  if (step === currentStep.value) return 'bg-[#FA5C5C] text-white'
  if (!isStepUnlocked(step)) return 'bg-[#ECECEC] text-[#A3A3A3]'
  return 'bg-[#F2F2F2] text-[#606060]'
}

async function scrollToPageTop() {
  await nextTick()
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
  pageHeadingRef.value?.focus({ preventScroll: true })
}

async function focusPlatformSection() {
  await nextTick()
  const container = platformSectionRef.value
  if (!container) return
  container.scrollIntoView({ behavior: 'smooth', block: 'center' })
  const firstRadio = container.querySelector<HTMLInputElement>('input[type="radio"]')
  firstRadio?.focus({ preventScroll: true })
}

function applyAnalysisResult(result: ImportAnalysisResult, content: string) {
  analysis.value = result
  workingDoc.value = JSON.parse(JSON.stringify(result.doc)) as UCASDocument
  rawSourceText.value = content
  workTitle.value = result.doc.title
  selectedPlatform.value = result.detectedPlatform
  selectedCategory.value = result.detectedCategory
  platformStepWarning.value = ''
  maskNotice.value = ''
  submitError.value = ''
  fieldErrors.value = []
  redactionConfirmed.value = false
}

function handleAnalyze(payload: ImportAnalyzePayload) {
  sourceError.value = ''
  try {
    const result = analyzeImportFile({
      content: payload.content,
      fileName: payload.fileName,
      sourceUrl: payload.sourceUrl,
      platformHint: payload.platformHint,
      titleHint: payload.titleHint
    })
    applyAnalysisResult(result, payload.content)
    if (payload.sourceKind === 'link') {
      const meta = getImportPlatformMeta(payload.platformHint ?? result.detectedPlatform)
      sourceLabel.value = meta ? `${meta.label} 分享链接` : '分享链接导入'
    } else {
      sourceLabel.value =
        payload.sourceKind === 'sample'
          ? '3D 太阳系示例对话'
          : payload.sourceKind === 'paste'
            ? '粘贴的对话文本'
            : payload.fileName || '已导入文件'
    }
    loadedFromExtension.value = false
    currentStep.value = 2
    if (typeof window !== 'undefined') {
      window.scrollTo({ top: 0, behavior: 'smooth' })
    }
    void scrollToPageTop()
  } catch (err) {
    sourceError.value = err instanceof Error ? err.message : '内容解析失败，请检查对话格式后重试。'
  }
}

function backToSource() {
  sourceError.value = ''
  currentStep.value = 1
  void scrollToPageTop()
}

function selectCategory(category: UCASCategory) {
  selectedCategory.value = category
}

function goToStep(step: StepId) {
  if (step !== 1 && (!analysis.value || !workingDoc.value)) return
  if (step === 3 && !selectedPlatform.value) {
    currentStep.value = 2
    platformStepWarning.value = '请先选择来源平台，再进入隐私脱敏与创建步骤。'
    void focusPlatformSection()
    return
  }
  currentStep.value = step
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
  void scrollToPageTop()
}

function handleMaskAll() {
  const doc = workingDoc.value
  if (!doc) return
  const masked = maskUCAS(doc)
  const maskedTitle = maskText(workTitle.value)
  const secretsMasked = masked.stats.secrets_masked + maskedTitle.stats.secrets_masked
  const piiMasked = masked.stats.pii_masked + maskedTitle.stats.pii_masked
  workingDoc.value = masked.document
  workTitle.value = maskedTitle.text
  maskNotice.value = `已完成一键脱敏：替换密钥 ${secretsMasked} 处、隐私信息 ${piiMasked} 处。请确认内容无误后勾选下方确认项。`
  redactionConfirmed.value = false
  submitError.value = ''
  fieldErrors.value = []
}

async function submitImport() {
  const doc = workingDoc.value
  const result = analysis.value
  if (!doc || !result || !redactionConfirmed.value || submitting.value) return

  submitting.value = true
  submitError.value = ''
  fieldErrors.value = []

  try {
    const payload: UCASDocument = {
      ...doc,
      title: workTitle.value.trim() || doc.title,
      source_platform: selectedPlatform.value || 'manual',
      source_url: workingDoc.value.source_url || '',
      category: selectedCategory.value || result.detectedCategory,
      redaction_confirmed: true
    }

    const response = await fetch(`${apiBase.value}/v1/import/ucas`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    })

    let body: ImportEnvelope | null = null
    try {
      body = await response.json()
    } catch {
      body = null
    }

    if (response.status === 401 || body?.code === 40101) {
      submitError.value = '请先登录后再创建私有作品，登录后将保留当前已填写的内容。'
      openAuthModal()
      return
    }

    if (body?.code === 40001) {
      const errors = body.data?.errors
      if (Array.isArray(errors) && errors.length > 0) {
        fieldErrors.value = errors
        submitError.value = '提交内容存在格式问题，请根据下方提示修改后重试。'
      } else {
        submitError.value = `内容校验未通过：${translateMessage(body.message || '')}`
      }
      return
    }

    if (body?.code === 40002) {
      submitError.value = '检测到尚未脱敏的高危密钥，请先点击“一键脱敏”后再提交。'
      return
    }

    if (body?.code === 40201) {
      submitError.value = '积分余额不足，请先前往账号与密钥页面兑换积分或切换本地密钥模式。'
      return
    }

    if (body?.code === 40301) {
      submitError.value = '内容未通过安全审核，请修改后重试。'
      return
    }

    const projectID = body?.data?.project_id
    if (response.ok && body?.code === 0 && projectID) {
      await navigateTo(`/studio/${projectID}`)
      return
    }

    submitError.value = `创建失败：${translateMessage(body?.message || '服务暂时不可用，请稍后重试')}`
  } catch {
    submitError.value = '网络异常，请检查网络连接后重试。'
  } finally {
    submitting.value = false
  }
}

function decodeBase64Url(input: string): string {
  const base64 = input.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64 + '='.repeat((4 - (base64.length % 4)) % 4)
  const binary = atob(padded)
  const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

onMounted(() => {
  if (typeof window === 'undefined') return
  const hash = window.location.hash || ''
  if (!hash.startsWith('#ucas=')) return

  try {
    const decoded = decodeBase64Url(hash.slice('#ucas='.length))
    if (decoded.trim()) {
      try {
        const result = analyzeImportFile({
          content: decoded,
          fileName: 'extension-capture.json'
        })
        applyAnalysisResult(result, decoded)
        sourceLabel.value = 'ForkCraft 采集插件'
        loadedFromExtension.value = true
        currentStep.value = 2
      } catch (err) {
        sourceError.value =
          err instanceof Error ? err.message : '采集插件内容解析失败，请重新上传文件。'
      }
    }
  } catch {
    // 忽略非法 hash，保持空白导入页
  }
  window.history.replaceState(null, '', window.location.pathname + window.location.search)
})
</script>

<template>
  <div class="mx-auto w-full min-w-0 max-w-[1040px] px-4 py-7 sm:px-6 lg:px-8">
    <header class="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between sm:gap-4">
      <div class="min-w-0">
        <h1
          ref="pageHeadingRef"
          tabindex="-1"
          class="text-2xl font-bold tracking-tight text-[#222222] focus:outline-none"
        >
          上传我的 AI 对话作品
        </h1>
        <p class="mt-1.5 max-w-[640px] text-sm leading-relaxed text-[#606060]">
          粘贴对话记录或上传导出文件，系统将在本地完成格式识别、来源确认与隐私脱敏，创建后默认私有保存，稍后还能在对比实验室换模型继续创作。
        </p>
      </div>

      <div class="flex shrink-0 flex-wrap items-center gap-x-3 gap-y-2">
        <span
          class="inline-flex items-center gap-1.5 rounded-full border border-[#BFE3CB] bg-[#F0FAF3] px-2.5 py-1 text-[11px] font-medium leading-none text-[#15803D]"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" aria-hidden="true"></span>
          本地解析 · 未提交不上传
        </span>
        <NuxtLink to="/studio/demo" class="text-xs font-medium text-[#FA5C5C] hover:underline">
          去对比实验室看看 →
        </NuxtLink>
      </div>
    </header>

    <nav aria-label="上传流程进度" class="mt-6">
      <ol class="grid grid-cols-3 gap-2 sm:gap-4">
        <li v-for="step in steps" :key="step.id" class="min-w-0">
          <button
            type="button"
            class="flex h-full w-full min-w-0 flex-col items-start gap-1 rounded-[3px] border px-2 py-2 text-left transition-colors sm:flex-row sm:items-center sm:gap-2 sm:px-3 sm:py-2.5"
            :class="stepButtonClass(step.id)"
            :disabled="!isStepUnlocked(step.id)"
            :aria-current="currentStep === step.id ? 'step' : undefined"
            @click="goToStep(step.id)"
          >
            <span
              class="fc-num flex h-6 w-6 shrink-0 items-center justify-center rounded-full text-[11px] font-bold"
              :class="stepIndexClass(step.id)"
              aria-hidden="true"
            >
              {{ step.id < currentStep && isStepUnlocked(step.id) ? '✓' : step.id }}
            </span>
            <span class="min-w-0 flex-1 break-words text-[11px] font-semibold leading-snug sm:text-xs">
              {{ step.title }}
            </span>
          </button>
        </li>
      </ol>
    </nav>

    <div v-if="currentStep === 1" class="mt-6">
      <ImportStepSource :api-base="apiBase" :external-error="sourceError" @analyze="handleAnalyze" />
    </div>

    <div v-else-if="currentStep === 2 && analysis && workingDoc" class="mt-6">
      <section class="fc-card p-4 sm:p-5">
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div class="flex min-w-0 flex-1 items-start gap-2.5">
            <span
              class="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-[#ECFDF5] text-[#15803D]"
              aria-hidden="true"
            >
              <svg
                width="12"
                height="12"
                viewBox="0 0 16 16"
                fill="none"
                stroke="currentColor"
                stroke-width="2.2"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <path d="M3.5 8.5 6.5 11.5 12.5 4.5" />
              </svg>
            </span>
            <div class="min-w-0">
              <h2 class="text-sm font-bold leading-snug text-[#222222]">
                {{ loadedFromExtension ? '已从 ForkCraft 采集插件自动载入并识别' : '已完成本地智能识别' }}
              </h2>
              <p class="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] leading-snug text-[#606060]">
                <span class="fc-badge shrink-0 bg-[#ECFDF5] text-[#15803D]">本地解析</span>
                <span class="min-w-0 break-words">来源：{{ sourceLabel }}</span>
              </p>
            </div>
          </div>

          <button
            type="button"
            class="fc-btn fc-btn-secondary shrink-0 px-3 py-1.5 text-xs"
            @click="goToStep(1)"
          >
            重新选择文件
          </button>
        </div>

        <div
          v-if="workingDoc.source_url"
          class="mt-3 flex min-w-0 items-baseline gap-1 rounded-[3px] border border-[#ECECEC] bg-[#FAFAFA] px-2.5 py-1.5 text-[11px] leading-snug"
        >
          <span class="shrink-0 font-medium text-[#858585]">来源链接：</span>
          <a
            v-if="sourceUrlHref"
            :href="sourceUrlHref"
            target="_blank"
            rel="noopener noreferrer"
            class="break-all text-[#606060] underline underline-offset-2 hover:text-[#FA5C5C]"
          >{{ workingDoc.source_url }}</a>
          <span v-else class="break-all text-[#606060]">{{ workingDoc.source_url }}</span>
        </div>

        <div class="mt-4 grid grid-cols-2 gap-2 sm:gap-3 lg:grid-cols-4">
          <div class="fc-subpanel min-w-0 px-3 py-2.5">
            <p class="text-[11px] text-[#858585]">识别格式</p>
            <p class="mt-1 break-words text-xs font-semibold leading-snug text-[#222222]">
              {{ analysis.detectedFormatLabel }}
            </p>
          </div>
          <div class="fc-subpanel min-w-0 px-3 py-2.5">
            <p class="text-[11px] text-[#858585]">对话轮次</p>
            <p class="mt-1 flex items-baseline gap-1">
              <span class="fc-num text-lg font-bold leading-none text-[#222222]">{{ analysis.turnCount }}</span>
              <span class="text-[11px] text-[#858585]">轮</span>
            </p>
          </div>
          <div class="fc-subpanel min-w-0 px-3 py-2.5">
            <p class="text-[11px] text-[#858585]">识别产物</p>
            <p class="mt-1 flex items-baseline gap-1">
              <span class="fc-num text-lg font-bold leading-none text-[#222222]">{{ analysis.detectedArtifacts.length }}</span>
              <span class="text-[11px] text-[#858585]">个</span>
            </p>
          </div>
          <div class="fc-subpanel min-w-0 px-3 py-2.5">
            <p class="text-[11px] text-[#858585]">隐私初检</p>
            <p v-if="totalHitCount > 0" class="mt-1 break-words text-xs font-semibold leading-snug text-[#C2410C]">
              <span class="fc-num text-lg font-bold leading-none">{{ totalHitCount }}</span>
              <span class="ml-0.5 text-[11px] font-medium">处待脱敏</span>
            </p>
            <p v-else class="mt-1 text-xs font-semibold leading-snug text-[#15803D]">未发现敏感信息</p>
          </div>
        </div>
      </section>

      <div class="mt-5 grid grid-cols-1 gap-5 lg:grid-cols-12">
        <section class="fc-card min-w-0 space-y-5 p-5 lg:col-span-7">
          <div>
            <div class="mb-1.5 flex items-center justify-between gap-2">
              <label for="import-work-title" class="text-xs font-semibold text-[#222222]">作品标题</label>
              <span class="fc-num text-[11px] text-[#858585]">{{ workTitle.length }} / 200</span>
            </div>
            <input
              id="import-work-title"
              v-model="workTitle"
              type="text"
              maxlength="200"
              class="fc-input"
              placeholder="给作品起一个清晰易懂的名字"
            />
          </div>

          <div>
            <div ref="platformSectionRef">
              <ImportPlatformPicker
                v-model="selectedPlatform"
                :detected-platform="analysis.detectedPlatform"
                :platform-reason="analysis.platformReason"
              />
            </div>
            <p
              v-if="platformStepWarning"
              class="mt-2 rounded-[3px] border border-[#FCD9B6] bg-[#FFF7ED] px-2.5 py-1.5 text-[11px] leading-relaxed text-[#B45309]"
              role="alert"
            >
              {{ platformStepWarning }}
            </p>
          </div>

          <fieldset class="min-w-0 border-0 p-0">
            <legend class="mb-2 w-full p-0">
              <span class="flex flex-wrap items-center justify-between gap-x-3 gap-y-1">
                <span class="text-xs font-semibold text-[#222222]">作品类型</span>
                <span class="min-w-0 max-w-full break-words text-[11px] leading-snug text-[#606060]">
                  {{ categoryReasonText }}
                </span>
              </span>
            </legend>

            <div class="grid grid-cols-1 gap-2 sm:grid-cols-3">
              <button
                v-for="item in categoryOptions"
                :key="item.id"
                type="button"
                class="flex min-w-0 flex-col items-start gap-1.5 rounded-[3px] border px-3 py-3 text-left transition-colors"
                :class="
                  selectedCategory === item.id
                    ? 'border-[#FA5C5C] bg-[#FFF5F5]'
                    : 'border-[#E0E0E0] bg-white hover:border-[#BDBDBD] hover:bg-[#FAFAFA]'
                "
                :aria-pressed="selectedCategory === item.id"
                @click="selectCategory(item.id)"
              >
                <span class="flex w-full items-center justify-between gap-2">
                  <span
                    class="flex h-7 w-7 shrink-0 items-center justify-center rounded-[3px]"
                    :class="selectedCategory === item.id ? 'bg-white text-[#FA5C5C]' : 'bg-[#F4F4F4] text-[#606060]'"
                    aria-hidden="true"
                  >
                    <svg
                      v-if="item.id === 'html_app'"
                      width="16"
                      height="16"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      stroke-width="1.8"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    >
                      <rect x="3" y="4" width="18" height="16" rx="2" />
                      <path d="M3 9h18" />
                      <path d="m9 13-2 2 2 2" />
                      <path d="m15 13 2 2-2 2" />
                    </svg>
                    <svg
                      v-else-if="item.id === 'doc_report'"
                      width="16"
                      height="16"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      stroke-width="1.8"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    >
                      <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
                      <path d="M14 3v5h5" />
                      <path d="M9 13h6" />
                      <path d="M9 17h4" />
                    </svg>
                    <svg
                      v-else
                      width="16"
                      height="16"
                      viewBox="0 0 24 24"
                      fill="none"
                      stroke="currentColor"
                      stroke-width="1.8"
                      stroke-linecap="round"
                      stroke-linejoin="round"
                    >
                      <rect x="3" y="4" width="18" height="16" rx="2" />
                      <circle cx="8.5" cy="9.5" r="1.5" />
                      <path d="m21 15-5-5L5 20" />
                    </svg>
                  </span>
                  <span
                    v-if="analysis.detectedCategory === item.id"
                    class="fc-badge shrink-0 bg-[#ECFDF5] text-[#15803D]"
                  >
                    自动识别
                  </span>
                </span>
                <span class="flex items-center gap-1.5">
                  <span
                    class="max-w-full break-words text-xs font-semibold"
                    :class="selectedCategory === item.id ? 'text-[#FA5C5C]' : 'text-[#222222]'"
                  >
                    {{ item.label }}
                  </span>
                  <svg
                    v-if="selectedCategory === item.id"
                    width="14"
                    height="14"
                    viewBox="0 0 16 16"
                    fill="none"
                    stroke="currentColor"
                    stroke-width="2.2"
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    class="shrink-0 text-[#FA5C5C]"
                    aria-hidden="true"
                  >
                    <path d="M3.5 8.5 6.5 11.5 12.5 4.5" />
                  </svg>
                </span>
                <span class="max-w-full break-words text-[11px] leading-snug text-[#858585]">
                  {{ item.hint }}
                </span>
              </button>
            </div>
          </fieldset>
        </section>

        <aside class="fc-card flex min-w-0 flex-col p-5 lg:col-span-5">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-sm font-bold text-[#222222]">识别到的对话结构</h3>
            <span class="fc-num shrink-0 text-[11px] text-[#858585]">
              {{ workingDoc.nodes.length }} 轮对话
            </span>
          </div>

          <div class="mt-3 space-y-2">
            <article
              v-for="node in previewNodes"
              :key="node.key"
              class="rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-2.5"
            >
              <div class="mb-1 flex flex-wrap items-center gap-1.5">
                <span class="fc-badge shrink-0" :class="roleBadgeClass(node.role)">
                  {{ roleLabel(node.role) }}
                </span>
                <span
                  v-if="node.modelName"
                  class="fc-badge min-w-0 max-w-full truncate border border-[#E8E8E8] bg-white text-[#606060]"
                >
                  {{ node.modelName }}
                </span>
                <span class="fc-num ml-auto shrink-0 text-[10px] text-[#A3A3A3]">#{{ node.index + 1 }}</span>
              </div>
              <p class="break-words text-[11px] leading-relaxed text-[#606060]">{{ node.summary }}</p>
              <div v-if="node.artifacts.length > 0" class="mt-1.5 flex flex-wrap gap-1">
                <span
                  v-for="(artifact, artifactIndex) in node.artifacts"
                  :key="artifactIndex"
                  class="fc-badge min-w-0 max-w-full truncate bg-[#FFF0F0] text-[#FA5C5C]"
                >
                  {{ artifactLabel(artifact) }}
                </span>
              </div>
            </article>
          </div>

          <p v-if="workingDoc.nodes.length > 8" class="mt-2 text-[11px] leading-relaxed text-[#858585]">
            还有 {{ workingDoc.nodes.length - 8 }} 轮对话，将在下一步一并扫描
          </p>

          <details
            v-if="rawSourceText"
            class="mt-4 rounded-[3px] border border-[#E8E8E8] bg-[#FAFAFA] px-3 py-2"
          >
            <summary class="cursor-pointer select-none text-[11px] font-medium text-[#606060] hover:text-[#222222]">
              查看只读原始导入文本
            </summary>
            <pre class="mt-2 max-h-[220px] overflow-auto whitespace-pre-wrap break-words rounded-[3px] border border-[#E8E8E8] bg-white p-2.5 font-mono text-[11px] leading-relaxed text-[#444444]">{{ rawSourceText }}</pre>
          </details>
        </aside>
      </div>

      <div class="fc-card mt-5 flex flex-wrap items-center justify-between gap-3 px-5 py-4">
        <button
          type="button"
          class="fc-btn fc-btn-ghost w-full justify-center text-xs sm:w-auto"
          @click="backToSource"
        >
          ← 返回重新导入
        </button>
        <button
          type="button"
          class="fc-btn fc-btn-primary w-full justify-center text-xs sm:w-auto sm:text-[13px]"
          @click="goToStep(3)"
        >
          下一步：隐私安全检查 →
          <span
            v-if="totalHitCount > 0"
            class="fc-num inline-flex shrink-0 items-center rounded-full bg-white/25 px-1.5 py-0.5 text-[10px] font-semibold leading-none text-white"
          >
            {{ totalHitCount }} 处待脱敏
          </span>
        </button>
      </div>
    </div>

    <div v-else-if="currentStep === 3 && analysis && workingDoc" class="mt-6">
      <ImportStepRedaction
        :doc="workingDoc"
        :work-title="workTitle"
        :platform-label="selectedPlatformInfo.label"
        :platform-icon-url="selectedPlatformInfo.iconUrl"
        :category-label="selectedCategoryLabel"
        :mask-notice="maskNotice"
        :redaction-confirmed="redactionConfirmed"
        :submitting="submitting"
        :submit-error="submitError"
        :field-errors="formattedFieldErrors"
        @mask-all="handleMaskAll"
        @update:redaction-confirmed="redactionConfirmed = $event"
        @back="goToStep(2)"
        @submit="submitImport"
      />
    </div>
  </div>
</template>
