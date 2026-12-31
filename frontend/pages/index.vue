<script setup lang="ts">
interface ExploreProject {
  id: string
  slug: string
  title: string
  summary: string
  category: 'html_app' | 'doc_report' | 'image_gallery'
  is_verified: boolean
  view_count: number
  fork_count: number
  models?: string[]
  cost_saving_pct?: number
  est_cost_cny?: number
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

const config = useRuntimeConfig()
const activeCategory = ref<'all' | 'html_app' | 'doc_report' | 'image_gallery'>('all')

// 架构铁律：SSR 阶段直连内网 go-api:8080；浏览器端走同域 /api 由 Nginx 直转 Go API
const exploreUrl = computed(() => {
  const base = import.meta.server ? config.internalApiBase : config.public.apiBase
  const prefix = import.meta.server ? `${base}/api/v1/public/explore` : `${base}/v1/public/explore`
  const params = new URLSearchParams()
  if (activeCategory.value !== 'all') {
    params.set('category', activeCategory.value)
  }
  const qs = params.toString()
  return qs ? `${prefix}?${qs}` : prefix
})

const { data: exploreRes, error: exploreError } = await useFetch<ApiEnvelope<ExplorePayload | ExploreProject[]>>(
  exploreUrl,
  {
    key: 'public-explore',
    timeout: 3000,
    lazy: false
  }
)

// 优雅 Fallback：后端空库或暂不可达时展示标杆中文示例卡片，确保 SSR HTML 内容完整可读
const fallbackProjects: ExploreProject[] = [
  {
    id: 'demo-solar-system',
    slug: 'solar-system-3d',
    title: '3D 交互太阳系网页（10 轮压缩为 1 轮直出）',
    summary: '将多轮昂贵旗舰模型调出的 Three.js 太阳系轨迹动画压缩为单条 One-Shot 提示词，使用国产开源模型 1 轮复现，成本直降 96%。',
    category: 'html_app',
    is_verified: true,
    view_count: 1840,
    fork_count: 126,
    models: ['DeepSeek-V3', 'Qwen-Max'],
    cost_saving_pct: 96,
    est_cost_cny: 0.015
  },
  {
    id: 'demo-bi-dashboard',
    slug: 'ecommerce-bi-dashboard',
    title: '电商大促实时数据可视化大屏同题打擂',
    summary: '同一份商业看板提示词并发实测 DeepSeek、通义千问与豆包，对比响应式排版、ECharts 图表交互与单次 Token 成本。',
    category: 'html_app',
    is_verified: true,
    view_count: 1295,
    fork_count: 84,
    models: ['DeepSeek-V3', 'Qwen-Max', 'Doubao-1.5-Pro'],
    cost_saving_pct: 82,
    est_cost_cny: 0.031
  },
  {
    id: 'demo-ai-industry-report',
    slug: 'ai-agent-market-report',
    title: '2026 国内 AI Agent 行业研报精排对比',
    summary: '保留完整论证对话树与 Markdown 表格公式，支持一键切换历史版本与跨模型 5 维质量裁判打分。',
    category: 'doc_report',
    is_verified: true,
    view_count: 932,
    fork_count: 53,
    models: ['DeepSeek-R1', 'Qwen-Max'],
    cost_saving_pct: 71,
    est_cost_cny: 0.042
  }
]

const remoteItems = computed<ExploreProject[]>(() => {
  const payload = exploreRes.value?.data
  if (!payload) return []
  if (Array.isArray(payload)) return payload
  if (Array.isArray(payload.items)) return payload.items
  return []
})

const usingFallback = computed(() => Boolean(exploreError.value) || remoteItems.value.length === 0)

const displayedProjects = computed<ExploreProject[]>(() => {
  const source = usingFallback.value ? fallbackProjects : remoteItems.value
  if (activeCategory.value === 'all') return source
  return source.filter((item) => item.category === activeCategory.value)
})

const categoryLabels: Record<string, string> = {
  all: '全部精选',
  html_app: '交互式网页 / 可视化',
  doc_report: '结构化研报 / 长文',
  image_gallery: '图文对比画廊'
}

function formatCategory(cat: string): string {
  if (cat === 'html_app') return '交互网页'
  if (cat === 'doc_report') return '结构化研报'
  if (cat === 'image_gallery') return '图文画廊'
  return '综合作品'
}

useSeoMeta({
  title: 'ForkCraft — AI 对话产物在线沙盒与跨模型分叉对比广场',
  description: '精选可在线运行、可溯源对话树、可一键 Fork 跨模型降本复现的 AI 生成网页与商业研报作品。支持独立安全沙盒隔离与 BYOK 零存储代理。',
  ogTitle: 'ForkCraft — 像 独立创作者展示平台 运行 AI 网页，像 Git 分叉对比大模型',
  ogDescription: '导入 AI 对话，独立沙盒实时预览产物，任意节点 Fork 裁剪上下文并发对比 DeepSeek / 通义千问 / 豆包。',
  ogType: 'website',
  twitterCard: 'summary_large_image'
})
</script>

<template>
  <div>
    <!-- Hero 区域（SSR 直出，确保搜索引擎抓取完整中文标题与核心定位） -->
    <section class="relative overflow-hidden border-b border-slate-800/70 fc-grid-bg">
      <div class="mx-auto max-w-7xl px-4 py-16 sm:px-6 sm:py-24 lg:px-8">
        <div class="max-w-3xl">
          <div class="mb-5 inline-flex items-center gap-2 rounded-full border border-cyan-400/30 bg-cyan-400/10 px-3 py-1 text-xs font-medium text-cyan-300">
            <span class="h-1.5 w-1.5 rounded-full bg-cyan-400"></span>
            独立安全沙盒 · 跨模型并发对比 · BYOK 零存储
          </div>
          <h1 class="text-3xl font-extrabold tracking-tight text-white sm:text-5xl sm:leading-tight">
            把 AI 对话变成<br class="hidden sm:inline" />
            <span class="bg-gradient-to-r from-cyan-300 via-sky-400 to-indigo-400 bg-clip-text text-transparent">
              可运行、可分叉、可降本复现
            </span>
            的活作品
          </h1>
          <p class="mt-5 text-base leading-relaxed text-slate-300 sm:text-lg">
            ForkCraft 是面向中文创作者与开发者的 AI 产物展示与实验平台。
            上方通过物理隔离沙盒实时运行交互式网页与研报，下方保留完整对话树；
            从任意节点一键 Fork、裁剪冗余报错上下文，并发对比多个大模型并量化 Token 成本。
          </p>

