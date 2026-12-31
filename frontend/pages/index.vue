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
    summary: '同一份商业看板提示词并发实测 DeepSeek、通义千问与豆包，对比响应式排版、图表交互与单次调用成本。',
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
    summary: '保留完整论证过程与 Markdown 表格公式，支持一键切换历史版本与跨模型 5 维质量评分。',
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
  title: 'ForkCraft 复刻工坊 — AI 对话作品在线展示与跨模型分叉对比',
  description: '精选可在线运行、可溯源创作过程、可一键换模型降本复现的 AI 生成网页与商业研报作品。',
  ogTitle: 'ForkCraft 复刻工坊 — 在线运行 AI 网页，像 Git 一样分叉对比大模型',
  ogDescription: '上传 AI 对话，在线预览生成的作品，任意节点继续分叉并并发对比 DeepSeek / 通义千问 / 豆包。',
  ogType: 'website',
  twitterCard: 'summary_large_image'
})
</script>

<template>
  <div>
    <!-- Hero 区域 -->
    <section class="border-b border-[#E8E8E8] bg-white">
      <div class="mx-auto max-w-7xl px-4 py-14 sm:px-6 sm:py-20 lg:px-8">
        <div class="max-w-3xl">
          <div class="mb-5 inline-flex items-center gap-2 rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-3 py-1 text-xs font-medium text-[#FA5C5C]">
            <span class="h-1.5 w-1.5 rounded-full bg-[#FA5C5C]"></span>
            作品可在线运行 · 跨模型并排对比 · 成本清晰可见
          </div>
          <h1 class="text-3xl font-extrabold tracking-tight text-[#222222] sm:text-5xl sm:leading-tight">
            把 AI 对话变成<br class="hidden sm:inline" />
            <span class="text-[#FA5C5C]">可运行、可分叉、可降本复现</span>
            的活作品
          </h1>
          <p class="mt-5 text-base leading-relaxed text-[#606060] sm:text-lg">
            ForkCraft 复刻工坊是面向中文创作者与开发者的 AI 作品展示与实验平台。
            上方实时运行交互式网页与研报，下方保留完整创作过程；
            从任意节点继续分叉、精简冗余轮次，并排对比多个大模型的效果与花费。
          </p>

          <div class="mt-8 flex flex-wrap items-center gap-3">
            <NuxtLink to="/import" class="fc-btn fc-btn-primary px-5 py-2.5 text-sm">
              上传我的 AI 对话
            </NuxtLink>
            <NuxtLink to="/studio/demo" class="fc-btn fc-btn-secondary px-5 py-2.5 text-sm">
              进入对比实验室
            </NuxtLink>
            <NuxtLink to="/p/solar-system-3d" class="fc-btn fc-btn-ghost px-4 py-2.5 text-sm">
              查看精选作品 →
            </NuxtLink>
          </div>
        </div>

        <div class="mt-12 grid grid-cols-1 gap-4 sm:grid-cols-3">
          <div class="fc-subpanel p-4">
            <p class="text-xs font-semibold text-[#FA5C5C]">01 · 在线运行预览</p>
            <p class="mt-1.5 text-sm font-semibold text-[#222222]">独立隔离播放，安全放心</p>
            <p class="mt-1 text-xs leading-relaxed text-[#606060]">安全运行 HTML、Three.js、ECharts 等单文件网页，作品之间互不干扰。</p>
          </div>
          <div class="fc-subpanel p-4">
            <p class="text-xs font-semibold text-[#FA5C5C]">02 · 分叉实验室</p>
            <p class="mt-1.5 text-sm font-semibold text-[#222222]">任意节点继续创作</p>
            <p class="mt-1 text-xs leading-relaxed text-[#606060]">从任意一轮继续分叉并精简历史轮次，同屏对比多个模型的效果、速度与花费。</p>
          </div>
          <div class="fc-subpanel p-4">
            <p class="text-xs font-semibold text-[#FA5C5C]">03 · 提示词压缩</p>
            <p class="mt-1.5 text-sm font-semibold text-[#222222]">多轮纠错变一句直出</p>
            <p class="mt-1 text-xs leading-relaxed text-[#606060]">剔除试错弯路，提炼一条高命中提示词，用高性价比模型复现同等效果。</p>
          </div>
        </div>
      </div>
    </section>

    <!-- 精选作品列表 -->
    <section class="mx-auto max-w-7xl px-4 py-10 sm:px-6 lg:px-8">
      <div class="flex flex-col gap-4 sm:flex-row sm:items-end sm:justify-between">
        <div>
          <h2 class="text-xl font-bold text-[#222222] sm:text-2xl">精选实测作品</h2>
          <p class="mt-1 text-sm text-[#606060]">优先展示经过多个模型实跑对比并通过安全审核的优质作品</p>
        </div>

        <div class="flex flex-wrap gap-2">
          <button
            v-for="(label, key) in categoryLabels"
            :key="key"
            type="button"
            class="rounded-[3px] px-3 py-1.5 text-xs font-medium transition-colors"
            :class="
              activeCategory === key
                ? 'bg-[#FA5C5C] text-white'
                : 'border border-[#DADADA] bg-white text-[#606060] hover:border-[#BCBCBC] hover:text-[#222222]'
            "
            @click="activeCategory = key as typeof activeCategory"
          >
            {{ label }}
          </button>
        </div>
      </div>

      <div
        v-if="usingFallback"
        class="mt-6 flex items-center justify-between gap-3 rounded-[3px] border border-[#F3DFA8] bg-[#FFF9E8] px-4 py-2.5 text-xs text-[#8A6400]"
      >
        <span>当前暂无已公开作品，先为你展示平台精选示例作品。</span>
        <NuxtLink to="/import" class="shrink-0 font-semibold text-[#FA5C5C] hover:underline">
          上传首个作品 →
        </NuxtLink>
      </div>

      <div class="mt-6 grid grid-cols-1 gap-5 md:grid-cols-2 lg:grid-cols-3">
        <NuxtLink
          v-for="(item, index) in displayedProjects"
          :key="item.id"
          :to="`/p/${item.slug}`"
          class="fc-card group flex flex-col overflow-hidden transition-shadow hover:shadow-[0_4px_14px_rgba(0,0,0,0.08)]"
        >
          <div
            class="h-[3px] w-full"
            :class="index % 3 === 0 ? 'bg-[#FA5C5C]' : index % 3 === 1 ? 'bg-[#F59E0B]' : 'bg-[#16A34A]'"
          ></div>
          <div class="flex flex-1 flex-col p-5">
            <div class="flex items-center justify-between gap-2">
              <span class="fc-badge bg-[#F4F4F4] text-[#606060]">{{ formatCategory(item.category) }}</span>
              <span v-if="item.is_verified" class="fc-badge bg-[#F0FAF3] text-[#16A34A]">✓ 实测对比</span>
            </div>

            <h3 class="mt-3 text-base font-bold leading-snug text-[#222222] transition-colors group-hover:text-[#FA5C5C]">
              {{ item.title }}
            </h3>
            <p class="mt-2 line-clamp-3 flex-1 text-xs leading-relaxed text-[#606060]">
              {{ item.summary }}
            </p>

            <div class="mt-4 flex flex-wrap items-center gap-1.5">
              <span
                v-for="model in item.models || []"
                :key="model"
                class="rounded-[3px] bg-[#F4F4F4] px-2 py-0.5 text-[11px] text-[#606060]"
              >
                {{ model }}
              </span>
              <span v-if="item.cost_saving_pct" class="fc-badge bg-[#FDECEC] text-[#FA5C5C]">
                降本 {{ item.cost_saving_pct }}%
              </span>
            </div>

            <div class="mt-4 flex items-center justify-between border-t border-[#E8E8E8] pt-3 text-[11px] text-[#858585]">
              <div class="flex items-center gap-3">
                <span>浏览 {{ item.view_count }}</span>
                <span>引用 {{ item.fork_count }}</span>
              </div>
              <span v-if="item.est_cost_cny !== undefined" class="fc-num text-[#222222]">
                ¥{{ item.est_cost_cny.toFixed(3) }}
              </span>
            </div>
          </div>
        </NuxtLink>
      </div>
    </section>
  </div>
</template>
