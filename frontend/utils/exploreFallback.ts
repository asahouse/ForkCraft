// 模块职责：发现页（/）的筛选常量、「后端不可用时的精选示例作品」兜底数据，
//   以及兜底数据的本地筛选 / 排序纯函数（与远端接口的筛选语义保持一致）。
// 渲染模式：SSR / SPA 通用（纯常量 + 纯函数，无浏览器 / Node 专属 API）。
// 关键数据流：index.vue 优先展示 /v1/public/explore 的远端结果；请求失败或返回空时
//   回落到 EXPLORE_FALLBACK_PROJECTS，并用 filterAndSortExploreProjects 在前端
//   本地完成同样的筛选 / 排序逻辑（分页由页面切片完成）。
// 安全边界：兜底数据均为虚构示例（无真实用户信息），封面走本站静态资源，不含外联脚本。

import { findModelBrand } from './models'

// 发现页作品卡片的数据契约（远端返回与本地兜底共用同一结构）。
export interface ExploreProject {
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
  author_id?: string
  created_at?: string
}

export type SortKey = 'hot' | 'forks' | 'new'

export type ExploreCategoryKey = 'all' | 'html_app' | 'doc_report' | 'image_gallery'

export const EXPLORE_CATEGORIES: { key: ExploreCategoryKey; label: string }[] = [
  { key: 'all', label: '全部作品' },
  { key: 'html_app', label: '可运行网页 & 小游戏' },
  { key: 'doc_report', label: '商业研报 & 图文' },
  { key: 'image_gallery', label: '图文对比画廊' }
]

export const EXPLORE_SORT_OPTIONS: { key: SortKey; label: string }[] = [
  { key: 'hot', label: '热门' },
  { key: 'forks', label: '最多 Fork' },
  { key: 'new', label: '最新发布' }
]

export const EXPLORE_HOT_TAGS: { label: string; keyword: string }[] = [
  { label: '#单文件HTML', keyword: '单文件HTML' },
  { label: '#效率工具', keyword: '效率工具' },
  { label: '#商业研报', keyword: '商业研报' },
  { label: '#小游戏', keyword: '小游戏' },
  { label: '#开发工具', keyword: '开发工具' },
  { label: '#安全合规', keyword: '安全合规' },
  { label: '#出海增长', keyword: '出海增长' }
]

// 侧栏默认只展示的主流模型品牌 key；其余品牌收进「展开全部模型」。
export const PRIMARY_MODEL_KEYS = new Set(['deepseek', 'qwen', 'doubao', 'kimi', 'zhipu', 'minimax', 'openai', 'claude'])

// 品牌 key → 后端搜索词映射：侧栏用品牌 key，后端 model 参数按模型名前缀匹配，
// 两者不一致的品牌（如智谱 key=zhipu 但模型名以 glm 开头）在这里换算。
export const MODEL_QUERY_ALIASES: Record<string, string> = {
  zhipu: 'glm',
  wenxin: 'ernie',
  stepfun: 'step-'
}

// 后端不可用时的精选示例：与 /p/[slug] 的 buildDemoProject 兜底 slug 一一对应，
// 保证访客从发现页点进详情页仍能完整浏览。
export const EXPLORE_FALLBACK_PROJECTS: ExploreProject[] = [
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
// ==================== 兜底数据的本地筛选 / 排序（与远端语义对齐） ====================
export interface ExploreFilterState {
  category: ExploreCategoryKey
  model: string
  tag: string
  query: string
  sort: SortKey
}

function itemMatchesModel(item: ExploreProject, brandKey: string): boolean {
  const names = [...(item.models || []), item.primary_model || ''].filter(Boolean)
  return names.some((name) => findModelBrand(name)?.key === brandKey)
}

function itemMatchesKeyword(item: ExploreProject, keyword: string): boolean {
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

// 排序 tie-breaker 统一回落到 created_at 倒序，保证结果确定；
// hot 额外把「已实测」作品排在同浏览量作品之前，与远端 ORDER BY 口径一致。
export function filterAndSortExploreProjects(
  projects: ExploreProject[],
  filters: ExploreFilterState
): ExploreProject[] {
  const list = projects.filter((item) => {
    if (filters.category !== 'all' && item.category !== filters.category) return false
    if (filters.model !== 'all' && !itemMatchesModel(item, filters.model)) return false
    if (filters.tag && !itemMatchesKeyword(item, filters.tag)) return false
    if (filters.query && !itemMatchesKeyword(item, filters.query)) return false
    return true
  })

  const byCreatedDesc = (a: ExploreProject, b: ExploreProject) =>
    new Date(b.created_at || 0).getTime() - new Date(a.created_at || 0).getTime()

  if (filters.sort === 'forks') {
    return [...list].sort((a, b) => (b.fork_count || 0) - (a.fork_count || 0) || byCreatedDesc(a, b))
  }
  if (filters.sort === 'new') {
    return [...list].sort(byCreatedDesc)
  }
  return [...list].sort(
    (a, b) =>
      (b.view_count || 0) - (a.view_count || 0) ||
      Number(Boolean(b.is_verified)) - Number(Boolean(a.is_verified)) ||
      byCreatedDesc(a, b)
  )
}
