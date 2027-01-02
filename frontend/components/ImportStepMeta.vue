<script setup lang="ts">
// 模块职责：导入向导第 2 步「智能识别与确认」——展示解析结论（格式/轮次/产物/隐私初检）、
//   编辑作品标题、选择来源平台与作品类型，并预览识别到的对话结构（前 8 轮 + 只读原始文本）。
// 渲染模式：SPA 子组件（父页 /import routeRules ssr:false），仅纯 computed 与 DOM 焦点操作，无数据请求。
// 关键数据流：props 传入解析结论 analysis 与工作副本 doc（只读参照）；
//   workTitle / selectedPlatform / selectedCategory 三个 defineModel 双向同步回父页状态；
//   emits reselect（重新选文件）/ back（返回第 1 步）/ next（进入第 3 步）由父页做步骤门禁；
//   defineExpose(focusPlatform) 供父页在“未选平台拦截”时滚动聚焦平台选择区。
// 安全边界：全部文本插值渲染，无原始 HTML 注入；来源链接仅 https 才渲染为 <a>，阻断伪协议。
import { computed, nextTick, ref } from 'vue'
import type {
  ImportAnalysisResult,
  UCASCategory,
  UCASDocument,
  UCASSourcePlatform
} from '~/utils/ucas'

// ==================== 1. Props / Models / Emits ====================
type DocNode = UCASDocument['nodes'][number]
type DetectedArtifact = ImportAnalysisResult['detectedArtifacts'][number]

interface CategoryOption {
  id: UCASCategory
  label: string
  hint: string
}

interface PreviewNode {
  key: string | number
  index: number
  role: DocNode['role']
  modelName: string
  summary: string
  artifacts: DetectedArtifact[]
}

const props = defineProps<{
  analysis: ImportAnalysisResult
  doc: UCASDocument
  rawSourceText: string
  sourceLabel: string
  loadedFromExtension: boolean
  platformStepWarning: string
  totalHitCount: number
  categoryOptions: CategoryOption[]
}>()

const workTitle = defineModel<string>('workTitle', { required: true })
const selectedPlatform = defineModel<UCASSourcePlatform | null>('selectedPlatform', { required: true })
const selectedCategory = defineModel<UCASCategory | null>('selectedCategory', { required: true })

const emit = defineEmits<{
  (e: 'reselect'): void
  (e: 'back'): void
  (e: 'next'): void
}>()

// ==================== 2. 派生展示状态 ====================
// 仅 https 链接才渲染为可点击 <a>，阻断 javascript: 等伪协议；其余来源链接只作纯文本展示。
const sourceUrlHref = computed(() => {
  const url = (props.doc.source_url || '').trim()
  return /^https:\/\//i.test(url) ? url : ''
})

const categoryReasonText = computed(() => {
  return selectedCategory.value === props.analysis.detectedCategory
    ? props.analysis.categoryReason
    : '已按你的选择调整'
})

// 只预览前 8 个节点控制渲染开销；产物标签优先用解析器检测结论，缺失时回退节点自带 artifacts。
const previewNodes = computed<PreviewNode[]>(() => {
  const detected = props.analysis.detectedArtifacts ?? []
  return props.doc.nodes.slice(0, 8).map((node, index) => {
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

// ==================== 3. 展示辅助 ====================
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

function selectCategory(category: UCASCategory) {
  selectedCategory.value = category
}

// ==================== 4. 平台选择区焦点管理（父页拦截时调用） ====================
const platformSectionRef = ref<HTMLElement | null>(null)

async function focusPlatform() {
  await nextTick()
  const container = platformSectionRef.value
  if (!container) return
  container.scrollIntoView({ behavior: 'smooth', block: 'center' })
  const firstRadio = container.querySelector<HTMLInputElement>('input[type="radio"]')
  firstRadio?.focus({ preventScroll: true })
}

defineExpose({ focusPlatform })
</script>

<template>
  <div>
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
            <h2 class="text-sm font-bold leading-snug text-[#18181B]">
              {{ loadedFromExtension ? '已从采集插件载入' : '识别完成' }}
            </h2>
            <p class="mt-0.5 text-xs text-[#71717A]">
              来源：{{ sourceLabel }}
            </p>
          </div>
        </div>

        <button
          type="button"
          class="fc-btn fc-btn-secondary shrink-0 px-3 py-1.5 text-xs"
          @click="emit('reselect')"
        >
          重新选择文件
        </button>
      </div>

      <div
        v-if="doc.source_url"
        class="mt-3 flex min-w-0 items-baseline gap-1 rounded-[3px] border border-[#ECECEC] bg-[#FAFAFA] px-2.5 py-1.5 text-[11px] leading-snug"
      >
        <span class="shrink-0 font-medium text-[#858585]">来源链接：</span>
        <a
          v-if="sourceUrlHref"
          :href="sourceUrlHref"
          target="_blank"
          rel="noopener noreferrer"
          class="break-all text-[#606060] underline underline-offset-2 hover:text-[#FA5C5C]"
        >{{ doc.source_url }}</a>
        <span v-else class="break-all text-[#606060]">{{ doc.source_url }}</span>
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
            {{ doc.nodes.length }} 轮对话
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

        <p v-if="doc.nodes.length > 8" class="mt-2 text-[11px] leading-relaxed text-[#858585]">
          还有 {{ doc.nodes.length - 8 }} 轮对话，将在下一步一并扫描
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
        @click="emit('back')"
      >
        ← 返回重新导入
      </button>
      <div class="flex w-full flex-wrap items-center justify-end gap-3 sm:w-auto">
        <span
          v-if="totalHitCount > 0"
          class="inline-flex items-center gap-1.5 text-xs font-medium text-[#B45309]"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-[#F59E0B]" aria-hidden="true"></span>
          检测到 {{ totalHitCount }} 处敏感信息，下一步可一键脱敏
        </span>
        <button
          type="button"
          class="fc-btn fc-btn-primary w-full justify-center text-xs sm:w-auto sm:text-[13px]"
          @click="emit('next')"
        >
          下一步：隐私检查 →
        </button>
      </div>
    </div>
  </div>
</template>