          <div class="mt-8 flex flex-wrap items-center gap-3">
            <NuxtLink
              to="/import"
              class="rounded-xl bg-cyan-400 px-5 py-2.5 text-sm font-semibold text-slate-950 hover:bg-cyan-300 transition-colors shadow-lg shadow-cyan-500/20"
            >
              导入我的 AI 对话
            </NuxtLink>
            <NuxtLink
              to="/studio/demo"
              class="rounded-xl border border-slate-700 bg-slate-900/70 px-5 py-2.5 text-sm font-medium text-slate-100 hover:border-cyan-400/50 hover:text-cyan-200 transition-colors"
            >
              进入对比工作台
            </NuxtLink>
            <NuxtLink
              to="/p/solar-system-3d"
              class="rounded-xl px-4 py-2.5 text-sm font-medium text-slate-300 hover:text-white transition-colors"
            >
              试玩标杆作品 →
            </NuxtLink>
          </div>
        </div>

        <!-- 3 大核心卖点指标 -->
        <div class="mt-12 grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div class="fc-glass rounded-2xl p-4">
            <p class="text-xs font-medium text-cyan-300">01 · 物理隔离沙盒</p>
            <p class="mt-1.5 text-sm font-semibold text-white">独立域名 + 强 CSP 阻断外联</p>
            <p class="mt-1 text-xs text-slate-400">安全运行 HTML / Three.js / ECharts 单文件网页，绝不泄露主站 Cookie 与密钥。</p>
          </div>
          <div class="fc-glass rounded-2xl p-4">
            <p class="text-xs font-medium text-indigo-300">02 · 并发分叉实验室</p>
            <p class="mt-1.5 text-sm font-semibold text-white">任意节点 Fork + 裁剪上下文</p>
            <p class="mt-1 text-xs text-slate-400">Go 后端并发直连多路 SSE，同屏对比效果、首字耗时与单次人民币成本。</p>
          </div>
          <div class="fc-glass rounded-2xl p-4">
            <p class="text-xs font-medium text-emerald-300">03 · 提示词压缩降本</p>
            <p class="mt-1.5 text-sm font-semibold text-white">多轮纠错 → 1 轮直出验收</p>
            <p class="mt-1 text-xs text-slate-400">剔除试错弯路提炼 One-Shot 提示词，用高性价比国产开源模型复现同等效果。</p>
          </div>
        </div>
      </div>
    </section>

