<script setup lang="ts">
import { MODEL_BRANDS, findModelBrand } from '~/utils/models'

interface ExploreProject {
  id: string
  slug: string
  title: string
  summary: string
  category: string
  cover_image_url?: string
  is_verified?: boolean
  view_count?: number
  fork_count?: number
  primary_model?: string
  primary_cost_cny?: number
  has_html?: boolean
  has_doc?: boolean
  has_compare?: boolean
  excerpt?: string
  models?: string[]
  excerpt_label?: string
  is_prompt?: boolean
  author_name?: string
  created_at?: string
}

interface ApiEnvelope<T> {
  code: number
  message: string
  request_id: string
  data: T
}

interface ExplorePayload {
  items?: ExploreProject[]
  total?: number
}

type SortKey = 'hot' | 'forks' | 'new'

interface CapabilitySlot {
  key: 'play' | 'doc' | 'compare'
  symbol: string
  on: boolean
  title: string
  onClass: string
}

const config = useRuntimeConfig()
const requestUrl = useRequestURL()

const activeCategory = ref<'all' | 'html_app' | 'doc_report' | 'image_gallery'>('all')
const activeModelKey = ref('')
const activeKeyword = ref('')
const sortBy = ref<SortKey>('hot')

const categories: { key: 'all' | 'html_app' | 'doc_report' | 'image_gallery'; label: string }[] = [
  { key: 'all', label: '全部作品' },
  { key: 'html_app', label: '可运行网页 & 小游戏' },
  { key: 'doc_report', label: '商业研报 & 图文' },
  { key: 'image_gallery', label: '图文对比画廊' }
]

const sortOptions: { key: SortKey; label: string }[] = [
  { key: 'hot', label: '热门' },
  { key: 'forks', label: '最多 Fork' },
  { key: 'new', label: '最新发布' }
]

const hotTags: { label: string; keyword: string }[] = [
  { label: '#3D网页', keyword: '3D' },
  { label: '#数据大屏', keyword: '大屏' },
  { label: '#小游戏', keyword: '小游戏' },
  { label: '#商业研报', keyword: '研报' },
  { label: '#效率工具', keyword: '看板' }
]

