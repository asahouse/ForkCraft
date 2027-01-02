<script setup lang="ts">
// 模块职责：发现页（/）—— 公开作品瀑布流，支持类型 / 模型 / 标签 / 关键词筛选与分页。
// 渲染模式：SSR（routeRules 对 / 开启 ssr:true，首屏列表由服务端 useAsyncData 预取）。
// 关键数据流 / 状态机：筛选状态 ⇄ URL query 双向同步（详见第 2 节）；
//   useAsyncData 监听筛选 ref 自动重新请求；后端失败时切换 EXPLORE_FALLBACK_PROJECTS
//   本地兜底并在前端复刻同一套筛选 / 排序 / 分页语义；
//   筛选侧栏三种形态（完整/图标栏/抽屉）统一交给 ExploreFilterSidebar 组件渲染。
// 安全边界：只读公开数据，无任何写操作；卡片渲染统一交给 ProjectCard（纯文本插值）。
import { MODEL_BRANDS } from '~/utils/models'
import {
  EXPLORE_CATEGORIES,
  EXPLORE_FALLBACK_PROJECTS,
  EXPLORE_SORT_OPTIONS,
  MODEL_QUERY_ALIASES,
  filterAndSortExploreProjects,
  type ExploreCategoryKey,
  type ExploreProject,
  type SortKey
} from '~/utils/exploreFallback'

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

// ==================== 1. 筛选状态初始化（从 URL query 恢复） ====================
const route = useRoute()
const router = useRouter()
const config = useRuntimeConfig()
const requestUrl = useRequestURL()

const VALID_CATEGORIES = new Set(['all', 'html_app', 'doc_report', 'image_gallery'])
const VALID_SORTS = new Set<SortKey>(['hot', 'forks', 'new'])

function queryStr(val: unknown): string {
  return typeof val === 'string' ? val.trim() : ''
}

function initialCategory(): ExploreCategoryKey {
  const raw = queryStr(route.query.category)
  return VALID_CATEGORIES.has(raw) ? (raw as ExploreCategoryKey) : 'all'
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
const activeCategory = ref<ExploreCategoryKey>(initialCategory())
const activeModel = ref(queryStr(route.query.model) || 'all')
const activeTag = ref(queryStr(route.query.tag))
const searchQuery = ref(queryStr(route.query.q))
const appliedQuery = ref(queryStr(route.query.q))
const sortBy = ref<SortKey>(initialSort())
let searchTimer: ReturnType<typeof setTimeout> | null = null
// syncingFromRoute：URL → 状态 的回填期间置 true，让「状态 → URL」的 watcher 跳过，
// 否则浏览器前进/后退会触发一轮多余的路由跳转甚至互相覆盖（双向同步防回环）。
let syncingFromRoute = false

// ==================== 2. 筛选与 URL 双向同步 ====================
watch(
  () => route.query,
  (q) => {
    const nextCat = VALID_CATEGORIES.has(queryStr(q.category))
      ? (queryStr(q.category) as ExploreCategoryKey)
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

// 离散的筛选 / 排序 / 翻页用 push（浏览器后退可逐步撤销）；
// 只有防抖搜索用 replace，避免连续输入产生一串无意义的历史记录。
function syncFiltersToUrl(mode: 'push' | 'replace' = 'push') {
  if (!import.meta.client) return
  // 只写入非默认值，保持 URL 干净且可分享。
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
    if (mode === 'push') void router.push({ query: nextQuery })
    else void router.replace({ query: nextQuery })
  }
}

// ==================== 3. 侧栏形态联动（形态状态机在 ExploreFilterSidebar 内部） ====================
const drawerOpen = ref(false)
const sidebarState = ref<'full' | 'rail' | 'hidden'>('full')

const funnelIcon = ['M22 3H2l8 9.46V19l4 2v-8.54L22 3z']

onBeforeUnmount(() => {
  if (searchTimer) clearTimeout(searchTimer)
})

// ==================== 4. 数据获取（SSR 预取 + 筛选联动刷新） ====================
const activeModelQuery = computed(() => {
  if (activeModel.value === 'all') return ''
  return MODEL_QUERY_ALIASES[activeModel.value] || activeModel.value
})

// SSR 与浏览器端的 API 前缀不同：服务端走 internalApiBase（容器内直连 go-api:8080，
// 不经 Nginx），因此必须自带 /api 前缀——Go 的路由本身就注册在 /api/v1/... 下；
// 浏览器端 apiBase 已含 /api（由 Nginx 反代到 Go），勿重复拼接。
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

// 用 useAsyncData + 固定 key 而非 useFetch：useFetch 以请求 URL 为缓存 key，
// 筛选参数变化会生成新 key，SSR/CSR 两端 URL 序列化差异易引发重复请求或 hydration 不一致；
// 固定 key + watch 筛选 ref 可保证两端共享同一份 payload。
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
const sourceProjects = computed<ExploreProject[]>(() => (usingFallback.value ? EXPLORE_FALLBACK_PROJECTS : remoteItems.value))

// ==================== 5. 兜底数据的本地筛选 / 排序 / 分页 ====================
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
  EXPLORE_CATEGORIES.filter(
    (cat) => cat.key === 'all' || (categoryCounts.value[cat.key] || 0) > 0 || activeCategory.value === cat.key
  )
)

// 兜底数据的筛选 / 排序语义集中在 utils/exploreFallback.ts 的纯函数中，页面只做分页切片。
const fallbackFilteredProjects = computed<ExploreProject[]>(() =>
  filterAndSortExploreProjects(EXPLORE_FALLBACK_PROJECTS, {
    category: activeCategory.value,
    model: activeModel.value,
    tag: activeTag.value,
    query: appliedQuery.value,
    sort: sortBy.value
  })
)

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
  syncFiltersToUrl('push')
})

