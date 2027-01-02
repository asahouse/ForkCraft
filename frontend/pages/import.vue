<script setup lang="ts">
// 模块职责：作品导入向导页——把 AI 对话导出（文件/粘贴/分享链接/采集插件）在浏览器本地解析为 UCAS v1.0，
// 完成隐私脱敏确认后创建默认私有的作品，成功后跳转对比实验室 /studio/:id。
// 渲染模式：SPA（nuxt.config.ts routeRules '/import/**' ssr:false），可自由使用 window/location.hash 等浏览器 API。
// 关键数据流 / 状态机：currentStep 三步向导——1 导入来源（ImportStepSource 触发 handleAnalyze，
//   analyzeImportFile 在本地完成 UCAS 解析与平台/类型识别）→ 2 智能识别与确认（ImportStepMeta：
//   改标题/平台/类型，scanText 实时统计敏感命中）→ 3 隐私脱敏与创建（ImportStepRedaction：
//   maskUCAS 一键脱敏 + 勾选 redactionConfirmed 后 submitImport）。
//   两条提交路径（submitImport / submitBlankStart）共用 useUcasSubmit 的 submitUcasDocument：
//   游客预检零 401 噪音 + 统一错误码映射 + 登录意图续接。另有插件 hash #ucas= 自动载入旁路（onMounted）。
// 安全边界：解析与脱敏全部在客户端完成，原始文本仅本地只读展示；创建必须携带会话 Cookie，
//   服务端仍会二次校验（40002 未脱敏密钥 / 40301 内容审核），前端脱敏不能替代服务端审查。
import { maskText, maskUCAS, scanText } from '~/composables/useRedactor'
import { useUcasSubmit } from '~/composables/useUcasSubmit'
import { getImportPlatformMeta } from '~/utils/platforms'
import { analyzeImportFile } from '~/utils/ucas'
import { describeField, translateMessage, type FieldErrorItem } from '~/utils/ucasErrors'
import type {
  ImportAnalysisResult,
  UCASCategory,
  UCASDocument,
  UCASSourcePlatform
} from '~/utils/ucas'

useHead({ title: '上传作品 — ForkCraft 复刻工坊' })

// ==================== 1. 类型定义 ====================
type StepId = 1 | 2 | 3

interface ImportAnalyzePayload {
  content: string
  fileName?: string
  sourceKind: 'file' | 'paste' | 'sample' | 'link'
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
}

// ==================== 2. 运行时依赖与向导状态 ====================
const config = useRuntimeConfig()
const { submitUcasDocument } = useUcasSubmit()

// 去掉末尾斜杠避免拼接出双斜杠路径；浏览器统一走同域 /api，由 Nginx 直转 Go（不经 Nitro）。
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

// analysis 保存解析器的原始结论（只读参照）；workingDoc 是可编辑工作副本，脱敏与提交都作用于它。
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
const stepMetaRef = ref<{ focusPlatform: () => Promise<void> } | null>(null)

// 用户一旦选定平台就清除步骤拦截警告，避免旧的“请先选择平台”提示残留。
watch(selectedPlatform, (value) => {
  if (value) platformStepWarning.value = ''
})

const selectedPlatformInfo = computed(() => {
  const meta = getImportPlatformMeta(selectedPlatform.value)
  if (!meta) return { label: '未选择平台', iconUrl: '' }
  return { label: meta.label, iconUrl: meta.iconUrl }
})

const selectedCategoryLabel = computed(() => {
  const current = selectedCategory.value || analysis.value?.detectedCategory
  const found = categoryOptions.find((item) => item.id === current)
  return found?.label || '未分类'
})

// 对标题与每个节点的内容/reasoning/产物源码实时重扫：脱敏或编辑后命中数即时下降，
// 而非沿用导入时的一次性统计，保证第 3 步确认前用户看到的是最新风险面。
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

// 服务端字段级错误（40001）在展示前统一中文化：字段路径定位到“第几轮第几个产物”。
const formattedFieldErrors = computed(() =>
  fieldErrors.value.map((item) => ({
    field: describeField(item.field),
    message: translateMessage(item.message)
  }))
)