const fallbackProjects: ExploreProject[] = [
  {
    id: 'demo-solar-system',
    slug: 'solar-system-3d',
    title: '3D 交互太阳系网页',
    summary: '保留行星轨道动画、拖拽缩放与星尘背景，单文件直接在线运行。',
    category: 'html_app',
    cover_image_url: '/covers/solar-system.svg',
    is_verified: true,
    view_count: 1840,
    fork_count: 126,
    primary_model: 'DeepSeek-V3',
    primary_cost_cny: 0.015,
    has_html: true,
    has_doc: false,
    has_compare: true,
    excerpt: '请用单文件 HTML + Canvas 制作一个可拖拽缩放的 3D 太阳系网页，包含行星轨道、悬停标签与深空星尘背景。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['DeepSeek-V3', 'Qwen-Max', 'Doubao-1.5-Pro'],
    author_name: '林同学',
    created_at: '2026-12-28T09:00:00Z'
  },
  {
    id: 'demo-sea-ev-report',
    slug: 'sea-ev-market-report',
    title: '新能源出海商业研报',
    summary: '含关键财务指标对比表与区域渗透率分析，支持一键切换历史版本。',
    category: 'doc_report',
    cover_image_url: '',
    is_verified: true,
    view_count: 1120,
    fork_count: 53,
    primary_model: 'Kimi k1.5',
    primary_cost_cny: 0.031,
    has_html: false,
    has_doc: true,
    has_compare: true,
    excerpt: '2026 年东南亚新能源乘用车渗透率预计突破 18%，采用本地化组装策略的品牌在关税与物流环节具备更稳健的成本结构。',
    excerpt_label: '研报核心结论',
    is_prompt: false,
    models: ['Kimi k1.5', 'DeepSeek-V3', 'Qwen-Max'],
    author_name: '投研笔记',
    created_at: '2026-12-26T14:20:00Z'
  },
  {
    id: 'demo-bi-dashboard',
    slug: 'ecommerce-bi-dashboard',
    title: '财务 SaaS 数据大屏',
    summary: '同一份大屏提示词并发实测三款模型，对比响应式图表排版与交互细节。',
    category: 'html_app',
    cover_image_url: '/covers/data-dashboard.svg',
    is_verified: true,
    view_count: 1295,
    fork_count: 84,
    primary_model: 'DeepSeek-V3',
    primary_cost_cny: 0.022,
    has_html: true,
    has_doc: false,
    has_compare: true,
    excerpt: '制作一个深色科技风的财务 SaaS 实时数据大屏，包含收入趋势折线、渠道柱状对比与核心指标卡片，适配桌面与手机。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['DeepSeek-V3', 'Qwen-Max', 'Doubao-1.5-Pro'],
    author_name: '数据喵',
    created_at: '2026-12-25T10:00:00Z'
  },
  {
    id: 'demo-due-diligence',
    slug: 'competitor-due-diligence',
    title: '竞品需求尽调审查流',
    summary: '输入产品想法自动拆解市场空白、商业漏洞与定价验证方案。',
    category: 'doc_report',
    cover_image_url: '',
    is_verified: true,
    view_count: 760,
    fork_count: 27,
    primary_model: 'GLM-4-Plus',
    primary_cost_cny: 0.026,
    has_html: false,
    has_doc: true,
    has_compare: true,
    excerpt: '请以资深投资顾问视角审查以下产品创意，列出 5 个可能导致失败的隐形漏洞、毛利风险与最小验证方案，并按严重度排序输出表格。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['GLM-4-Plus', 'ERNIE-4.5'],
    author_name: '产品老陈',
    created_at: '2026-12-24T11:30:00Z'
  },
  {
    id: 'demo-kanban',
    slug: 'local-kanban-board',
    title: '极简本地拖拽看板',
    summary: '零依赖原生 JS 实现三列拖拽、本地自动保存与手机端横向滑动适配。',
    category: 'html_app',
    cover_image_url: '/covers/kanban-board.svg',
    is_verified: true,
    view_count: 980,
    fork_count: 34,
    primary_model: 'Doubao-1.5-Pro',
    primary_cost_cny: 0.014,
    has_html: true,
    has_doc: false,
    has_compare: true,
    excerpt: '用原生 JavaScript 写一个三列可拖拽看板，支持添加任务、本地自动保存、键盘快捷键与 375px 手机端适配。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['Doubao-1.5-Pro', 'DeepSeek-V3'],
    author_name: 'VibeCoder',
    created_at: '2026-12-23T16:45:00Z'
  },
  {
    id: 'demo-physics-game',
    slug: 'canvas-ball-game',
    title: '物理弹球消除小游戏',
    summary: '单文件 Canvas 碰撞物理引擎，支持手机横竖屏直接游玩。',
    category: 'html_app',
    cover_image_url: '/covers/physics-game.svg',
    is_verified: true,
    view_count: 1430,
    fork_count: 51,
    primary_model: 'MiniMax-Text-01',
    primary_cost_cny: 0.018,
    has_html: true,
    has_doc: false,
    has_compare: true,
    excerpt: '做一个单文件 Canvas 物理弹球消除小游戏，包含挡板反弹、砖块消除、连击计分与音效反馈，适配触屏操作。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['MiniMax-Text-01', 'Doubao-1.5-Pro'],
    author_name: '像素工坊',
    created_at: '2026-12-22T08:15:00Z'
  },
  {
    id: 'demo-pricing-page',
    slug: 'saas-pricing-page',
    title: '独立产品定价页模板',
    summary: '亮色高转化三栏定价对比表与年付月付切换交互。',
    category: 'html_app',
    cover_image_url: '',
    is_verified: false,
    view_count: 655,
    fork_count: 15,
    primary_model: 'Hunyuan-TurboS',
    primary_cost_cny: 0.019,
    has_html: true,
    has_doc: false,
    has_compare: true,
    excerpt: '生成一个浅色高转化 SaaS 定价页，包含免费 / 专业 / 团队三栏对比、年付月付开关、常见问题折叠面板，风格克制简洁。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['Hunyuan-TurboS', 'Qwen-Max'],
    author_name: '前端小北',
    created_at: '2026-12-21T13:10:00Z'
  },
  {
    id: 'demo-sort-visualizer',
    slug: 'sorting-algorithm-visualizer',
    title: '交互式算法排序演示',
    summary: '快排、归并、堆排序分步动画与播放速度滑块控制。',
    category: 'html_app',
    cover_image_url: '',
    is_verified: false,
    view_count: 590,
    fork_count: 39,
    primary_model: 'DeepSeek-V3',
    primary_cost_cny: 0.012,
    has_html: true,
    has_doc: false,
    has_compare: false,
    excerpt: '支持快速排序、归并排序、堆排序三种模式同屏对比，实时高亮比较与交换操作，内置数组规模与播放速度滑块。',
    excerpt_label: '功能亮点',
    is_prompt: false,
    models: ['DeepSeek-V3'],
    author_name: '算法课代表',
    created_at: '2026-12-20T09:30:00Z'
  },
  {
    id: 'demo-notes-assistant',
    slug: 'notes-organizer',
    title: '跨平台笔记整理助手',
    summary: '粘贴会议纪要自动生成待办事项、负责人与时间线摘要卡片。',
    category: 'html_app',
    cover_image_url: '',
    is_verified: false,
    view_count: 430,
    fork_count: 21,
    primary_model: 'Step-2',
    primary_cost_cny: 0.017,
    has_html: true,
    has_doc: false,
    has_compare: true,
    excerpt: '做一个极简的会议纪要整理工具，支持粘贴长文本后自动提取待办事项、负责人与截止日期，并可导出为清单。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['Step-2', 'Qwen-Max'],
    author_name: '效率实验室',
    created_at: '2026-12-19T15:00:00Z'
  },
  {
    id: 'demo-consumption-report',
    slug: 'regional-consumption-trends',
    title: '区域消费趋势速览',
    summary: '按季度梳理区域消费结构变化，附关键结论摘要与数据表格。',
    category: 'doc_report',
    cover_image_url: '',
    is_verified: false,
    view_count: 380,
    fork_count: 9,
    primary_model: 'Spark Max',
    primary_cost_cny: 0.024,
    has_html: false,
    has_doc: true,
    has_compare: false,
    excerpt: '整理 2026 年区域消费结构变化趋势，包含季度对比表格、品类增速与渠道迁移结论，语言简洁面向业务团队。',
    excerpt_label: '核心提示词',
    is_prompt: true,
    models: ['Spark Max'],
    author_name: '消费观察员',
    created_at: '2026-12-18T12:00:00Z'
  }
]