    <!-- 精选广场列表 -->
    <section class="mx-auto max-w-7xl px-4 py-12 sm:px-6 lg:px-8">
      <div class="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h2 class="text-2xl font-bold text-white">精选实测作品</h2>
          <p class="mt-1 text-sm text-slate-400">
            优先展示包含 2 个以上模型实跑对比并通过安全审核的优质作品
          </p>
        </div>

        <!-- 分类筛选 -->
        <div class="flex flex-wrap gap-2">
          <button
            v-for="(label, key) in categoryLabels"
            :key="key"
            type="button"
            class="rounded-lg px-3 py-1.5 text-xs font-medium transition-colors"
            :class="
              activeCategory === key
                ? 'bg-cyan-400 text-slate-950'
                : 'border border-slate-800 bg-slate-900/70 text-slate-300 hover:border-slate-600'
            "
            @click="activeCategory = key as typeof activeCategory"
          >
            {{ label }}
          </button>
        </div>
      </div>

      <!-- Fallback 提示条 -->
      <div
        v-if="usingFallback"
        class="mt-6 flex items-center justify-between gap-3 rounded-xl border border-amber-400/20 bg-amber-400/5 px-4 py-2.5 text-xs text-amber-200/90"
      >
        <span>当前暂未从后端检索到已公开作品，已为您展示 ForkCraft 内置标杆示例（SSR 直出）。</span>
        <NuxtLink to="/import" class="shrink-0 font-semibold text-amber-300 hover:underline">
          导入首个作品 →
        </NuxtLink>
      </div>

      <!-- 作品卡片网格 -->
      <div class="mt-6 grid grid-cols-1 gap-5 md:grid-cols-2 lg:grid-cols-3">
        <NuxtLink
          v-for="item in displayedProjects"
          :key="item.id"
          :to="`/p/${item.slug}`"
          class="group fc-glass flex flex-col rounded-2xl p-5 transition-all hover:-translate-y-0.5 hover:border-cyan-400/40"
        >
          <div class="flex items-center justify-between gap-2">
            <span class="fc-badge border border-slate-700 bg-slate-800/80 text-slate-300">
              {{ formatCategory(item.category) }}
            </span>
            <span
              v-if="item.is_verified"
              class="fc-badge border border-emerald-400/30 bg-emerald-400/10 text-emerald-300"
            >
              ✓ 实测对比
            </span>
          </div>

          <h3 class="mt-3 text-base font-bold leading-snug text-white group-hover:text-cyan-300 transition-colors">
            {{ item.title }}
          </h3>
          <p class="mt-2 line-clamp-3 flex-1 text-xs leading-relaxed text-slate-400">
            {{ item.summary }}
          </p>

          <!-- 模型与降本徽章 -->
          <div class="mt-4 flex flex-wrap items-center gap-1.5">
            <span
              v-for="model in item.models || []"
              :key="model"
              class="rounded bg-slate-800 px-2 py-0.5 text-[11px] text-slate-300"
            >
              {{ model }}
            </span>
            <span
              v-if="item.cost_saving_pct"
              class="rounded bg-emerald-500/15 px-2 py-0.5 text-[11px] font-semibold text-emerald-300"
            >
              降本 {{ item.cost_saving_pct }}%
            </span>
          </div>

          <div class="mt-4 flex items-center justify-between border-t border-slate-800/80 pt-3 text-[11px] text-slate-500">
            <div class="flex items-center gap-3">
              <span>浏览 {{ item.view_count }}</span>
              <span>Fork {{ item.fork_count }}</span>
            </div>
            <span v-if="item.est_cost_cny !== undefined" class="font-mono text-slate-300">
              ¥{{ item.est_cost_cny.toFixed(3) }}
            </span>
          </div>
        </NuxtLink>
      </div>
    </section>
  </div>
</template>