// ==================== 3. 步骤门禁与焦点管理 ====================
// 第 3 步额外要求已选平台：source_platform 是服务端必填字段，缺选时禁止进入提交步骤。
function isStepUnlocked(step: StepId): boolean {
  if (step === 1) return true
  if (!analysis.value || !workingDoc.value) return false
  if (step === 3) return Boolean(selectedPlatform.value)
  return true
}

function stepButtonClass(step: StepId): string {
  if (step === currentStep.value) return 'border-[#E5484D] bg-[#FFF5F5] text-[#18181B] ring-1 ring-[#E5484D]/15'
  if (!isStepUnlocked(step)) return 'border-black/[0.06] bg-[#FAF9F6] text-[#A1A1AA] cursor-not-allowed'
  return 'border-black/[0.09] bg-white text-[#18181B] hover:border-black/[0.2] hover:bg-[#FAF9F6]'
}

function stepIndexClass(step: StepId): string {
  if (step === currentStep.value) return 'bg-[#E5484D] text-white'
  if (step < currentStep.value && isStepUnlocked(step)) return 'bg-[#ECFDF5] text-[#15803D]'
  if (!isStepUnlocked(step)) return 'bg-[#F2F1ED] text-[#A1A1AA]'
  return 'bg-[#F2F1ED] text-[#52525B]'
}

// 等 nextTick DOM 更新后再滚动，并把焦点移到标题（tabindex=-1），让键盘/读屏用户感知步骤已切换。
async function scrollToPageTop() {
  await nextTick()
  if (typeof window !== 'undefined') {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
  pageHeadingRef.value?.focus({ preventScroll: true })
}

// ==================== 4. 解析落地与步骤流转 ====================
// 深拷贝 result.doc 作为工作副本，后续脱敏/改标题不会污染原始解析结论；
// 同时重置脱敏确认与错误态——换了导入内容，上一份的“已确认脱敏”不能沿用。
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

// 解析是纯本地同步计算：失败只写 sourceError 并停留在第 1 步，成功才推进到第 2 步。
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

// 点击步骤条直达第 3 步但未选平台时，拦截回第 2 步并滚动聚焦平台选择区，而非静默失败。
function goToStep(step: StepId) {
  if (step !== 1 && (!analysis.value || !workingDoc.value)) return
  if (step === 3 && !selectedPlatform.value) {
    currentStep.value = 2
    platformStepWarning.value = '请先选择来源平台，再进入隐私脱敏与创建步骤。'
    void nextTick().then(() => stepMetaRef.value?.focusPlatform())
    return
  }
  currentStep.value = step
  void scrollToPageTop()
}

// ==================== 5. 一键脱敏与提交创建 ====================
// 标题与文档分别脱敏后合并统计；内容已变化，必须强制重新勾选确认（旧确认作废）。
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

// submitting 兼作防重复提交锁；payload 用 UI 当前选择覆盖工作副本字段，未勾选确认时顶部守卫直接返回。
// 游客预检 / 错误码映射 / 登录意图续接全部由 submitUcasDocument 统一处理。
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
      source_url: doc.source_url || '',
      category: selectedCategory.value || result.detectedCategory,
      redaction_confirmed: true
    }
    const outcome = await submitUcasDocument(payload, {
      authReason: '登录后将自动保存当前已脱敏的作品，你填写的内容不会丢失。',
      authPendingText: '请先登录后再创建私有作品，登录后将自动继续提交。',
      secretBlockedText: '检测到尚未脱敏的高危密钥，请先点击“一键脱敏”后再提交。',
      onAuthSuccess: () => {
        submitError.value = ''
        void submitImport()
      }
    })
    if (outcome.status === 'success') {
      await navigateTo(`/studio/${outcome.projectId}`)
      return
    }
    submitError.value = outcome.message
    fieldErrors.value = outcome.status === 'invalid' ? outcome.fieldErrors : []
  // auth-pending 提前 return 也会走 finally 释放锁，保证登录后的自动重试不被 submitting 卡死。
  } finally {
    submitting.value = false
  }
}

// ==================== 6. 旁路：空白提示词直接创建 ====================
const blankOpen = ref(false)
const blankTitle = ref('')
const blankPrompt = ref('')
const blankCategory = ref<UCASCategory>('html_app')
const blankSubmitting = ref(false)
const blankError = ref('')

