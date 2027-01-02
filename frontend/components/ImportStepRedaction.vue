<script setup lang="ts">
// 模块职责：导入向导第 3 步——本地隐私扫描结果展示（统计/命中清单/高亮预览）+ 一键脱敏入口 +
//   脱敏确认勾选与「创建私有作品」提交。
// 渲染模式：仅用于 /import/** 工作台（SPA）；扫描全部在本地内存中用正则完成，原文不因扫描而上传。
// 关键数据流：props doc（UCAS v1.0）/workTitle/redactionConfirmed/submitting/错误信息输入；
//   emits mask-all、update:redactionConfirmed、back、submit 输出。
//   本组件是纯展示 + 事件的「哑组件」：真正的占位符替换与提交请求都由父页面执行。
// 安全边界：命中原文只经 {{ }} 插值渲染（Vue 自动转义），绝不拼接/注入 HTML；
//   作品创建后默认私密，转公开前 Go 服务端还会做二次 PII 扫描与内容机审。
import { scanText } from '~/composables/useRedactor'
import type { RedactionCategory, RedactionHit } from '~/composables/useRedactor'
import type { UCASDocument, UCASRole } from '~/utils/ucas'

// ==================== 1. 类型与文案映射 ====================
// 后端 422 校验返回的字段级错误，逐条展示在提交区。
interface FieldErrorItem {
  field: string
  message: string
}

const props = withDefaults(
  defineProps<{
    doc: UCASDocument
    workTitle: string
    platformLabel: string
    platformIconUrl: string
    categoryLabel: string
    maskNotice?: string
    redactionConfirmed: boolean
    submitting: boolean
    submitError?: string
    fieldErrors?: FieldErrorItem[]
  }>(),
  {
    maskNotice: '',
    submitError: '',
    fieldErrors: () => []
  }
)

const emit = defineEmits<{
  (e: 'mask-all'): void
  (e: 'update:redactionConfirmed', value: boolean): void
  (e: 'back'): void
  (e: 'submit'): void
}>()

// 七类敏感信息与 useRedactor 的规则一一对应：密钥类为高危，身份证/手机号/邮箱/内网 IP 等隐私类为中危。
const categoryLabels: Record<RedactionCategory, string> = {
  api_key: '通用 API Key',
  bearer_token: 'Bearer 令牌',
  cloud_key: '云厂商访问密钥',
  id_card: '身份证号',
  phone: '手机号',
  email: '电子邮箱',
  private_ip: '内网 IP 地址'
}

const roleLabels: Record<UCASRole, string> = {
  user: '用户',
  assistant: '模型',
  system: '系统'
}

// 密钥类子集：用于把命中拆成「密钥类 / 隐私类」两组统计（与按 high/medium 分级是两个交叉维度）。
const secretCategories: RedactionCategory[] = ['api_key', 'bearer_token', 'cloud_key']

// ==================== 2. 扫描管线 ====================
// 扫描目标覆盖所有可能藏敏感信息的字段：作品标题 + 每轮正文 + 思考过程 + 各产物源码，一处不漏。
interface ScanTarget {
  location: string
  role: string
  text: string
}

interface HitItem {
  key: number
  location: string
  label: string
  severity: 'high' | 'medium'
  placeholder: string
}

interface PreviewSegment {
  key: number
  text: string
  severity?: 'high' | 'medium'
  label?: string
}

interface PreviewCard {
  key: number
  location: string
  role: string
  segments: PreviewSegment[]
  hasHits: boolean
}

// 「仅看含敏感项」是纯展示开关：只过滤预览卡片列表，不影响扫描结果与命中统计。
const showHitsOnly = ref(false)