const exploreUrl = computed(() => {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/explore` : `${base}/v1/public/explore`
  const params = new URLSearchParams()
  params.set('page_size', '48')
  params.set('sort', sortBy.value)
  return `${prefix}?${params.toString()}`
})

const { data: exploreRes, error: exploreError } = await useFetch<ApiEnvelope<ExplorePayload | ExploreProject[]>>(
  exploreUrl,
  {
    key: 'public-explore',
    timeout: 3000,
    lazy: false,
    retry: 0
  }
)

const remoteItems = computed<ExploreProject[]>(() => {
  const payload = exploreRes.value?.data
  if (!payload) return []
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload.items)) return payload.items
  return []
})

const usingFallback = computed(() => Boolean(exploreError.value) || remoteItems.value.length === 0)
const sourceProjects = computed<ExploreProject[]>(() => (usingFallback.value ? fallbackProjects : remoteItems.value))

const categoryCounts = computed<Record<string, number>>(() => {
  const counts: Record<string, number> = {
    all: sourceProjects.value.length,
    html_app: 0,
    doc_report: 0,
    image_gallery: 0
  }
  for (const item of sourceProjects.value) {
    if (item.category in counts) counts[item.category] += 1
  }
  return counts
})

function itemMatchesModel(item: ExploreProject, brandKey: string): boolean {
  const names = [...(item.models || []), item.primary_model || ''].filter(Boolean)
  return names.some((name) => findModelBrand(name)?.key === brandKey)
}

const displayedProjects = computed<ExploreProject[]>(() => {
  let list = sourceProjects.value.filter((item) => {
    if (activeCategory.value !== 'all' && item.category !== activeCategory.value) return false
    if (activeModelKey.value && !itemMatchesModel(item, activeModelKey.value)) return false
    if (activeKeyword.value) {
      const term = activeKeyword.value.toLowerCase()
      const haystack = [
        item.title,
        item.summary,
        item.excerpt || '',
        item.primary_model || '',
        ...(item.models || [])
      ]
        .join(' ')
        .toLowerCase()
      if (!haystack.includes(term)) return false
    }
    return true
  })

  if (sortBy.value === 'forks') {
    list = [...list].sort((a, b) => (b.fork_count || 0) - (a.fork_count || 0))
  } else if (sortBy.value === 'new') {
    if (usingFallback.value) {
      list = [...list].sort(
        (a, b) => new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime()
      )
    }
  } else {
    list = [...list].sort(
      (a, b) =>
        Number(Boolean(b.is_verified)) - Number(Boolean(a.is_verified)) ||
        (b.view_count || 0) - (a.view_count || 0)
    )
  }
  return list
})

const hasActiveFilter = computed(
  () => activeCategory.value !== 'all' || activeModelKey.value !== '' || activeKeyword.value !== ''
)

const activeModelLabel = computed(() => {
  if (!activeModelKey.value) return ''
  return MODEL_BRANDS.find((item) => item.key === activeModelKey.value)?.label || activeModelKey.value
})

const palette = ['#FA5C5C', '#D97706', '#2563EB', '#0EA5E9', '#16A34A', '#9333EA', '#0F766E', '#BE185D']

function accentFor(item: ExploreProject): string {
  const seed = `${item.slug}-${item.category}`
  let hash = 0
  for (let i = 0; i < seed.length; i += 1) {
    hash = (hash * 31 + seed.charCodeAt(i)) % 9973
  }
  return palette[hash % palette.length]
}

function hasCover(item: ExploreProject): boolean {
  return Boolean(item.cover_image_url && item.cover_image_url.trim())
}

function primaryModel(item: ExploreProject): string {
  return item.primary_model || item.models?.[0] || '未标注模型'
}

function primaryCost(item: ExploreProject): number | null {
  if (item.primary_cost_cny === null || item.primary_cost_cny === undefined) return null
  return Number(item.primary_cost_cny)
}

function authorName(item: ExploreProject): string {
  return item.author_name || '社区创作者'
}

function excerptText(item: ExploreProject): string {
  return item.excerpt?.trim() || item.summary || '暂无摘要'
}

function excerptLabel(item: ExploreProject): string {
  if (item.excerpt_label) return item.excerpt_label
  return item.category === 'doc_report' ? '研报核心结论' : '内容摘要'
}

function isPromptExcerpt(item: ExploreProject): boolean {
  return Boolean(item.is_prompt)
}

function capabilities(item: ExploreProject): CapabilitySlot[] {
  const hasPlay = item.has_html ?? item.category === 'html_app'
  const hasDoc = item.has_doc ?? item.category === 'doc_report'
  const hasCompare = item.has_compare ?? (item.models?.length || 0) >= 2
  return [
    {
      key: 'play',
      symbol: '▶',
      on: hasPlay,
      title: hasPlay ? '可在线运行 HTML' : '不含在线运行 HTML',
      onClass: 'fc-cap-play'
    },
    {
      key: 'doc',
      symbol: '📄',
      on: hasDoc,
      title: hasDoc ? '含结构化研报 / 文稿' : '不含结构化研报 / 文稿',
      onClass: 'fc-cap-doc'
    },
    {
      key: 'compare',
      symbol: '⇄',
      on: hasCompare,
      title: hasCompare ? `已实测多模型对比（${item.models?.length || 2}+）` : '暂未进行多模型对比',
      onClass: 'fc-cap-compare'
    }
  ]
}

function selectCategory(key: typeof activeCategory.value) {
  activeCategory.value = key
}

function selectModel(key: string) {
  activeModelKey.value = activeModelKey.value === key ? '' : key
}

function selectTag(keyword: string) {
  activeKeyword.value = activeKeyword.value === keyword ? '' : keyword
}

function resetFilters() {
  activeCategory.value = 'all'
  activeModelKey.value = ''
  activeKeyword.value = ''
}

const ogImage = new URL('/covers/solar-system.svg', requestUrl.origin).toString()

useSeoMeta({
  title: '发现作品 — ForkCraft 复刻工坊｜可运行、可分叉的 AI 作品墙',
  description:
    '浏览可在线运行的 AI 生成网页、可视化大屏与结构化商业研报，查看实测模型与单次花费，一键 Fork 换模型复现对比。',
  ogTitle: 'ForkCraft 复刻工坊 — 发现可运行、可分叉的 AI 作品',
  ogDescription: '在线运行 AI 生成网页与研报，查看实测模型与单次花费，一键分叉并跨模型对比。',
  ogImage,
  ogType: 'website',
  twitterCard: 'summary_large_image',
  twitterTitle: 'ForkCraft 复刻工坊 — 发现可运行、可分叉的 AI 作品',
  twitterDescription: '在线运行 AI 生成网页与研报，查看实测模型与单次花费。',
  robots: 'index,follow'
})
</script>

<template>
  <div class="fc-browse">
    <div class="fc-browse-layout">
      <aside class="fc-sidebar" aria-label="作品筛选">
        <div class="fc-side-group">
          <h3>作品类型</h3>
          <ul class="fc-side-list">
            <li v-for="cat in categories" :key="cat.key">
              <button
                type="button"
                class="fc-side-item"
                :class="{ active: activeCategory === cat.key }"
                @click="selectCategory(cat.key)"
              >
                <span>{{ cat.label }}</span>
                <span class="fc-num text-[11px]">{{ categoryCounts[cat.key] || 0 }}</span>
              </button>
            </li>
          </ul>
        </div>

        <div class="fc-side-group">
          <h3>实测模型</h3>
          <ul class="fc-side-list">
            <li>
              <button
                type="button"
                class="fc-side-item"
                :class="{ active: activeModelKey === '' }"
                @click="activeModelKey = ''"
              >
                <span>全部模型</span>
              </button>
            </li>
            <li v-for="brand in MODEL_BRANDS" :key="brand.key">
              <button
                type="button"
                class="fc-side-item"
                :class="{ active: activeModelKey === brand.key }"
                @click="selectModel(brand.key)"
              >
                <span class="flex min-w-0 items-center gap-1.5">
                  <img
                    :src="brand.iconUrl"
                    alt=""
                    width="16"
                    height="16"
                    class="h-4 w-4 shrink-0 object-contain"
                    loading="lazy"
                  />
                  <span class="truncate">{{ brand.label }}</span>
                </span>
              </button>
            </li>
          </ul>
        </div>

        <div class="fc-side-group">
          <h3>热门标签</h3>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="tag in hotTags"
              :key="tag.keyword"
              type="button"
              class="fc-tag-btn"
              :class="{ active: activeKeyword === tag.keyword }"
              @click="selectTag(tag.keyword)"
            >
              {{ tag.label }}
            </button>
          </div>
        </div>
      </aside>

      <main class="fc-browse-main">
        <div class="fc-browse-header">
          <div class="min-w-0">
            <h1 class="text-[22px] font-black tracking-tight text-[#222222]">发现可运行、可分叉的 AI 作品</h1>
            <p class="mt-1 text-xs text-[#858585]">
              共 {{ displayedProjects.length }} 个作品
              <template v-if="activeModelLabel"> · 模型：{{ activeModelLabel }}</template>
              <template v-if="activeKeyword"> · 关键词：{{ activeKeyword }}</template>
            </p>
          </div>
          <div class="flex items-center gap-2">
            <button
              v-if="hasActiveFilter"
              type="button"
              class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs"
              @click="resetFilters"
            >
              重置筛选
            </button>
            <NuxtLink to="/import" class="fc-btn fc-btn-primary px-3.5 py-1.5 text-xs">
              上传我的作品
            </NuxtLink>
          </div>
        </div>

        <div class="fc-sort-bar" role="tablist" aria-label="作品排序">
          <button
            v-for="option in sortOptions"
            :key="option.key"
            type="button"
            role="tab"
            class="fc-sort-tab"
            :class="{ active: sortBy === option.key }"
            :aria-selected="sortBy === option.key"
            @click="sortBy = option.key"
          >
            {{ option.label }}
          </button>
        </div>

        <div
          v-if="usingFallback"
          class="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-[3px] border border-[#E8E8E8] bg-white px-3.5 py-2.5 text-xs text-[#606060]"
        >
          <span>当前先为你展示精选示例作品，上传你的 AI 对话即可生成可运行作品。</span>
          <NuxtLink to="/import" class="shrink-0 font-semibold text-[#FA5C5C] hover:underline">
            上传作品 →
          </NuxtLink>
        </div>

        <div v-if="displayedProjects.length" class="fc-work-grid">
          <NuxtLink
            v-for="(item, index) in displayedProjects"
            :key="item.id || item.slug"
            :to="`/p/${item.slug}`"
            class="fc-card fc-work-card group flex flex-col"
            :class="{ 'fc-work-card-no-cover': !hasCover(item) }"
            :style="!hasCover(item) ? { '--card-accent': accentFor(item) } : undefined"
          >
            <template v-if="hasCover(item)">
              <div class="relative aspect-[315/210] overflow-hidden rounded-t-[3px] bg-[#EAEAEA]">
                <img
                  :src="item.cover_image_url"
                  :alt="item.title"
                  width="315"
                  height="210"
                  loading="lazy"
                  decoding="async"
                  class="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
                />
                <span
                  v-if="item.is_verified"
                  class="fc-badge absolute right-2 top-2 bg-[#FA5C5C] text-white shadow-[0_1px_2px_rgba(0,0,0,0.12)]"
                >
                  ✓ 实测对比
                </span>
              </div>

              <div class="flex flex-1 flex-col gap-1 p-3">
                <h2
                  class="line-clamp-2 text-[14.5px] font-extrabold leading-snug text-[#222222] transition-colors group-hover:text-[#FA5C5C]"
                >
                  {{ item.title }}
                </h2>
                <p class="line-clamp-2 text-xs leading-relaxed text-[#606060]">{{ item.summary }}</p>

                <div class="mt-1.5 flex items-center gap-2 text-xs text-[#858585]">
                  <ModelCostBadge :model-name="primaryModel(item)" :cost="primaryCost(item)" />
                  <span class="truncate">{{ authorName(item) }}</span>
                </div>

                <div class="mt-auto flex items-center justify-between gap-2 pt-2">
                  <span class="inline-flex shrink-0 items-center gap-1" aria-label="作品能力标识">
                    <span
                      v-for="cap in capabilities(item)"
                      :key="cap.key"
                      class="fc-cap-icon"
                      :class="cap.on ? cap.onClass : 'fc-cap-off'"
                      :title="cap.title"
                      :aria-label="cap.title"
                    >{{ cap.symbol }}</span>
                  </span>
                  <span class="fc-num text-[11.5px] text-[#858585]">Fork {{ item.fork_count || 0 }}</span>
                </div>
              </div>
            </template>

            <template v-else>
              <div class="flex flex-1 flex-col gap-2.5 px-3.5 pb-3 pt-3.5">
                <h2
                  class="text-base font-black leading-[1.32] tracking-[-0.01em] text-[#222222] transition-colors group-hover:text-[#FA5C5C]"
                >
                  {{ item.title }}
                </h2>

                <div class="fc-excerpt-box flex flex-1 flex-col gap-1">
                  <span class="text-[10.5px] font-extrabold uppercase tracking-[0.03em] text-[#858585]">
                    {{ excerptLabel(item) }}
                  </span>
                  <p class="fc-excerpt-text line-clamp-4" :class="{ 'fc-excerpt-prompt': isPromptExcerpt(item) }">
                    {{ excerptText(item) }}
                  </p>
                </div>

                <div class="flex items-center gap-2 text-xs text-[#858585]">
                  <ModelCostBadge :model-name="primaryModel(item)" :cost="primaryCost(item)" />
                  <span class="truncate">{{ authorName(item) }}</span>
                </div>

                <div class="flex items-center justify-between gap-2 pt-0.5">
                  <span class="inline-flex shrink-0 items-center gap-1" aria-label="作品能力标识">
                    <span
                      v-for="cap in capabilities(item)"
                      :key="cap.key"
                      class="fc-cap-icon"
                      :class="cap.on ? cap.onClass : 'fc-cap-off'"
                      :title="cap.title"
                      :aria-label="cap.title"
                    >{{ cap.symbol }}</span>
                  </span>
                  <span class="fc-num text-[11.5px] text-[#858585]">Fork {{ item.fork_count || 0 }}</span>
                </div>
              </div>
            </template>
          </NuxtLink>
        </div>

        <div v-else class="fc-card flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
          <p class="text-sm font-semibold text-[#222222]">没有找到匹配的作品</p>
          <p class="text-xs text-[#858585]">换一个筛选条件，或清空筛选查看全部作品。</p>
          <button type="button" class="fc-btn fc-btn-secondary px-4 py-1.5 text-xs" @click="resetFilters">
            查看全部作品
          </button>
        </div>
      </main>
    </div>
  </div>
</template>

<style scoped>
.fc-browse-layout {
  display: grid;
  grid-template-columns: 230px minmax(0, 1fr);
  min-height: calc(100vh - 50px);
}

.fc-sidebar {
  display: flex;
  flex-direction: column;
  gap: 18px;
  padding: 18px 16px;
  background: #ffffff;
  border-right: 1px solid #e8e8e8;
}

.fc-side-group h3 {
  margin: 0 0 8px;
  font-size: 11.5px;
  font-weight: 800;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: #858585;
}

.fc-side-list {
  display: flex;
  flex-direction: column;
  gap: 2px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.fc-side-item {
  display: flex;
  width: 100%;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  border: none;
  border-radius: 3px;
  background: transparent;
  padding: 6px 8px;
  font-size: 13px;
  color: #606060;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-side-item:hover {
  background: #f4f4f4;
  color: #222222;
}

.fc-side-item.active {
  background: #fff0f0;
  color: #fa5c5c;
  font-weight: 700;
}

.fc-tag-btn {
  border: 1px solid #e2e2e2;
  border-radius: 3px;
  background: #f7f7f7;
  padding: 2px 7px;
  font-size: 11.5px;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-tag-btn:hover {
  border-color: #c9c9c9;
  color: #222222;
}

.fc-tag-btn.active {
  border-color: #f5c2c2;
  background: #fdecec;
  color: #fa5c5c;
  font-weight: 700;
}

.fc-browse-main {
  min-width: 0;
  padding: 20px 24px 48px;
}

.fc-browse-header {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 14px;
}

.fc-sort-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  margin-bottom: 18px;
  padding-bottom: 10px;
  border-bottom: 1px solid #dadada;
}

.fc-sort-tab {
  border: none;
  border-radius: 3px;
  background: transparent;
  padding: 5px 10px;
  font-size: 13px;
  font-weight: 700;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-sort-tab:hover {
  background: #eaeaea;
  color: #222222;
}

.fc-sort-tab.active {
  background: #222222;
  color: #ffffff;
}

.fc-work-grid {
  display: grid;
  grid-template-columns: repeat(4, minmax(0, 1fr));
  gap: 18px;
}

.fc-work-card {
  overflow: visible;
  text-decoration: none;
  transition: transform 0.12s ease, box-shadow 0.12s ease;
}

.fc-work-card:hover {
  transform: translateY(-2px);
  box-shadow: 0 6px 18px rgba(0, 0, 0, 0.08);
}

.fc-work-card-no-cover {
  border-top: 3px solid var(--card-accent, #fa5c5c);
}

.fc-excerpt-box {
  min-height: 118px;
  border-left: 3px solid var(--card-accent, #fa5c5c);
  border-radius: 0 3px 3px 0;
  background: #f7f8fa;
  padding: 10px 11px;
}

.fc-excerpt-text {
  margin: 0;
  font-size: 12.5px;
  line-height: 1.55;
  color: #3a3f47;
  overflow: hidden;
  display: -webkit-box;
  -webkit-line-clamp: 4;
  -webkit-box-orient: vertical;
}

.fc-excerpt-prompt {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, 'Liberation Mono', monospace;
  font-size: 11.8px;
  color: #334155;
}

.fc-cap-icon {
  display: inline-grid;
  width: 20px;
  height: 20px;
  place-items: center;
  border: 1px solid #dadada;
  border-radius: 3px;
  background: #ffffff;
  color: #222222;
  font-size: 11px;
  line-height: 1;
}

.fc-cap-play {
  border-color: #fecaca;
  background: #fff0f0;
  color: #fa5c5c;
}

.fc-cap-doc {
  border-color: #bfdbfe;
  background: #eff6ff;
  color: #2563eb;
}

.fc-cap-compare {
  border-color: #bbf7d0;
  background: #f0faf3;
  color: #16a34a;
}

.fc-cap-off {
  opacity: 0.25;
  filter: grayscale(1);
  border-color: #e0e0e0;
  background: #f5f5f5;
  color: #888888;
}

@media (max-width: 1260px) {
  .fc-work-grid {
    grid-template-columns: repeat(3, minmax(0, 1fr));
  }
}

@media (max-width: 900px) {
  .fc-browse-layout {
    grid-template-columns: 1fr;
  }

  .fc-sidebar {
    border-right: none;
    border-bottom: 1px solid #e8e8e8;
  }

  .fc-browse-main {
    padding: 18px 16px 40px;
  }
}

@media (max-width: 820px) {
  .fc-work-grid {
    grid-template-columns: repeat(2, minmax(0, 1fr));
  }
}

@media (max-width: 520px) {
  .fc-work-grid {
    grid-template-columns: 1fr;
  }
}
</style>