function toggleBlankPanel() {
  blankOpen.value = !blankOpen.value
  blankError.value = ''
}

// 手工构造仅含 1 个 user 节点的最小 UCAS 文档（parent 为 null、main 分支），复用同一提交通道与错误码分支。
async function submitBlankStart() {
  if (blankSubmitting.value) return
  const title = blankTitle.value.trim()
  const prompt = blankPrompt.value.trim()
  if (!title) {
    blankError.value = '请先填写作品标题。'
    return
  }
  if (title.length > 200) {
    blankError.value = '作品标题不能超过 200 个字符。'
    return
  }
  if (!prompt) {
    blankError.value = '请填写第一条提示词，它将作为对比实验室的起点。'
    return
  }
  blankSubmitting.value = true
  blankError.value = ''
  try {
    const doc: UCASDocument = {
      schema_version: '1.0',
      source_platform: 'manual',
      source_url: '',
      title,
      category: blankCategory.value,
      exported_at: new Date().toISOString(),
      redaction_confirmed: true,
      redaction_stats: { secrets_masked: 0, pii_masked: 0 },
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          branch_label: 'main',
          role: 'user',
          content: prompt,
          reasoning: null,
          model_name: null,
          artifacts: []
        }
      ]
    }
    const outcome = await submitUcasDocument(doc, {
      authReason: '登录后将自动用你填写的提示词创建私有作品，内容不会丢失。',
      authPendingText: '请先登录后再创建作品，登录后将自动继续提交。',
      secretBlockedText: '提示词中检测到疑似 API 密钥等高危敏感信息，请移除后再提交。',
      onAuthSuccess: () => {
        blankError.value = ''
        void submitBlankStart()
      }
    })
    if (outcome.status === 'success') {
      await navigateTo(`/studio/${outcome.projectId}`)
      return
    }
    // 空白旁路没有字段级错误面板：40001 的字段错误合并为一行文本展示。
    blankError.value =
      outcome.status === 'invalid' && outcome.fieldErrors.length > 0
        ? outcome.fieldErrors
            .map((item) => `${describeField(item.field)}：${translateMessage(item.message)}`)
            .join('；')
        : outcome.message
  } finally {
    blankSubmitting.value = false
  }
}