// 单次遍历同时产出三份数据（全量命中 / 清单条目 / 高亮分段卡片），避免同一文本重复跑正则；
// doc 或标题变化时 computed 整体重算——父页面执行一键脱敏写回 doc 后，命中数自动归零形成闭环。
const scanResult = computed<{
  allHits: RedactionHit[]
  hitItems: HitItem[]
  previewCards: PreviewCard[]
}>(() => {
  const targets: ScanTarget[] = []

  if (props.workTitle.trim()) {
    targets.push({ location: '作品标题', role: '标题', text: props.workTitle })
  }

  props.doc.nodes.forEach((node, index) => {
    const role = roleLabels[node.role] ?? node.role
    targets.push({
      location: `第 ${index + 1} 轮 · ${role}`,
      role,
      text: node.content
    })

    if (node.reasoning && node.reasoning.trim()) {
      targets.push({
        location: `第 ${index + 1} 轮 · 思考过程`,
        role: '思考过程',
        text: node.reasoning
      })
    }

    for (const artifact of node.artifacts ?? []) {
      if (artifact.source_code && artifact.source_code.trim()) {
        const artifactLabel = `${artifact.artifact_type.toUpperCase()} 产物`
        targets.push({
          location: `第 ${index + 1} 轮 · ${artifactLabel}`,
          role: artifactLabel,
          text: artifact.source_code
        })
      }
    }
  })

  const allHits: RedactionHit[] = []
  const hitItems: HitItem[] = []
  const previewCards: PreviewCard[] = []

  targets.forEach((target, targetIndex) => {
    const hits = scanText(target.text)

    for (const hit of hits) {
      allHits.push(hit)
      hitItems.push({
        key: hitItems.length,
        location: target.location,
        label: categoryLabels[hit.category],
        severity: hit.severity,
        placeholder: hit.placeholder
      })
    }

    // 高亮分段：scanText 返回的命中已按位置排序且互不重叠，用 cursor 把原文切成
    // 「普通片段 / 命中片段」交替序列，模板对命中片段套 <mark> 高亮——
    // 用结构化分段而非字符串替换成 HTML，从根上消除注入面。
    const segments: PreviewSegment[] = []
    let cursor = 0
    for (const hit of hits) {
      if (hit.start > cursor) {
        segments.push({ key: segments.length, text: target.text.slice(cursor, hit.start) })
      }
      segments.push({
        key: segments.length,
        text: target.text.slice(hit.start, hit.end),
        severity: hit.severity,
        label: categoryLabels[hit.category]
      })
      cursor = hit.end
    }
    if (cursor < target.text.length) {
      segments.push({ key: segments.length, text: target.text.slice(cursor) })
    }

    previewCards.push({
      key: targetIndex,
      location: target.location,
      role: target.role,
      segments,
      hasHits: hits.length > 0
    })
  })

  return { allHits, hitItems, previewCards }
})

// ==================== 3. 统计与展示过滤 ====================
const allHits = computed(() => scanResult.value.allHits)
const hitItems = computed(() => scanResult.value.hitItems)
const highHits = computed(() => allHits.value.filter((hit) => hit.severity === 'high'))
const mediumHits = computed(() => allHits.value.filter((hit) => hit.severity === 'medium'))
const secretHitCount = computed(
  () => allHits.value.filter((hit) => secretCategories.includes(hit.category)).length
)
const piiHitCount = computed(() => allHits.value.length - secretHitCount.value)

// 预览卡片过滤：标题卡只在命中时展示（无命中的标题没有查看价值）；
// 「仅看含敏感项」开启且确有命中时才过滤，零命中时保持全量展示以便用户确认扫描覆盖了内容。
const previewCards = computed<PreviewCard[]>(() => {
  const cards = scanResult.value.previewCards.filter(
    (card) => card.location !== '作品标题' || card.hasHits
  )
  if (!showHitsOnly.value || allHits.value.length === 0) return cards
  return cards.filter((card) => card.hasHits)
})

// ==================== 4. 动作出口 ====================
// 一键脱敏只发 mask-all 事件：父页面统一把所有命中替换为占位符并写回 doc/标题，
// 本组件不直接改 props。提交按钮在模板中受 redactionConfirmed 勾选门禁（未确认不可创建），
// submitting 期间同时禁用，防止重复创建。
function handleMaskAll() {
  if (allHits.value.length === 0) return
  emit('mask-all')
}
</script>

