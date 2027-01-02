<script setup lang="ts">
// 模块职责：作品详情页右侧栏——作品元信息表（创作者/类型/标签/可见性/统计）、作者可见性切换与
//   一键脱敏入口、AI 5 维评分卡、模型来源披露列表，以及侵权/违规举报表单。
// 渲染模式：随 /p/[slug] SSR 直出；举报 mailto 与复制链接仅在客户端交互中触发，SSR 安全。
// 关键数据流：props 输入 project / visibility 及其保存态 / modelDisclosures / evalCards；
//   可见性变更经 visibility-change(next, selectEl) 交还父页面 PATCH（失败由父层回滚 select）；
//   举报表单为组件内部状态，mailto 链接由作品标题与当前页面 origin 拼装。
// 安全边界：组件零直接写请求；举报只生成 mailto 与复制公开链接，不上传任何用户输入。
import { formatModelDisplayName } from '~/utils/models'
import { categoryLabel, formatDateTime, visibilityLabel } from '~/utils/publicProject'
import type { ModelAttribution, PublicProject } from '~/utils/demoProject'
import type { EvalScorecard } from '~/utils/evalScores'

const props = defineProps<{
  project: PublicProject
  visibility: string
  savingVisibility: boolean
  visibilityMessage: string
  visibilityTone: 'success' | 'error' | ''
  needsRedactionFix: boolean
  redacting: boolean
  modelDisclosures: ModelAttribution[]
  evalCards: EvalScorecard[]
}>()

const emit = defineEmits<{
  (e: 'visibility-change', next: string, selectEl: HTMLSelectElement): void
  (e: 'redact-republish'): void
}>()

// ==================== 1. 可见性切换 ====================
function onVisibilityChange(event: Event) {
  const selectEl = event.target as HTMLSelectElement
  if (selectEl.value === props.visibility) return
  emit('visibility-change', selectEl.value, selectEl)
}

// ==================== 2. 举报表单（组件内部状态） ====================
const requestUrl = useRequestURL()
const reportOpen = ref(false)
const reportReason = ref('侵权或抄袭')
const reportDetail = ref('')
const copiedReportLink = ref(false)
const reportReasons = ['侵权或抄袭', '违规或有害内容', '泄露个人隐私', '虚假误导信息', '其他问题']
let reportCopyTimer: ReturnType<typeof setTimeout> | null = null

const reportLink = computed(
  () => `${requestUrl.origin}/p/${encodeURIComponent(props.project.slug || '')}`
)

const reportMailto = computed(() => {
  const subject = encodeURIComponent(`举报作品：${props.project.title || props.project.slug}`)
  const body = encodeURIComponent(
    `作品链接：${reportLink.value}\n举报类型：${reportReason.value}\n补充说明：${reportDetail.value || '（无）'}`
  )
  return `mailto:report@forkcraft.ai?subject=${subject}&body=${body}`
})

async function copyReportLink() {
  if (typeof navigator === 'undefined' || !navigator.clipboard) return
  try {
    await navigator.clipboard.writeText(reportLink.value)
    copiedReportLink.value = true
    if (reportCopyTimer) clearTimeout(reportCopyTimer)
    reportCopyTimer = setTimeout(() => {
      copiedReportLink.value = false
      reportCopyTimer = null
    }, 1800)
  } catch {
    copiedReportLink.value = false
  }
}

onBeforeUnmount(() => {
  if (reportCopyTimer) {
    clearTimeout(reportCopyTimer)
    reportCopyTimer = null
  }
})
</script>