watch(appliedQuery, () => {
  if (syncingFromRoute) return
  currentPage.value = 1
  syncFiltersToUrl('replace')
})

watch(currentPage, () => {
  if (syncingFromRoute) return
  syncFiltersToUrl('push')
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

// ==================== 6. 筛选交互操作 ====================
function selectCategory(key: ExploreCategoryKey) {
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

// ==================== 7. SEO 元信息 ====================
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
      :class="{ 'stage-hidden': sidebarState === 'hidden' }"
    >
      <ExploreFilterSidebar
        v-model:drawer-open="drawerOpen"
        :categories="visibleCategories"
        :category-counts="categoryCounts"
        :active-category="activeCategory"
        :active-model="activeModel"
        :active-tag="activeTag"
        :total-items="totalItems"
        :has-active-filter="hasActiveFilter"
        @select-category="selectCategory"
        @select-model="selectModel"
        @select-tag="selectTag"
        @reset-filters="resetFilters"
        @update:state="sidebarState = $event"
      />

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
                :aria-label="`移除类型筛选：${EXPLORE_CATEGORIES.find((c) => c.key === activeCategory)?.label}`"
                @click="activeCategory = 'all'"
              >
                <span>{{ EXPLORE_CATEGORIES.find((c) => c.key === activeCategory)?.label }}</span>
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

        <div class="fc-sort-bar">
          <div class="fc-sort-tabs" role="tablist" aria-label="作品排序">
            <button
              v-for="option in EXPLORE_SORT_OPTIONS"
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
              @click="drawerOpen = true"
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

.fc-browse-layout.stage-hidden .fc-mobile-filter-btn {
  display: inline-flex;
}

@media (max-width: 899.98px) {
  .fc-browse-main {
    padding: 16px 16px 40px;
  }
}

@media (max-width: 639.98px) {
  .fc-browse-layout .fc-mobile-filter-btn {
    display: inline-flex;
  }

  .fc-browse-main {
    padding: 14px 16px 36px;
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