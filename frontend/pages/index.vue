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

const config = useRuntimeConfig()
const requestUrl = useRequestURL()

const pageSize = 12
const currentPage = ref(1)
const activeCategory = ref<'all' | 'html_app' | 'doc_report' | 'image_gallery'>('all')
const activeModel = ref('all')
const activeTag = ref('')
const searchQuery = ref('')
const appliedQuery = ref('')
const sortBy = ref<SortKey>('hot')
let searchTimer: ReturnType<typeof setTimeout> | null = null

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

function updateViewportStage() {
  const baseWidth = window.screen?.availWidth || window.screen?.width || 1440
  const ratio = baseWidth > 0 ? window.innerWidth / baseWidth : 1
  const nextStage: 'full' | 'rail' | 'hidden' = ratio < 0.3 ? 'hidden' : ratio < 0.7 ? 'rail' : 'full'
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

const MODEL_QUERY_ALIASES: Record<string, string> = {
  zhipu: 'glm',
  wenxin: 'ernie',
  stepfun: 'step-'
}

const activeModelQuery = computed(() => {
  if (activeModel.value === 'all') return ''
  return MODEL_QUERY_ALIASES[activeModel.value] || activeModel.value
})

const exploreUrl = computed(() => {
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
})

const {
  data: exploreRes,
  error: exploreError,
  pending: explorePending
} = await useFetch<ApiEnvelope<ExplorePayload | ExploreProject[]>>(exploreUrl, {
  key: 'public-explore',
  watch: [exploreUrl],
  timeout: 3000,
  lazy: false,
  retry: 0
})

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
  currentPage.value = 1
})

watch(appliedQuery, () => {
  currentPage.value = 1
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
          <li v-for="cat in categories" :key="cat.key">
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
          <li v-for="brand in MODEL_BRANDS" :key="brand.key">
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

      <main class="fc-browse-main">
        <div class="fc-browse-header">
          <div class="min-w-0">
            <h1 class="text-[22px] font-black tracking-tight text-[#222222]">发现可运行、可分叉的 AI 作品</h1>
            <p class="mt-1 text-xs text-[#858585]">
              共 {{ totalItems }} 个作品
              <template v-if="activeModelLabel"> · 模型：{{ activeModelLabel }}</template>
              <template v-if="activeTag"> · 标签：{{ activeTag }}</template>
              <template v-if="appliedQuery"> · 搜索：{{ appliedQuery }}</template>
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
          <div class="fc-search">
            <input
              v-model="searchQuery"
              type="search"
              class="fc-search-input"
              placeholder="搜索作品关键词..."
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

        <template v-if="displayedProjects.length">
          <div class="fc-work-grid" :class="{ 'fc-grid-pending': explorePending }">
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

                <div class="flex min-h-[18px] flex-wrap items-center gap-1">
                  <span
                    v-for="tag in visibleTags(item)"
                    :key="tag"
                    class="inline-flex items-center rounded-[3px] bg-[#F4F4F4] px-1.5 py-0.5 text-[10px] font-semibold leading-none text-[#606060]"
                  >
                    #{{ tag }}
                  </span>
                </div>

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

                <div class="flex min-h-[18px] flex-wrap items-center gap-1">
                  <span
                    v-for="tag in visibleTags(item)"
                    :key="tag"
                    class="inline-flex items-center rounded-[3px] bg-[#F4F4F4] px-1.5 py-0.5 text-[10px] font-semibold leading-none text-[#606060]"
                  >
                    #{{ tag }}
                  </span>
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
      </main>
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
  min-width: 0;
}

.fc-sidebar {
  display: flex;
  flex-direction: column;
  align-self: stretch;
  gap: 18px;
  padding: 18px 14px;
  background: #ffffff;
  border-right: 1px solid #e8e8e8;
}

.fc-sidebar-full {
  flex: 0 0 220px;
  width: 220px;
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
  padding: 12px 0;
  background: #ffffff;
  border-right: 1px solid #e8e8e8;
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
  border: 1px solid #e2e2e2;
  border-radius: 4px;
  background: #f7f7f7;
  color: #606060;
  font-size: 11.5px;
  font-weight: 700;
  line-height: 1.2;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-sidebar-collapse:hover {
  background: #fff0f0;
  border-color: #fa5c5c;
  color: #fa5c5c;
}

.fc-rail-btn:hover {
  background: #f4f4f4;
  color: #222222;
}

.fc-rail-btn.active {
  background: #fff0f0;
  color: #fa5c5c;
}

.fc-rail-expand {
  border: 1px solid #e2e2e2;
  background: #f7f7f7;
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

.fc-search {
  position: relative;
  display: flex;
  align-items: center;
  margin-left: auto;
  min-width: 0;
  width: 100%;
  max-width: 220px;
}

.fc-search-input {
  width: 100%;
  min-width: 0;
  height: 30px;
  padding: 0 26px 0 10px;
  border: 1px solid #dadada;
  border-radius: 3px;
  background: #ffffff;
  font-size: 13px;
  color: #222222;
  outline: none;
  transition: border-color 0.15s ease;
}

.fc-search-input::placeholder {
  color: #9a9a9a;
}

.fc-search-input:focus {
  border-color: #222222;
}

.fc-search-input::-webkit-search-cancel-button,
.fc-search-input::-webkit-search-decoration {
  -webkit-appearance: none;
  appearance: none;
}

.fc-search-clear {
  position: absolute;
  right: 4px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 22px;
  height: 22px;
  border: none;
  border-radius: 3px;
  background: transparent;
  color: #858585;
  font-size: 16px;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease;
}

.fc-search-clear:hover {
  background: #eaeaea;
  color: #222222;
}

.fc-mobile-filter-btn {
  display: none;
  width: 32px;
  height: 30px;
  align-items: center;
  justify-content: center;
  margin-left: auto;
  flex-shrink: 0;
  border: 1px solid #dadada;
  border-radius: 3px;
  background: #ffffff;
  color: #222222;
  cursor: pointer;
  transition: background-color 0.15s ease, border-color 0.15s ease, color 0.15s ease;
}

.fc-mobile-filter-btn svg {
  display: block;
  width: 16px;
  height: 16px;
}

.fc-mobile-filter-btn:hover {
  border-color: #bcbcbc;
  background: #fafafa;
}

.fc-work-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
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
  margin-top: 24px;
  padding-top: 16px;
  border-top: 1px solid #e8e8e8;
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
  border: 1px solid #dadada;
  border-radius: 3px;
  background: #ffffff;
  color: #444444;
  font-size: 12.5px;
  font-weight: 700;
  line-height: 1;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-page-btn:hover:not(:disabled) {
  border-color: #fa5c5c;
  background: #fff5f5;
  color: #fa5c5c;
}

.fc-page-btn.active {
  border-color: #fa5c5c;
  background: #fa5c5c;
  color: #ffffff;
}

.fc-page-btn:disabled {
  opacity: 0.45;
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
  color: #858585;
  font-size: 12px;
}

.fc-page-summary {
  flex-basis: 100%;
  text-align: center;
  font-size: 12px;
  color: #858585;
}

.fc-work-card {
  min-width: 0;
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
  .fc-browse-main {
    padding: 14px 12px 36px;
  }
}

@media (max-width: 540px) {
  .fc-search {
    max-width: 100%;
  }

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