// ==================== 7. 旁路：采集插件 hash 自动载入 ====================
// 插件用 base64url（-_ 字符表、无填充）传内容：先还原标准 base64 并补 = 填充；
// atob 得到的是字节串，须经 TextDecoder 按 UTF-8 解码，否则中文会乱码。
function decodeBase64Url(input: string): string {
  const base64 = input.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64 + '='.repeat((4 - (base64.length % 4)) % 4)
  const binary = atob(padded)
  const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

// 仅客户端读 hash；解析后用 replaceState 抹掉 #ucas=，避免对话内容滞留地址栏/历史记录，
// 也防止刷新时重复解析。非法 hash 静默忽略，保持空白导入页可用。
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
  <div class="mx-auto w-full min-w-0 max-w-7xl px-4 py-7 sm:px-6 lg:px-8">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="flex min-w-0 items-center gap-2">
        <h1
          ref="pageHeadingRef"
          tabindex="-1"
          class="text-2xl font-bold tracking-tight text-[#18181B] focus:outline-none"
        >
          作品上传
        </h1>
        <InfoHint text="支持上传对话文件、粘贴分享链接或文本，在本地完成识别与隐私脱敏后保存为私有作品。" />
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          class="fc-btn fc-btn-secondary fc-btn-sm"
          :aria-expanded="blankOpen"
          @click="toggleBlankPanel"
        >
          {{ blankOpen ? '收起空白创作' : '从空白提示词开始' }}
        </button>
        <span class="inline-flex items-center gap-1.5 rounded-full bg-[#ECFDF5] px-2.5 py-1 text-[11px] font-medium leading-none text-[#15803D]">
          <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" aria-hidden="true"></span>
          本地隐私解析
        </span>
      </div>
    </div>

    <section v-if="blankOpen" class="fc-card mt-5 p-4 sm:p-5">
      <div class="flex flex-wrap items-baseline justify-between gap-2">
        <h2 class="text-sm font-bold text-[#18181B]">从空白提示词开始</h2>
        <span class="text-[11px] text-[#8A8A93]">没有历史对话也能直接进实验室，写下第一条提示词即可</span>
      </div>
      <div class="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-12">
        <div class="space-y-4 lg:col-span-7">
          <div>
            <div class="mb-1.5 flex items-center justify-between gap-2">
              <label for="blank-title" class="text-xs font-semibold text-[#18181B]">作品标题</label>
              <span class="fc-num text-[11px] text-[#8A8A93]">{{ blankTitle.length }} / 200</span>
            </div>
            <input
              id="blank-title"
              v-model="blankTitle"
              type="text"
              maxlength="200"
              class="fc-input"
              placeholder="例如：粒子星空交互页"
            />
          </div>
          <div>
            <label for="blank-prompt" class="mb-1.5 block text-xs font-semibold text-[#18181B]">第一条提示词</label>
            <textarea
              id="blank-prompt"
              v-model="blankPrompt"
              rows="5"
              class="fc-input min-h-[120px] resize-y leading-relaxed"
              placeholder="用一段话描述你想让模型完成的作品，例如：用单个 HTML 文件实现一个可拖拽旋转的 3D 太阳系，带轨道动画和行星说明面板。"
            ></textarea>
          </div>
        </div>
        <div class="flex flex-col gap-4 lg:col-span-5">
          <div>
            <label for="blank-category" class="mb-1.5 block text-xs font-semibold text-[#18181B]">作品类型</label>
            <select id="blank-category" v-model="blankCategory" class="fc-input">
              <option v-for="item in categoryOptions" :key="item.id" :value="item.id">
                {{ item.label }}
              </option>
            </select>
            <p class="mt-1.5 text-[11px] leading-relaxed text-[#8A8A93]">
              {{ categoryOptions.find((item) => item.id === blankCategory)?.hint }}
            </p>
          </div>
          <p class="rounded-[6px] border border-black/[0.08] bg-[#FAF9F6] px-3 py-2 text-[11px] leading-relaxed text-[#52525B]">
            创建后将生成一个仅含这条提示词的私有作品，并直接进入对比实验室，让多个模型同题竞技。
          </p>
          <p
            v-if="blankError"
            class="rounded-[6px] border border-[#E5484D]/25 bg-[#FFF5F5] px-3 py-2 text-[11.5px] leading-relaxed text-[#BE123C]"
            role="alert"
          >
            {{ blankError }}
          </p>
          <button
            type="button"
            class="fc-btn fc-btn-primary w-full justify-center text-xs sm:text-[13px]"
            :disabled="blankSubmitting"
            @click="submitBlankStart"
          >
            {{ blankSubmitting ? '创建中…' : '创建并进入对比实验室 →' }}
          </button>
        </div>
      </div>
    </section>

    <nav aria-label="上传流程进度" class="mt-6">
      <ol class="grid grid-cols-3 gap-2 sm:gap-4">
        <li v-for="step in steps" :key="step.id" class="min-w-0">
          <button
            type="button"
            class="flex h-full w-full min-w-0 flex-col items-start gap-1.5 rounded-[8px] border px-3 py-2.5 text-left transition-all sm:flex-row sm:items-center sm:gap-2.5 sm:px-3.5 sm:py-3"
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
      <ImportExtensionBanner :api-base="apiBase" class="mx-auto mt-5 max-w-[780px]" />
    </div>

    <ImportStepMeta
      v-else-if="currentStep === 2 && analysis && workingDoc"
      ref="stepMetaRef"
      v-model:work-title="workTitle"
      v-model:selected-platform="selectedPlatform"
      v-model:selected-category="selectedCategory"
      :analysis="analysis"
      :doc="workingDoc"
      :raw-source-text="rawSourceText"
      :source-label="sourceLabel"
      :loaded-from-extension="loadedFromExtension"
      :platform-step-warning="platformStepWarning"
      :total-hit-count="totalHitCount"
      :category-options="categoryOptions"
      class="mt-6"
      @reselect="goToStep(1)"
      @back="backToSource"
      @next="goToStep(3)"
    />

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