<template>
  <div class="min-w-0 max-w-full">
    <section class="fc-card p-5">
      <div class="flex flex-wrap items-center justify-between gap-3">
        <h2 class="text-sm font-bold text-[#222222]">本地隐私安全扫描</h2>
        <button
          v-if="allHits.length > 0"
          type="button"
          class="fc-btn fc-btn-primary px-3.5 py-1.5 text-xs"
          @click="handleMaskAll"
        >
          一键全部脱敏（共 {{ allHits.length }} 处）
        </button>
        <button
          v-else
          type="button"
          class="fc-btn fc-btn-secondary px-3.5 py-1.5 text-xs"
          disabled
        >
          已安全 · 无需脱敏
        </button>
      </div>

      <div class="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
        <div class="fc-subpanel px-3 py-2">
          <p class="text-[11px] text-[#858585]">高危命中</p>
          <p
            class="fc-num mt-0.5 text-lg font-bold"
            :class="highHits.length > 0 ? 'text-[#C62828]' : 'text-[#222222]'"
          >
            {{ highHits.length }}
          </p>
        </div>
        <div class="fc-subpanel px-3 py-2">
          <p class="text-[11px] text-[#858585]">中危命中</p>
          <p
            class="fc-num mt-0.5 text-lg font-bold"
            :class="mediumHits.length > 0 ? 'text-[#C2410C]' : 'text-[#222222]'"
          >
            {{ mediumHits.length }}
          </p>
        </div>
        <div class="fc-subpanel px-3 py-2">
          <p class="text-[11px] text-[#858585]">密钥类</p>
          <p class="fc-num mt-0.5 text-lg font-bold text-[#222222]">{{ secretHitCount }}</p>
        </div>
        <div class="fc-subpanel px-3 py-2">
          <p class="text-[11px] text-[#858585]">隐私类</p>
          <p class="fc-num mt-0.5 text-lg font-bold text-[#222222]">{{ piiHitCount }}</p>
        </div>
      </div>

      <div
        v-if="maskNotice"
        class="mt-3 rounded-[3px] border border-[#BFE3CB] bg-[#F0FAF3] px-3 py-2 text-xs leading-relaxed text-[#16A34A]"
        role="status"
      >
        {{ maskNotice }}
      </div>
      <div
        v-else-if="allHits.length === 0"
        class="mt-3 rounded-[3px] border border-[#BFE3CB] bg-[#F0FAF3] px-3 py-2 text-xs leading-relaxed text-[#16A34A]"
        role="status"
      >
        本地扫描通过，未发现 API Key、手机号、邮箱或内网 IP
      </div>

      <div v-if="hitItems.length > 0" class="mt-3">
        <p class="text-xs font-semibold text-[#222222]">命中清单</p>
        <div class="mt-2 max-h-[160px] space-y-1.5 overflow-auto pr-1">
          <div
            v-for="item in hitItems"
            :key="item.key"
            class="flex flex-wrap items-center justify-between gap-x-2 gap-y-1 rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] px-2.5 py-1.5 text-[11px]"
          >
            <div class="flex min-w-0 flex-wrap items-center gap-1.5">
              <span
                class="fc-badge shrink-0"
                :class="
                  item.severity === 'high'
                    ? 'bg-[#FDECEC] text-[#C62828]'
                    : 'bg-[#FFF6E0] text-[#946200]'
                "
              >
                {{ item.severity === 'high' ? '高危' : '中危' }}
              </span>
              <span class="min-w-0 break-words font-medium text-[#222222]">{{ item.label }}</span>
              <span class="min-w-0 break-words text-[#858585]">{{ item.location }}</span>
            </div>
            <span class="shrink-0 text-[#858585]">替换为 {{ item.placeholder }}</span>
          </div>
        </div>
      </div>

      <div class="mt-4 flex flex-wrap items-center justify-between gap-2">
        <p class="text-xs font-semibold text-[#222222]">对话内容高亮预览</p>
        <div v-if="allHits.length > 0" class="flex items-center gap-1.5">
          <button
            type="button"
            class="rounded-[3px] border px-2.5 py-1 text-[11px] font-medium transition-colors"
            :class="
              showHitsOnly
                ? 'border-[#FA5C5C] bg-[#FFF5F5] text-[#FA5C5C]'
                : 'border-[#E0E0E0] bg-white text-[#606060] hover:border-[#BDBDBD] hover:bg-[#FAFAFA]'
            "
            :aria-pressed="showHitsOnly"
            @click="showHitsOnly = true"
          >
            仅看含敏感项
          </button>
          <button
            type="button"
            class="rounded-[3px] border px-2.5 py-1 text-[11px] font-medium transition-colors"
            :class="
              !showHitsOnly
                ? 'border-[#FA5C5C] bg-[#FFF5F5] text-[#FA5C5C]'
                : 'border-[#E0E0E0] bg-white text-[#606060] hover:border-[#BDBDBD] hover:bg-[#FAFAFA]'
            "
            :aria-pressed="!showHitsOnly"
            @click="showHitsOnly = false"
          >
            查看全部
          </button>
        </div>
      </div>

      <div class="mt-2 max-h-[340px] space-y-2.5 overflow-auto pr-1">
        <article
          v-for="card in previewCards"
          :key="card.key"
          class="rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-2.5"
        >
          <div class="mb-1.5 flex flex-wrap items-center gap-1.5">
            <span class="fc-badge shrink-0 bg-[#ECECEC] text-[#606060]">{{ card.location }}</span>
          </div>
          <div class="whitespace-pre-wrap break-words [overflow-wrap:anywhere] font-mono text-xs leading-relaxed text-[#222222]">
            <template v-for="seg in card.segments" :key="seg.key">
              <mark
                v-if="seg.severity"
                class="fc-hit"
                :class="seg.severity === 'high' ? 'fc-hit-high' : 'fc-hit-medium'"
                :title="seg.label"
              >{{ seg.text }}</mark>
              <span v-else>{{ seg.text }}</span>
            </template>
          </div>
        </article>
      </div>
    </section>

    <section class="fc-card mt-5 p-5">
      <div class="fc-subpanel flex flex-wrap items-center gap-x-4 gap-y-2 px-4 py-3 text-xs">
        <span class="inline-flex min-w-0 items-center gap-1.5">
          <img
            v-if="platformIconUrl"
            :src="platformIconUrl"
            alt=""
            width="18"
            height="18"
            class="h-[18px] w-[18px] shrink-0 object-contain"
            loading="lazy"
            decoding="async"
          >
          <span class="font-semibold text-[#18181B]">{{ platformLabel }}</span>
        </span>
        <span class="fc-badge shrink-0 bg-[#FFF1F2] text-[#BE123C]">{{ categoryLabel }}</span>
        <span class="min-w-0 max-w-full break-words text-xs font-bold text-[#18181B]">{{ workTitle }}</span>
        <span class="fc-num shrink-0 text-[#71717A]">{{ doc.nodes.length }} 轮对话</span>
        <span class="shrink-0 text-[#71717A]">默认私密</span>
      </div>

      <label class="mt-4 flex cursor-pointer items-start gap-2.5 text-xs leading-relaxed text-[#18181B]">
        <input
          type="checkbox"
          class="mt-0.5 h-4 w-4 shrink-0 accent-[#E5484D]"
          :checked="redactionConfirmed"
          @change="emit('update:redactionConfirmed', ($event.target as HTMLInputElement).checked)"
        >
        <span>
          我已确认完成隐私脱敏
          <span class="mt-0.5 block text-[#71717A]">
            作品创建后默认私密，选择公开时平台会再次复核敏感信息。
          </span>
        </span>
      </label>

      <div
        v-if="submitError || (fieldErrors && fieldErrors.length > 0)"
        class="mt-4 rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-3 py-2.5 text-xs leading-relaxed text-[#C62828]"
        role="alert"
      >
        <p v-if="submitError">{{ submitError }}</p>
        <ul
          v-if="fieldErrors && fieldErrors.length > 0"
          class="list-disc space-y-1 pl-5"
          :class="submitError ? 'mt-1.5' : ''"
        >
          <li v-for="(item, index) in fieldErrors" :key="`${item.field}-${index}`">
            {{ item.message }}
          </li>
        </ul>
      </div>

      <div class="mt-4 flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <button
          type="button"
          class="fc-btn fc-btn-ghost self-start text-xs"
          @click="emit('back')"
        >
          ← 返回修改信息
        </button>
        <button
          type="button"
          class="fc-btn fc-btn-primary min-w-[140px]"
          :disabled="!redactionConfirmed || submitting"
          @click="emit('submit')"
        >
          {{ submitting ? '创建中…' : '创建私有作品' }}
        </button>
      </div>
    </section>
  </div>
</template>