<template>
  <aside class="min-w-0 space-y-4">
    <section class="fc-card p-4">
      <h2 class="text-sm font-extrabold text-[#222222]">作品信息</h2>
      <dl class="meta-table mt-3">
        <div class="meta-row">
          <dt>创作者</dt>
          <dd>
            <NuxtLink
              v-if="project.owner_id"
              :to="'/u/' + project.owner_id"
              class="font-semibold text-[#606060] hover:text-[#FA5C5C] hover:underline"
            >{{ project.owner_nickname || '创作者' }}</NuxtLink>
            <template v-else>{{ project.owner_nickname || '—' }}</template>
          </dd>
        </div>
        <div class="meta-row">
          <dt>作品类型</dt>
          <dd>{{ categoryLabel(project.category) }}</dd>
        </div>
        <div v-if="project.tags?.length" class="meta-row">
          <dt>作品标签</dt>
          <dd>
            <div class="flex flex-wrap items-center gap-1.5">
              <NuxtLink
                v-for="tag in project.tags"
                :key="tag"
                :to="{ path: '/', query: { tag } }"
                class="inline-flex items-center rounded-[5px] bg-[#F2F1ED] px-2 py-0.5 text-[11px] font-medium leading-tight text-[#52525B] transition-colors hover:bg-[#FFF1F2] hover:text-[#BE123C]"
              >
                #{{ tag }}
              </NuxtLink>
            </div>
          </dd>
        </div>
        <div class="meta-row">
          <dt>可见性</dt>
          <dd>{{ visibilityLabel(project.is_owner ? visibility : project.visibility) }}</dd>
        </div>
        <div class="meta-row">
          <dt>实测模型</dt>
          <dd>
            <div v-if="modelDisclosures.length" class="flex flex-wrap items-center gap-1.5">
              <ModelCostBadge
                v-for="item in modelDisclosures"
                :key="item.model_name"
                :model-name="item.model_name"
                :show-cost="false"
              />
              <span class="text-[11.5px] text-[#606060]">{{ modelDisclosures.length }} 个模型</span>
            </div>
            <span v-else>—</span>
          </dd>
        </div>
        <div class="meta-row">
          <dt>浏览</dt>
          <dd class="fc-num">{{ (project.view_count || 0).toLocaleString() }}</dd>
        </div>
        <div class="meta-row">
          <dt>复刻</dt>
          <dd class="fc-num">{{ (project.fork_count || 0).toLocaleString() }}</dd>
        </div>
        <div class="meta-row">
          <dt>发布时间</dt>
          <dd class="fc-num">{{ formatDateTime(project.created_at) }}</dd>
        </div>
        <div class="meta-row">
          <dt>呈现方式</dt>
          <dd>{{ project.category === 'html_app' ? '沙箱在线运行' : '图文阅读' }}</dd>
        </div>
      </dl>

      <div v-if="project.is_owner" class="mt-4 border-t border-[#E8E8E8] pt-3">
        <label for="visibility-select" class="block text-[11.5px] font-bold text-[#606060]">
          切换作品可见性
        </label>
        <select
          id="visibility-select"
          class="fc-input mt-1.5 w-full text-xs"
          :value="visibility"
          :disabled="savingVisibility"
          @change="onVisibilityChange"
        >
          <option value="private">私有（仅自己可见）</option>
          <option value="unlisted">仅链接可见</option>
          <option value="public">公开（所有人可发现）</option>
        </select>
        <p
          v-if="visibilityMessage"
          class="mt-2 text-[11.5px] leading-relaxed"
          :class="visibilityTone === 'success' ? 'text-[#16A34A]' : 'text-[#DC2626]'"
          role="status"
        >
          {{ visibilityMessage }}
        </p>
        <button
          v-if="needsRedactionFix"
          type="button"
          class="fc-btn fc-btn-primary fc-btn-sm mt-2 w-full"
          :disabled="redacting"
          @click="emit('redact-republish')"
        >
          {{ redacting ? '正在脱敏…' : '一键脱敏并重新公开' }}
        </button>
      </div>
    </section>

    <ProjectEvalScoresCard v-if="evalCards.length" :cards="evalCards" />

    <section v-if="modelDisclosures.length" class="fc-card p-4">
      <h2 class="text-sm font-bold text-[#18181B]">模型来源</h2>
      <ul class="mt-3 space-y-2">
        <li
          v-for="item in modelDisclosures"
          :key="`${item.model_name}-${item.filing_no}`"
          class="fc-subpanel px-3 py-2.5"
        >
          <div class="flex items-start gap-2.5">
            <ModelCostBadge :model-name="item.model_name" :show-cost="false" />
            <div class="min-w-0">
              <p class="truncate text-xs font-semibold text-[#18181B]" :title="item.model_name">
                {{ formatModelDisplayName(item.model_name) }}
              </p>
              <p class="mt-0.5 text-[11px] text-[#71717A]">
                {{ item.filing_no && !item.filing_no.includes('依法合规') ? item.filing_no : '由对应上游模型服务商提供' }}
              </p>
            </div>
          </div>
        </li>
      </ul>
    </section>

    <div class="px-1 pt-1">
      <button
        type="button"
        class="inline-flex items-center gap-1.5 text-xs text-[#8A8A93] transition-colors hover:text-[#18181B]"
        :aria-expanded="reportOpen"
        @click="reportOpen = !reportOpen"
      >
        <svg class="h-3.5 w-3.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
          <path d="M3 2.5v11M3 3.5h8.5l-1.5 3 1.5 3H3" />
        </svg>
        <span>{{ reportOpen ? '收起举报表单' : '反馈侵权或违规内容' }}</span>
      </button>

      <section v-if="reportOpen" class="fc-card mt-2.5 p-4">
        <p class="text-[11.5px] leading-relaxed text-[#71717A]">
          如发现侵权、违规或泄露隐私内容，欢迎及时反馈，我们会尽快核查处理。
        </p>
        <div class="mt-3 space-y-2.5">
          <div>
            <label for="report-reason" class="block text-[11.5px] font-semibold text-[#52525B]">举报类型</label>
            <select id="report-reason" v-model="reportReason" class="fc-input mt-1 w-full text-xs">
              <option v-for="reason in reportReasons" :key="reason" :value="reason">{{ reason }}</option>
            </select>
          </div>
          <div>
            <label for="report-detail" class="block text-[11.5px] font-semibold text-[#52525B]">补充说明</label>
            <textarea
              id="report-detail"
              v-model="reportDetail"
              rows="3"
              maxlength="500"
              class="fc-input mt-1 w-full text-xs"
              placeholder="请描述具体问题，便于我们快速定位"
            ></textarea>
          </div>
          <div class="flex flex-wrap items-center gap-2">
            <a :href="reportMailto" class="fc-btn fc-btn-primary px-3 py-1.5 text-xs">发送举报邮件</a>
            <button type="button" class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs" @click="copyReportLink">
              {{ copiedReportLink ? '链接已复制' : '复制作品链接' }}
            </button>
          </div>
        </div>
      </section>
    </div>
  </aside>
</template>

<style scoped>
.meta-table {
  display: flex;
  flex-direction: column;
  margin: 0;
}

.meta-row {
  display: grid;
  grid-template-columns: 72px minmax(0, 1fr);
  gap: 8px;
  align-items: start;
  padding: 8px 0;
  border-bottom: 1px solid rgba(24, 24, 27, 0.05);
  font-size: 12px;
  line-height: 1.5;
}

.meta-row:last-child {
  border-bottom: none;
}

.meta-row dt {
  color: #8a8a93;
}

.meta-row dd {
  margin: 0;
  color: #18181b;
  font-weight: 600;
}
</style>