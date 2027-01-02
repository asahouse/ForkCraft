<script setup lang="ts">
import { MODEL_BRANDS, findModelBrand, resolveModelBrand } from '~/utils/models'

interface ExploreProject {
  id: string
  slug: string
  title: string
  summary: string
  category: string
  tags?: string[]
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
  page?: number
  page_size?: number
  category_counts?: Record<string, number>
}

type SortKey = 'hot' | 'forks' | 'new'

interface CapabilitySlot {
  key: 'play' | 'doc' | 'compare'
  symbol: string
  on: boolean
  title: string
  onClass: string
}

const route = useRoute()
const router = useRouter()
const config = useRuntimeConfig()
const requestUrl = useRequestURL()

const VALID_CATEGORIES = new Set(['all', 'html_app', 'doc_report', 'image_gallery'])
const VALID_SORTS = new Set<SortKey>(['hot', 'forks', 'new'])

function queryStr(val: unknown): string {
  return typeof val === 'string' ? val.trim() : ''
}

function initialCategory(): 'all' | 'html_app' | 'doc_report' | 'image_gallery' {
  const raw = queryStr(route.query.category)
  return VALID_CATEGORIES.has(raw) ? (raw as 'all' | 'html_app' | 'doc_report' | 'image_gallery') : 'all'
}

function initialSort(): SortKey {
  const raw = queryStr(route.query.sort) as SortKey
  return VALID_SORTS.has(raw) ? raw : 'hot'
}

function initialPage(): number {
  const n = Number.parseInt(queryStr(route.query.page), 10)
  return Number.isFinite(n) && n >= 1 ? n : 1
}

const pageSize = 12
const currentPage = ref(initialPage())
const activeCategory = ref<'all' | 'html_app' | 'doc_report' | 'image_gallery'>(initialCategory())
const activeModel = ref(queryStr(route.query.model) || 'all')
const activeTag = ref(queryStr(route.query.tag))
const searchQuery = ref(queryStr(route.query.q))
const appliedQuery = ref(queryStr(route.query.q))
const sortBy = ref<SortKey>(initialSort())
let searchTimer: ReturnType<typeof setTimeout> | null = null
let syncingFromRoute = false

watch(
  () => route.query,
  (q) => {
    const nextCat = VALID_CATEGORIES.has(queryStr(q.category))
      ? (queryStr(q.category) as 'all' | 'html_app' | 'doc_report' | 'image_gallery')
      : 'all'
    const nextModel = queryStr(q.model) || 'all'
    const nextTag = queryStr(q.tag)
    const nextQ = queryStr(q.q)
    const nextSort = VALID_SORTS.has(queryStr(q.sort) as SortKey) ? (queryStr(q.sort) as SortKey) : 'hot'
    const parsedPage = Number.parseInt(queryStr(q.page), 10)
    const nextPage = Number.isFinite(parsedPage) && parsedPage >= 1 ? parsedPage : 1

    syncingFromRoute = true
    if (nextCat !== activeCategory.value) activeCategory.value = nextCat
    if (nextModel !== activeModel.value) activeModel.value = nextModel
    if (nextTag !== activeTag.value) activeTag.value = nextTag
    if (nextQ !== appliedQuery.value) {
      appliedQuery.value = nextQ
      searchQuery.value = nextQ
    }
    if (nextSort !== sortBy.value) sortBy.value = nextSort
    if (nextPage !== currentPage.value) currentPage.value = nextPage
    void nextTick(() => {
      syncingFromRoute = false
    })
  }
)

function syncFiltersToUrl() {
  if (!import.meta.client) return
  const nextQuery: Record<string, string> = {}
  if (activeCategory.value !== 'all') nextQuery.category = activeCategory.value
  if (activeModel.value !== 'all') nextQuery.model = activeModel.value
  if (activeTag.value) nextQuery.tag = activeTag.value
  if (appliedQuery.value) nextQuery.q = appliedQuery.value
  if (sortBy.value !== 'hot') nextQuery.sort = sortBy.value
  if (currentPage.value > 1) nextQuery.page = String(currentPage.value)

  const currentKeys = ['category', 'model', 'tag', 'q', 'sort', 'page']
  const changed = currentKeys.some((k) => queryStr(route.query[k]) !== (nextQuery[k] || ''))
  if (changed) {
    void router.replace({ query: nextQuery })
  }
}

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
  { label: '#单文件HTML', keyword: '单文件HTML' },
  { label: '#效率工具', keyword: '效率工具' },
  { label: '#商业研报', keyword: '商业研报' },
  { label: '#小游戏', keyword: '小游戏' },
  { label: '#开发工具', keyword: '开发工具' },
  { label: '#安全合规', keyword: '安全合规' },
  { label: '#出海增长', keyword: '出海增长' }
]

const categoryRailIcons: Record<string, string[]> = {
  all: ['M4 4h6v6H4z', 'M14 4h6v6h-6z', 'M4 14h6v6H4z', 'M14 14h6v6h-6z'],
  html_app: [
    'M5 3h14a2 2 0 0 1 2 2v14a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z',
    'M10 9l5 3-5 3z'
  ],
  doc_report: [
    'M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z',
    'M14 2v6h6',
    'M8 13h8',
    'M8 17h5'
  ],
  image_gallery: [
    'M3 5h18v14H3z',
    'M8.5 10a1.5 1.5 0 1 0 0-3 1.5 1.5 0 0 0 0 3z',
    'M21 15l-5-5L6 19'
  ]
}

const allModelsRailIcon = [
  'M12 3l9 5-9 5-9-5z',
  'M3 13l9 5 9-5',
  'M3 17l9 4 9-4'
]

const slidersIcon = [
  'M4 6h16',
  'M9 4v4',
  'M4 12h16',
  'M15 10v4',
  'M4 18h16',
  'M11 16v4'
]

const funnelIcon = ['M22 3H2l8 9.46V19l4 2v-8.54L22 3z']

const closeIcon = ['M6 6l12 12', 'M18 6L6 18']

const drawerOpen = ref(false)
const sidebarMode = ref<'auto' | 'expanded' | 'collapsed'>('auto')
const viewportStage = ref<'full' | 'rail' | 'hidden'>('full')
const showAllModels = ref(false)

const PRIMARY_MODEL_KEYS = new Set(['deepseek', 'qwen', 'doubao', 'kimi', 'zhipu', 'minimax', 'openai', 'claude'])
const featuredBrands = computed(() => MODEL_BRANDS.filter((b) => PRIMARY_MODEL_KEYS.has(b.key)))
const sidebarBrands = computed(() => (showAllModels.value ? MODEL_BRANDS : featuredBrands.value))

function updateViewportStage() {
  const screenWidth = window.screen?.availWidth || window.screen?.width || 1440
  const baseWidth = Math.min(screenWidth, 1440)
  const ratio = baseWidth > 0 ? window.innerWidth / baseWidth : 1
  const nextStage: 'full' | 'rail' | 'hidden' =
    window.innerWidth < 640 || ratio < 0.3
      ? 'hidden'
      : window.innerWidth < 1024 && ratio < 0.7
        ? 'rail'
        : 'full'
  if (nextStage !== viewportStage.value) {
    viewportStage.value = nextStage
    sidebarMode.value = 'auto'
    if (nextStage !== 'hidden') drawerOpen.value = false
  }
}

const effectiveSidebarState = computed<'full' | 'rail' | 'hidden'>(() => {
  if (viewportStage.value === 'hidden') return 'hidden'
  if (sidebarMode.value === 'expanded') return 'full'
  if (sidebarMode.value === 'collapsed') return 'rail'
  return viewportStage.value
})

function openDrawer() {
  drawerOpen.value = true
}

function expandRail() {
  sidebarMode.value = 'expanded'
}

function closeDrawer() {
  drawerOpen.value = false
}

function onDrawerKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && drawerOpen.value) closeDrawer()
}

onMounted(() => {
  updateViewportStage()
  window.addEventListener('resize', updateViewportStage)
  window.addEventListener('keydown', onDrawerKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('resize', updateViewportStage)
  window.removeEventListener('keydown', onDrawerKeydown)
  if (searchTimer) clearTimeout(searchTimer)
})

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
    tags: ['单文件HTML', '小游戏'],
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
    tags: ['商业研报', '出海增长'],
    author_name: '投研笔记',
    created_at: '2026-12-26T14:20:00Z'
  }
]

const MODEL_QUERY_ALIASES: Record<string, string> = {
  zhipu: 'glm',
  wenxin: 'ernie',
  stepfun: 'step-'
}

const activeModelQuery = computed(() => {
  if (activeModel.value === 'all') return ''
  return MODEL_QUERY_ALIASES[activeModel.value] || activeModel.value
})

function buildExploreUrl(): string {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/explore` : `${base}/v1/public/explore`
  const params = new URLSearchParams()
  params.set('page', String(currentPage.value))
  params.set('page_size', String(pageSize))
  params.set('sort', sortBy.value)
  if (activeCategory.value !== 'all') params.set('category', activeCategory.value)
  if (activeModelQuery.value) params.set('model', activeModelQuery.value)
  if (activeTag.value) params.set('tag', activeTag.value)
  if (appliedQuery.value) params.set('q', appliedQuery.value)
  return `${prefix}?${params.toString()}`
}

const {
  data: exploreRes,
  error: exploreError,
  pending: explorePending,
  refresh: refreshExplore
} = await useAsyncData<ApiEnvelope<ExplorePayload | ExploreProject[]>>(
  'public-explore',
  () => $fetch<ApiEnvelope<ExplorePayload | ExploreProject[]>>(buildExploreUrl(), { timeout: 3000 }),
  {
    watch: [currentPage, activeCategory, activeModelQuery, sortBy, activeTag, appliedQuery]
  }
)

const remotePayload = computed<ExplorePayload | null>(() => {
  const payload = exploreRes.value?.data
  if (!payload || Array.isArray(payload)) return null
  return payload
})

const remoteItems = computed<ExploreProject[]>(() => {
  const payload = exploreRes.value?.data
  if (!payload) return []
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload.items)) return payload.items
  return []
})

const usingFallback = computed(() => Boolean(exploreError.value) || !exploreRes.value?.data)
const sourceProjects = computed<ExploreProject[]>(() => (usingFallback.value ? fallbackProjects : remoteItems.value))

const categoryCounts = computed<Record<string, number>>(() => {
  if (!usingFallback.value) {
    const remote = remotePayload.value?.category_counts
    if (remote && typeof remote === 'object') {
      return {
        all: Number(remote.all) || 0,
        html_app: Number(remote.html_app) || 0,
        doc_report: Number(remote.doc_report) || 0,
        image_gallery: Number(remote.image_gallery) || 0
      }
    }
  }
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

const visibleCategories = computed(() =>
  categories.filter(
    (cat) => cat.key === 'all' || (categoryCounts.value[cat.key] || 0) > 0 || activeCategory.value === cat.key
  )
)

function itemMatchesModel(item: ExploreProject, brandKey: string): boolean {
  const names = [...(item.models || []), item.primary_model || ''].filter(Boolean)
  return names.some((name) => findModelBrand(name)?.key === brandKey)
}

function itemMatchesTag(item: ExploreProject, keyword: string): boolean {
  const term = keyword.toLowerCase()
  const haystack = [
    item.title,
    item.summary,
    item.excerpt || '',
    item.primary_model || '',
    ...(item.models || []),
    ...(item.tags || [])
  ]
    .join(' ')
    .toLowerCase()
  return haystack.includes(term)
}

const fallbackFilteredProjects = computed<ExploreProject[]>(() => {
  let list = fallbackProjects.filter((item) => {
    if (activeCategory.value !== 'all' && item.category !== activeCategory.value) return false
    if (activeModel.value !== 'all' && !itemMatchesModel(item, activeModel.value)) return false
    if (activeTag.value && !itemMatchesTag(item, activeTag.value)) return false
    if (appliedQuery.value && !itemMatchesTag(item, appliedQuery.value)) return false
    return true
  })

  if (sortBy.value === 'forks') {
    list = [...list].sort(
      (a, b) =>
        (b.fork_count || 0) - (a.fork_count || 0) ||
        new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime()
    )
  } else if (sortBy.value === 'new') {
    list = [...list].sort(
      (a, b) => new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime()
    )
  } else {
    list = [...list].sort(
      (a, b) =>
        (b.view_count || 0) - (a.view_count || 0) ||
        Number(Boolean(b.is_verified)) - Number(Boolean(a.is_verified)) ||
        new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime()
    )
  }
  return list
})

const totalItems = computed(() => {
  if (usingFallback.value) return fallbackFilteredProjects.value.length
  const payload = remotePayload.value
  if (payload && typeof payload.total === 'number') return payload.total
  return remoteItems.value.length
})

const totalPages = computed(() => Math.max(1, Math.ceil(totalItems.value / pageSize)))

const displayedProjects = computed<ExploreProject[]>(() => {
  if (usingFallback.value) {
    const start = (currentPage.value - 1) * pageSize
    return fallbackFilteredProjects.value.slice(start, start + pageSize)
  }
  return remoteItems.value
})

type PageItem = { key: string; page: number | null }

const pageItems = computed<PageItem[]>(() => {
  const total = totalPages.value
  const current = currentPage.value
  if (total <= 7) {
    return Array.from({ length: total }, (_, index) => ({ key: `page-${index + 1}`, page: index + 1 }))
  }
  const candidates = new Set<number>([1, total, current - 2, current - 1, current, current + 1, current + 2])
  const pages = [...candidates]
    .filter((page) => page >= 1 && page <= total)
    .sort((a, b) => a - b)
  const items: PageItem[] = []
  let previous = 0
  for (const page of pages) {
    if (page - previous > 1) {
      items.push({ key: `gap-${previous}-${page}`, page: null })
    }
    items.push({ key: `page-${page}`, page })
    previous = page
  }
  return items
})

watch([activeCategory, activeModel, sortBy, activeTag], () => {
  if (syncingFromRoute) return
  currentPage.value = 1
  syncFiltersToUrl()
})

watch(appliedQuery, () => {
  if (syncingFromRoute) return
  currentPage.value = 1
  syncFiltersToUrl()
})

watch(currentPage, () => {
  if (syncingFromRoute) return
  syncFiltersToUrl()
})

watch(totalPages, (pages) => {
  if (currentPage.value > pages) currentPage.value = pages
})

function goToPage(page: number) {
  const target = Math.min(Math.max(1, page), totalPages.value)
  if (target === currentPage.value) return
  currentPage.value = target
  if (import.meta.client) {
    window.scrollTo({ top: 0, behavior: 'smooth' })
  }
}

const hasActiveFilter = computed(
  () =>
    activeCategory.value !== 'all' ||
    activeModel.value !== 'all' ||
    activeTag.value !== '' ||
    searchQuery.value.trim() !== '' ||
    appliedQuery.value !== ''
)

function onSearchInput() {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    searchTimer = null
    appliedQuery.value = searchQuery.value.trim()
  }, 300)
}

function clearSearch() {
  if (searchTimer) clearTimeout(searchTimer)
  searchTimer = null
  searchQuery.value = ''
  appliedQuery.value = ''
}

const activeModelLabel = computed(() => {
  if (activeModel.value === 'all') return ''
  return MODEL_BRANDS.find((item) => item.key === activeModel.value)?.label || activeModel.value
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

function visibleTags(item: ExploreProject): string[] {
  return (item.tags || []).slice(0, 3)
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
  activeModel.value = activeModel.value === key ? 'all' : key
}

function selectTag(keyword: string) {
  activeTag.value = activeTag.value === keyword ? '' : keyword
}

function resetFilters() {
  activeCategory.value = 'all'
  activeModel.value = 'all'
  activeTag.value = ''
  clearSearch()
}

const ogImage = new URL('/covers/solar-system.svg', requestUrl.origin).toString()

useSeoMeta({
  title: '发现作品 — ForkCraft 复刻工坊',
  description:
    '浏览公开分享的 AI 对话作品、交互网页与研报，一键复刻并跨模型对比效果。',
  ogTitle: '发现作品 — ForkCraft 复刻工坊',
  ogDescription: '浏览公开分享的 AI 对话作品、交互网页与研报，一键复刻并跨模型对比。',
  ogImage,
  ogType: 'website',
  twitterCard: 'summary_large_image',
  twitterTitle: '发现作品 — ForkCraft 复刻工坊',
  twitterDescription: '浏览公开分享的 AI 对话作品、交互网页与研报。',
  robots: 'index,follow'
})
</script>

<template>
  <div class="fc-browse">
    <div
      class="fc-browse-layout"
      :class="{
        'stage-full': effectiveSidebarState === 'full',
        'stage-rail': effectiveSidebarState === 'rail',
        'stage-hidden': effectiveSidebarState === 'hidden'
      }"
    >
      <aside
        class="fc-sidebar fc-sidebar-full"
        aria-label="作品筛选"
      >
        <div class="fc-side-group">
          <div class="fc-side-group-head">
            <h3>作品类型</h3>
            <button
              type="button"
              class="fc-sidebar-collapse"
              title="收起为图标栏"
              aria-label="收起为图标栏"
              @click="sidebarMode = 'collapsed'"
            >
              « 收起
            </button>
          </div>
          <ul class="fc-side-list">
            <li v-for="cat in visibleCategories" :key="cat.key">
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
          <h3>模型</h3>
          <ul class="fc-side-list">
            <li>
              <button
                type="button"
                class="fc-side-item"
                :class="{ active: activeModel === 'all' }"
                @click="activeModel = 'all'"
              >
                <span>全部模型</span>
              </button>
            </li>
            <li v-for="brand in sidebarBrands" :key="brand.key">
              <button
                type="button"
                class="fc-side-item"
                :class="{ active: activeModel === brand.key }"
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
          <button
            v-if="MODEL_BRANDS.length > featuredBrands.length"
            type="button"
            class="mt-1.5 px-2 py-1 text-[11.5px] font-medium text-[#71717A] transition-colors hover:text-[#18181B]"
            @click="showAllModels = !showAllModels"
          >
            {{ showAllModels ? '收起更多模型' : `展开全部模型（${MODEL_BRANDS.length}）` }}
          </button>
        </div>

        <div class="fc-side-group">
          <h3>热门标签</h3>
          <div class="flex flex-wrap gap-1.5">
            <button
              v-for="tag in hotTags"
              :key="tag.keyword"
              type="button"
              class="fc-tag-btn"
              :class="{ active: activeTag === tag.keyword }"
              @click="selectTag(tag.keyword)"
            >
              {{ tag.label }}
            </button>
          </div>
        </div>
      </aside>

      <aside
        class="fc-side-rail"
        aria-label="作品筛选快捷栏"
      >
        <button
          type="button"
          class="fc-rail-btn fc-rail-expand"
          title="展开筛选面板"
          aria-label="展开筛选面板"
          :aria-expanded="sidebarMode === 'expanded' || drawerOpen"
          @click="expandRail"
        >
          <svg
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
            aria-hidden="true"
          >
            <path v-for="d in slidersIcon" :key="d" :d="d" />
          </svg>
        </button>

        <div class="fc-rail-divider" aria-hidden="true"></div>

        <ul class="fc-rail-list">
          <li v-for="cat in visibleCategories" :key="cat.key">
            <button
              type="button"
              class="fc-rail-btn"
              :class="{ active: activeCategory === cat.key }"
              :title="cat.label"
              :aria-label="cat.label"
              :aria-pressed="activeCategory === cat.key"
              @click="selectCategory(cat.key)"
            >
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path v-for="d in categoryRailIcons[cat.key]" :key="d" :d="d" />
              </svg>
            </button>
          </li>
        </ul>

        <div class="fc-rail-divider" aria-hidden="true"></div>

        <ul class="fc-rail-list">
          <li>
            <button
              type="button"
              class="fc-rail-btn"
              :class="{ active: activeModel === 'all' }"
              title="全部模型"
              aria-label="全部模型"
              :aria-pressed="activeModel === 'all'"
              @click="activeModel = 'all'"
            >
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path v-for="d in allModelsRailIcon" :key="d" :d="d" />
              </svg>
            </button>
          </li>
          <li v-for="brand in featuredBrands" :key="brand.key">
            <button
              type="button"
              class="fc-rail-btn"
              :class="{ active: activeModel === brand.key }"
              :title="brand.label"
              :aria-label="`模型筛选：${brand.label}`"
              :aria-pressed="activeModel === brand.key"
              @click="selectModel(brand.key)"
            >
              <img
                :src="resolveModelBrand(brand.label).iconUrl"
                alt=""
                width="18"
                height="18"
                class="fc-rail-model-icon h-[18px] w-[18px] object-contain"
                loading="lazy"
              />
            </button>
          </li>
        </ul>

      </aside>

      <div class="fc-browse-main">
        <div class="fc-browse-header">
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <h1 class="text-[22px] font-bold tracking-tight text-[#18181B]">发现作品</h1>
              <InfoHint text="浏览公开分享的 AI 对话作品，支持在线运行、查看对话过程与一键复刻对比。" />
              <span class="fc-num rounded-full bg-[#F2F1ED] px-2 py-0.5 text-[11px] font-semibold text-[#52525B]">
                {{ totalItems }} 个作品
              </span>
            </div>
            <p class="mt-1 text-xs leading-relaxed text-[#71717A]">
              在线运行 AI 交互网页与研报，一键复刻对话并跨模型对比成本与效果。
              <NuxtLink to="/studio/demo" class="ml-1 font-semibold text-[#E5484D] hover:underline">
                体验对比实验室 →
              </NuxtLink>
            </p>
            <div v-if="hasActiveFilter" class="mt-2 flex flex-wrap items-center gap-1.5 text-xs text-[#8A8A93]">
              <button
                v-if="activeCategory !== 'all'"
                type="button"
                class="fc-active-chip"
                :aria-label="`移除类型筛选：${categories.find((c) => c.key === activeCategory)?.label}`"
                @click="activeCategory = 'all'"
              >
                <span>{{ categories.find((c) => c.key === activeCategory)?.label }}</span>
                <span aria-hidden="true">×</span>
              </button>
              <button
                v-if="activeModelLabel"
                type="button"
                class="fc-active-chip"
                :aria-label="`移除模型筛选：${activeModelLabel}`"
                @click="activeModel = 'all'"
              >
                <span>模型：{{ activeModelLabel }}</span>
                <span aria-hidden="true">×</span>
              </button>
              <button
                v-if="activeTag"
                type="button"
                class="fc-active-chip"
                :aria-label="`移除标签筛选：${activeTag}`"
                @click="activeTag = ''"
              >
                <span>#{{ activeTag }}</span>
                <span aria-hidden="true">×</span>
              </button>
              <button
                v-if="appliedQuery"
                type="button"
                class="fc-active-chip"
                :aria-label="`移除关键词筛选：${appliedQuery}`"
                @click="clearSearch"
              >
                <span>关键词：{{ appliedQuery }}</span>
                <span aria-hidden="true">×</span>
              </button>
            </div>
          </div>
          <div v-if="hasActiveFilter" class="flex items-center gap-2">
            <button
              type="button"
              class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs"
              @click="resetFilters"
            >
              清空筛选
            </button>
          </div>
        </div>

        <div class="fc-sort-bar" role="tablist" aria-label="作品排序">
          <div class="fc-sort-tabs">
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
          <div class="fc-sort-tools">
            <div class="fc-search">
              <svg
                class="fc-search-icon"
                viewBox="0 0 20 20"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <circle cx="9" cy="9" r="5.5" />
                <path d="M13.5 13.5L17 17" />
              </svg>
              <input
                v-model="searchQuery"
                type="search"
                class="fc-search-input"
                placeholder="搜索作品、模型或标签…"
                aria-label="搜索作品关键词"
                enterkeyhint="search"
                @input="onSearchInput"
              />
              <button
                v-if="searchQuery"
                type="button"
                class="fc-search-clear"
                title="清空搜索"
                aria-label="清空搜索"
                @click="clearSearch"
              >
                ×
              </button>
            </div>
            <button
              type="button"
              class="fc-mobile-filter-btn"
              title="展开筛选"
              aria-label="展开筛选"
              :aria-expanded="drawerOpen"
              @click="openDrawer"
            >
              <svg
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <path v-for="d in funnelIcon" :key="d" :d="d" />
              </svg>
              <span class="fc-mobile-filter-label">筛选</span>
            </button>
          </div>
        </div>

        <div
          v-if="usingFallback"
          class="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[#F3DFA8] bg-[#FFFBEB] px-3.5 py-2.5 text-xs text-[#92400E]"
          role="status"
        >
          <span>作品列表暂时拉取失败，当前先展示精选示例作品。</span>
          <div class="flex items-center gap-2">
            <button type="button" class="fc-btn fc-btn-secondary fc-btn-sm" @click="refreshExplore()">
              重新加载
            </button>
            <NuxtLink to="/import" class="shrink-0 font-semibold text-[#E5484D] hover:underline">
              发布作品 →
            </NuxtLink>
          </div>
        </div>

        <div v-if="explorePending && !displayedProjects.length" class="fc-work-grid" aria-busy="true" aria-label="正在加载作品列表">
          <div
            v-for="n in 6"
            :key="n"
            class="fc-card animate-pulse overflow-hidden"
          >
            <div class="h-32 bg-[#EFECE6]"></div>
            <div class="space-y-2.5 p-4">
              <div class="h-4 w-3/4 rounded bg-[#ECEAE4]"></div>
              <div class="h-3 w-full rounded bg-[#F2F1ED]"></div>
              <div class="h-3 w-1/2 rounded bg-[#F2F1ED]"></div>
            </div>
          </div>
        </div>

        <template v-else-if="displayedProjects.length">
          <div class="fc-work-grid" :class="{ 'fc-grid-pending': explorePending }">
            <ProjectCard
              v-for="item in displayedProjects"
              :key="item.id || item.slug"
              :item="item"
            />
          </div>

          <nav class="fc-pagination" aria-label="作品分页">
            <button
              type="button"
              class="fc-page-btn fc-page-nav"
              :disabled="explorePending || currentPage <= 1"
              @click="goToPage(currentPage - 1)"
            >
              上一页
            </button>
            <div class="fc-page-numbers">
              <template v-for="item in pageItems" :key="item.key">
                <button
                  v-if="item.page !== null"
                  type="button"
                  class="fc-page-btn"
                  :class="{ active: item.page === currentPage }"
                  :aria-current="item.page === currentPage ? 'page' : undefined"
                  :aria-label="`第 ${item.page} 页`"
                  @click="goToPage(item.page)"
                >
                  {{ item.page }}
                </button>
                <span v-else class="fc-page-ellipsis" aria-hidden="true">…</span>
              </template>
            </div>
            <button
              type="button"
              class="fc-page-btn fc-page-nav"
              :disabled="explorePending || currentPage >= totalPages"
              @click="goToPage(currentPage + 1)"
            >
              下一页
            </button>
            <span class="fc-page-summary">第 {{ currentPage }} / {{ totalPages }} 页 · 共 {{ totalItems }} 个作品</span>
          </nav>
        </template>

        <div v-else class="fc-card flex flex-col items-center justify-center gap-3 px-6 py-12 text-center">
          <p class="text-sm font-semibold text-[#222222]">没有找到匹配的作品</p>
          <p class="text-xs text-[#858585]">换一个筛选条件，或清空筛选查看全部作品。</p>
          <button type="button" class="fc-btn fc-btn-secondary px-4 py-1.5 text-xs" @click="resetFilters">
            查看全部作品
          </button>
        </div>
      </div>
    </div>

    <button
      v-if="effectiveSidebarState === 'hidden' && !drawerOpen"
      type="button"
      class="fc-edge-handle"
      title="展开筛选侧栏"
      aria-label="展开筛选侧栏"
      @click="openDrawer"
    >
      <svg
        viewBox="0 0 24 24"
        fill="none"
        stroke="currentColor"
        stroke-width="2"
        stroke-linecap="round"
        stroke-linejoin="round"
        aria-hidden="true"
      >
        <path d="M9 6l6 6-6 6" />
      </svg>
      <span>筛选</span>
    </button>

    <div v-if="drawerOpen" class="fc-drawer-root" role="dialog" aria-modal="true" aria-label="作品筛选面板">
      <div class="fc-drawer-backdrop" @click="closeDrawer"></div>
      <aside class="fc-drawer-panel">
        <div class="fc-drawer-head">
          <div class="min-w-0">
            <p class="fc-drawer-title">筛选作品</p>
            <p class="fc-drawer-sub">共 {{ totalItems }} 个作品</p>
          </div>
          <button
            type="button"
            class="fc-drawer-close"
            title="关闭筛选"
            aria-label="关闭筛选"
            @click="closeDrawer"
          >
            <svg
              viewBox="0 0 24 24"
              fill="none"
              stroke="currentColor"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
            >
              <path v-for="d in closeIcon" :key="d" :d="d" />
            </svg>
          </button>
        </div>

        <div class="fc-drawer-body">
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
                  :class="{ active: activeModel === 'all' }"
                  @click="activeModel = 'all'"
                >
                  <span>全部模型</span>
                </button>
              </li>
              <li v-for="brand in MODEL_BRANDS" :key="brand.key">
                <button
                  type="button"
                  class="fc-side-item"
                  :class="{ active: activeModel === brand.key }"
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
                :class="{ active: activeTag === tag.keyword }"
                @click="selectTag(tag.keyword)"
              >
                {{ tag.label }}
              </button>
            </div>
          </div>
        </div>

        <div class="fc-drawer-foot">
          <button
            v-if="hasActiveFilter"
            type="button"
            class="fc-btn fc-btn-secondary flex-1 px-3 py-1.5 text-xs"
            @click="resetFilters"
          >
            重置筛选
          </button>
          <button type="button" class="fc-btn fc-btn-primary flex-1 px-3 py-1.5 text-xs" @click="closeDrawer">
            完成
          </button>
        </div>
      </aside>
    </div>
  </div>
</template>

<style scoped>
.fc-browse {
  display: flex;
  flex-direction: column;
  flex: 1;
  min-height: calc(100vh - 50px);
  overflow-x: hidden;
}

.fc-browse-layout {
  display: flex;
  flex: 1;
  align-items: stretch;
  width: 100%;
  max-width: 1280px;
  margin: 0 auto;
  min-width: 0;
}

.fc-sidebar {
  display: flex;
  flex-direction: column;
  align-self: stretch;
  gap: 18px;
  padding: 20px 14px 32px 24px;
  background: transparent;
  border-right: 1px solid rgba(24, 24, 27, 0.06);
}

.fc-sidebar-full {
  flex: 0 0 228px;
  width: 228px;
  min-width: 0;
}

.fc-side-rail {
  display: none;
  flex: 0 0 56px;
  width: 56px;
  min-width: 0;
  align-self: stretch;
  flex-direction: column;
  align-items: center;
  gap: 8px;
  padding: 14px 0;
  background: transparent;
  border-right: 1px solid rgba(24, 24, 27, 0.06);
  overflow-x: hidden;
  overflow-y: auto;
}

.fc-rail-btn {
  display: inline-flex;
  width: 36px;
  height: 36px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-rail-btn svg {
  display: block;
  width: 18px;
  height: 18px;
}

.fc-rail-model-icon {
  display: block;
  flex-shrink: 0;
}

.fc-sidebar-collapse {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  padding: 4px 8px;
  border: 1px solid rgba(24, 24, 27, 0.09);
  border-radius: 6px;
  background: #ffffff;
  color: #52525b;
  font-size: 11px;
  font-weight: 600;
  line-height: 1.2;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-sidebar-collapse:hover {
  background: #fff1f2;
  border-color: rgba(229, 72, 77, 0.35);
  color: #e5484d;
}

.fc-rail-btn:hover {
  background: #f2f1ed;
  color: #18181b;
}

.fc-rail-btn.active {
  background: #fff1f2;
  color: #e5484d;
}

.fc-rail-expand {
  border: 1px solid rgba(24, 24, 27, 0.09);
  background: #ffffff;
}

.fc-rail-list {
  display: flex;
  width: 100%;
  flex-direction: column;
  align-items: center;
  gap: 4px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.fc-rail-divider {
  width: 24px;
  height: 1px;
  flex-shrink: 0;
  background: #ececec;
}

.fc-side-group h3 {
  margin: 0 0 8px;
  font-size: 11.5px;
  font-weight: 800;
  letter-spacing: 0.04em;
  text-transform: uppercase;
  color: #858585;
}

.fc-side-group-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  margin-bottom: 8px;
}

.fc-side-group-head h3 {
  margin: 0;
}

.fc-edge-handle {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  gap: 4px;
  position: fixed;
  left: 0;
  top: 50%;
  transform: translateY(-50%);
  z-index: 35;
  padding: 10px 4px;
  border: 1px solid #dadada;
  border-left: none;
  border-radius: 0 6px 6px 0;
  background: #ffffff;
  color: #606060;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.1em;
  line-height: 1;
  writing-mode: vertical-rl;
  cursor: pointer;
  box-shadow: 1px 1px 4px rgba(0, 0, 0, 0.08);
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.fc-edge-handle svg {
  display: block;
  width: 12px;
  height: 12px;
  flex-shrink: 0;
}

.fc-edge-handle:hover {
  border-color: #fa5c5c;
  color: #fa5c5c;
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
  border-radius: 6px;
  background: transparent;
  padding: 6px 9px;
  font-size: 13px;
  color: #52525b;
  text-align: left;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-side-item:hover {
  background: #eceae4;
  color: #18181b;
}

.fc-side-item.active {
  background: #fff1f2;
  color: #be123c;
  font-weight: 600;
}

.fc-tag-btn {
  border: 1px solid rgba(24, 24, 27, 0.08);
  border-radius: 6px;
  background: #ffffff;
  padding: 3px 8px;
  font-size: 11.5px;
  color: #52525b;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-tag-btn:hover {
  border-color: rgba(24, 24, 27, 0.2);
  color: #18181b;
}

.fc-tag-btn.active {
  border-color: rgba(229, 72, 77, 0.35);
  background: #fff1f2;
  color: #be123c;
  font-weight: 600;
}

.fc-active-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  border: 1px solid rgba(229, 72, 77, 0.22);
  border-radius: 999px;
  background: #fff1f2;
  padding: 1px 8px;
  font-size: 11px;
  font-weight: 600;
  color: #be123c;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease;
}

.fc-active-chip:hover {
  border-color: rgba(229, 72, 77, 0.45);
  background: #ffe4e6;
}

.fc-browse-main {
  flex: 1;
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
  justify-content: space-between;
  gap: 10px 12px;
  margin-bottom: 18px;
  padding-bottom: 12px;
  border-bottom: 1px solid rgba(24, 24, 27, 0.08);
}

.fc-sort-tabs {
  display: inline-flex;
  align-items: center;
  gap: 4px;
}

.fc-sort-tools {
  display: flex;
  align-items: center;
  gap: 8px;
  margin-left: auto;
  min-width: 0;
}

.fc-sort-tab {
  border: none;
  border-radius: 6px;
  background: transparent;
  padding: 6px 11px;
  font-size: 13px;
  font-weight: 600;
  color: #52525b;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-sort-tab:hover {
  background: #eceae4;
  color: #18181b;
}

.fc-sort-tab.active {
  background: #18181b;
  color: #ffffff;
}

.fc-search {
  position: relative;
  display: flex;
  align-items: center;
  min-width: 0;
  width: 230px;
}

.fc-search-icon {
  position: absolute;
  left: 9px;
  width: 14px;
  height: 14px;
  color: #8a8a93;
  pointer-events: none;
}

.fc-search-input {
  width: 100%;
  min-width: 0;
  height: 34px;
  padding: 0 28px 0 30px;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: #ffffff;
  font-size: 13px;
  color: #18181b;
  outline: none;
  transition: border-color 0.15s ease, box-shadow 0.15s ease;
}

.fc-search-input::placeholder {
  color: #a1a1aa;
}

.fc-search-input:focus {
  border-color: var(--brand);
  box-shadow: 0 0 0 3px rgba(229, 72, 77, 0.12);
}

.fc-search-input::-webkit-search-cancel-button,
.fc-search-input::-webkit-search-decoration {
  -webkit-appearance: none;
  appearance: none;
}

.fc-search-clear {
  position: absolute;
  right: 5px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 4px;
  background: transparent;
  color: #8a8a93;
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-search-clear:hover {
  background: #f2f1ed;
  color: #18181b;
}

.fc-mobile-filter-btn {
  display: none;
  height: 34px;
  align-items: center;
  justify-content: center;
  gap: 5px;
  padding: 0 11px;
  flex-shrink: 0;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: #ffffff;
  color: #18181b;
  font-size: 12.5px;
  font-weight: 600;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.fc-mobile-filter-btn svg {
  display: block;
  width: 14px;
  height: 14px;
}

.fc-mobile-filter-btn:hover {
  border-color: #c7c4bc;
  background: #faf9f6;
}

.fc-work-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(248px, 1fr));
  gap: 18px;
  min-width: 0;
}

.fc-work-grid > * {
  min-width: 0;
}

.fc-grid-pending {
  opacity: 0.55;
  pointer-events: none;
  transition: opacity 0.15s ease;
}

.fc-pagination {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 8px 10px;
  min-width: 0;
  margin-top: 28px;
  padding-top: 18px;
  border-top: 1px solid rgba(24, 24, 27, 0.07);
}

.fc-page-numbers {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: center;
  gap: 4px;
  min-width: 0;
}

.fc-page-btn {
  display: inline-flex;
  min-width: 32px;
  height: 32px;
  align-items: center;
  justify-content: center;
  padding: 0 10px;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: #ffffff;
  color: #52525b;
  font-size: 12.5px;
  font-weight: 600;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-page-btn:hover:not(:disabled) {
  border-color: rgba(229, 72, 77, 0.45);
  background: #fff1f2;
  color: #be123c;
}

.fc-page-btn.active {
  border-color: #18181b;
  background: #18181b;
  color: #ffffff;
}

.fc-page-btn:disabled {
  opacity: 0.4;
  cursor: not-allowed;
}

.fc-page-nav {
  min-width: 60px;
  padding: 0 12px;
}

.fc-page-ellipsis {
  display: inline-flex;
  width: 20px;
  align-items: center;
  justify-content: center;
  color: #8a8a93;
  font-size: 12px;
}

.fc-page-summary {
  flex-basis: 100%;
  text-align: center;
  font-size: 12px;
  color: #8a8a93;
}

.fc-drawer-root {
  position: fixed;
  inset: 0;
  z-index: 120;
  display: flex;
}

.fc-drawer-backdrop {
  position: absolute;
  inset: 0;
  background: rgba(20, 20, 20, 0.45);
}

.fc-drawer-panel {
  position: relative;
  display: flex;
  flex-direction: column;
  width: min(300px, 86vw);
  height: 100%;
  background: #ffffff;
  border-right: 1px solid #e8e8e8;
  box-shadow: 0 12px 40px rgba(0, 0, 0, 0.18);
  animation: fc-drawer-in 0.18s ease-out;
}

@keyframes fc-drawer-in {
  from {
    opacity: 0.6;
    transform: translateX(-16px);
  }
  to {
    opacity: 1;
    transform: none;
  }
}

.fc-drawer-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 10px;
  padding: 14px 16px;
  border-bottom: 1px solid #e8e8e8;
}

.fc-drawer-title {
  margin: 0;
  font-size: 14px;
  font-weight: 800;
  color: #222222;
}

.fc-drawer-sub {
  margin: 2px 0 0;
  font-size: 11.5px;
  color: #858585;
}

.fc-drawer-close {
  display: inline-flex;
  width: 30px;
  height: 30px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border: 1px solid #e2e2e2;
  border-radius: 3px;
  background: #ffffff;
  color: #606060;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-drawer-close svg {
  display: block;
  width: 16px;
  height: 16px;
}

.fc-drawer-close:hover {
  background: #f4f4f4;
  color: #222222;
}

.fc-drawer-body {
  display: flex;
  flex: 1;
  min-height: 0;
  flex-direction: column;
  gap: 18px;
  overflow-y: auto;
  overscroll-behavior: contain;
  padding: 16px;
}

.fc-drawer-foot {
  display: flex;
  gap: 8px;
  padding: 12px 16px;
  border-top: 1px solid #e8e8e8;
  background: #ffffff;
}

.fc-browse-layout.stage-full .fc-sidebar-full {
  display: flex;
}

.fc-browse-layout.stage-full .fc-side-rail,
.fc-browse-layout.stage-rail .fc-sidebar-full,
.fc-browse-layout.stage-hidden .fc-sidebar-full,
.fc-browse-layout.stage-hidden .fc-side-rail {
  display: none;
}

.fc-browse-layout.stage-rail .fc-side-rail {
  display: flex;
}

.fc-browse-layout.stage-hidden .fc-mobile-filter-btn {
  display: inline-flex;
}

@media (max-width: 899.98px) {
  .fc-browse-main {
    padding: 16px 16px 40px;
  }
}

@media (max-width: 639.98px) {
  .fc-browse-layout .fc-sidebar-full,
  .fc-browse-layout .fc-side-rail {
    display: none;
  }

  .fc-browse-layout .fc-mobile-filter-btn {
    display: inline-flex;
  }

  .fc-browse-main {
    padding: 14px 16px 36px;
  }

  .fc-edge-handle {
    display: none;
  }

  .fc-sort-tools {
    width: 100%;
    margin-left: 0;
  }

  .fc-search {
    flex: 1 1 auto;
    width: auto;
  }
}

@media (max-width: 540px) {
  .fc-work-grid {
    grid-template-columns: 1fr;
  }

  .fc-pagination {
    gap: 8px;
  }

  .fc-page-btn {
    min-width: 30px;
    height: 30px;
    padding: 0 8px;
    font-size: 12px;
  }

  .fc-page-nav {
    padding: 0 10px;
  }
}
</style>
