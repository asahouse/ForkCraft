<script setup lang="ts">
// 模块职责：创作者公开主页（/u/:id）——展示昵称、加入时间、公开作品数/浏览/被复刻 KPI 与公开作品卡片网格。
// 渲染模式：SSR（nuxt.config.ts routeRules '/u/**' ssr:true）——公开流量页需要 SEO 与首屏直出，
//   因此数据获取必须同构：服务端走 Docker 内网直连 Go，客户端走同域 /api。
// 关键数据流：useAsyncData 以 creatorId 为 key 拉取 /v1/public/creators/:id（watch creatorId 支持参数变化自动重取），
//   统一响应信封 code===0 才认定 profile 有效；派生出 加载骨架 / isLoadError（可重试）/ notFound（404）/ 正常展示 四态。
// 安全边界：只读公开接口，不带用户凭证；creatorId 经 encodeURIComponent 防路径注入；模板全部文本插值，无原始 HTML 注入。
// ==================== 1. 类型定义 ====================
interface CreatorProjectItem {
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
}

interface CreatorProfile {
  id: string
  nickname: string
  created_at: string
  public_project_count: number
  total_views: number
  total_forks: number
  items?: CreatorProjectItem[]
}

interface ApiEnvelope<T> {
  code: number
  message?: string
  request_id?: string
  data?: T
}

// ==================== 2. 同构数据获取 ====================
const route = useRoute()
const config = useRuntimeConfig()
const requestEvent = useRequestEvent()

const creatorId = computed(() => String(route.params.id || '').trim())

// import.meta.server 是构建期常量，服务端/客户端 bundle 各自替换为 true/false：
// 服务端走 internalApiBase 内网直连 go-api:8080（该地址不含 /api 前缀，需补上），
// 客户端走 public.apiBase（同域 /api 由 Nginx 直转 Go）；去尾斜杠防双斜杠，encodeURIComponent 防 id 注入路径。
function buildCreatorUrl(): string {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/creators` : `${base}/v1/public/creators`
  return `${prefix}/${encodeURIComponent(creatorId.value)}`
}

// 顶层 await：SSR 时阻塞至数据就绪并写入 payload，客户端 hydration 直接复用，不会二次请求；
// key 含 creatorId 且 watch 它，切换创作者时自动重取；4s 超时防上游慢响应拖垮首屏。
const { data: creatorRes, error: creatorError, pending: creatorPending, refresh: refreshCreator } = await useAsyncData<ApiEnvelope<CreatorProfile>>(
  () => `public-creator-${creatorId.value}`,
  () => $fetch<ApiEnvelope<CreatorProfile>>(buildCreatorUrl(), { timeout: 4000 }),
  { watch: [creatorId] }
)

// ==================== 3. 四态派生与 SEO ====================
const profile = computed<CreatorProfile | null>(() => {
  const env = creatorRes.value
  if (!env || env.code !== 0 || !env.data) return null
  return env.data
})

// 兼容 $fetch 错误的两种状态字段（statusCode/status）；isLoadError 排除 404——
// “创作者不存在”与“加载失败”渲染不同的文案和动作（后者提供重试按钮）。
const errorStatus = computed(() => {
  const err = creatorError.value as { statusCode?: number; status?: number } | null
  return err?.statusCode || err?.status || 0
})

const isLoadError = computed(() => !creatorPending.value && !profile.value && Boolean(creatorError.value) && errorStatus.value !== 404)
// 无错误但也拿不到有效 profile（如信封 code!==0）同样按 404 处理。
const notFound = computed(() => !creatorPending.value && !profile.value && !isLoadError.value)

// 仅 SSR 侧设置 HTTP 404 状态码，避免搜索引擎把不存在的创作者当 200 页面收录；requestEvent 只在服务端存在。
if (import.meta.server && requestEvent && notFound.value) {
  setResponseStatus(requestEvent, 404)
}

const projects = computed<CreatorProjectItem[]>(() => profile.value?.items ?? [])

// 直接截取 ISO 字符串前 10 位（YYYY-MM-DD），不做 Date 解析，避免服务端/客户端时区差导致日期偏移。
const joinedDate = computed(() => {
  const raw = profile.value?.created_at || ''
  return raw.length >= 10 ? raw.slice(0, 10) : raw
})

const pageTitle = computed(() =>
  profile.value
    ? `${profile.value.nickname} 的主页 — ForkCraft 复刻工坊`
    : '创作者不存在 — ForkCraft 复刻工坊'
)

// title/description 用 computed 随数据响应式更新，SSR 直出即带完整 SEO 元信息。
useHead({
  title: pageTitle,
  meta: [
    {
      name: 'description',
      content: computed(() =>
        profile.value
          ? `${profile.value.nickname} 在 ForkCraft 复刻工坊公开的 ${profile.value.public_project_count} 个 AI 对话作品。`
          : '创作者不存在或尚未公开作品。'
      )
    }
  ]
})

// ==================== 4. 展示辅助 ====================
function formatNumber(n?: number) {
  return Number(n || 0).toLocaleString('en-US')
}
</script>

<template>
  <div class="creator-page">
    <div v-if="creatorPending && !profile" class="space-y-6" aria-busy="true" aria-label="正在加载创作者主页">
      <div class="fc-card h-28 animate-pulse bg-white"></div>
      <div class="creator-grid">
        <div v-for="n in 3" :key="n" class="fc-card h-52 animate-pulse bg-white"></div>
      </div>
    </div>

    <div v-else-if="isLoadError" class="fc-card creator-notfound">
      <span class="fc-num text-[42px] font-black leading-none text-[#D0D4DA]">···</span>
      <h1 class="text-xl font-bold text-[#18181B]">创作者主页暂时无法加载</h1>
      <p class="max-w-[420px] text-sm leading-relaxed text-[#71717A]">
        网络波动或服务暂忙，请稍后重试。
      </p>
      <div class="mt-2 flex flex-wrap items-center justify-center gap-2">
        <button type="button" class="fc-btn fc-btn-primary px-4 py-2 text-sm" @click="refreshCreator()">
          重新加载
        </button>
        <NuxtLink to="/" class="fc-btn fc-btn-secondary px-4 py-2 text-sm">返回发现页</NuxtLink>
      </div>
    </div>

    <div v-else-if="notFound" class="fc-card creator-notfound">
      <span class="fc-num text-[48px] font-black leading-none text-[#D0D4DA]">404</span>
      <h1 class="text-xl font-black text-[#222222]">创作者不存在</h1>
      <p class="max-w-[420px] text-sm leading-relaxed text-[#606060]">
        该创作者可能不存在或公开主页暂不可用，请检查访问链接是否有误。
      </p>
      <NuxtLink to="/" class="fc-btn fc-btn-secondary px-4 py-2 text-sm">返回发现页</NuxtLink>
    </div>

    <template v-else-if="profile">
      <div>
        <NuxtLink to="/" class="inline-flex items-center gap-1.5 text-xs font-semibold text-[#52525B] transition-colors hover:text-[#18181B]">
          <span aria-hidden="true">←</span>
          <span>发现作品</span>
        </NuxtLink>
      </div>

      <section class="fc-card creator-hero">
        <div class="creator-identity">
          <div class="creator-avatar" aria-hidden="true">{{ (profile.nickname || '?').slice(0, 1).toUpperCase() }}</div>
          <div class="min-w-0">
            <h1 class="truncate text-[22px] font-bold leading-tight text-[#18181B]">{{ profile.nickname }}</h1>
            <p class="fc-num mt-1 text-xs text-[#8A8A93]">{{ joinedDate }} 加入</p>
          </div>
        </div>

        <dl class="creator-kpis">
          <div class="creator-kpi">
            <dt>公开作品</dt>
            <dd class="fc-num">{{ formatNumber(profile.public_project_count) }}</dd>
          </div>
          <div v-if="profile.total_views > 0" class="creator-kpi">
            <dt>浏览</dt>
            <dd class="fc-num">{{ formatNumber(profile.total_views) }}</dd>
          </div>
          <div class="creator-kpi">
            <dt>被复刻</dt>
            <dd class="fc-num">{{ formatNumber(profile.total_forks) }}</dd>
          </div>
        </dl>
      </section>

      <section class="creator-projects" aria-label="公开作品">
        <div class="creator-section-head">
          <h2 class="text-base font-bold text-[#18181B]">公开作品</h2>
          <span class="fc-num text-xs text-[#8A8A93]">共 {{ projects.length }} 个</span>
        </div>

        <div v-if="projects.length" class="creator-grid">
          <ProjectCard
            v-for="item in projects"
            :key="item.id || item.slug"
            :item="item"
            :hide-author="true"
          />
        </div>

        <div v-else class="fc-card creator-empty">
          <p class="text-sm font-semibold text-[#222222]">暂未公开任何作品</p>
          <p class="text-xs text-[#858585]">该创作者还没有通过审核的公开作品。</p>
        </div>
      </section>
    </template>
  </div>
</template>

<style scoped>
.creator-page {
  width: 100%;
  max-width: 1280px;
  margin: 0 auto;
  padding: 28px 24px 48px;
  display: flex;
  flex-direction: column;
  gap: 24px;
}

.creator-notfound {
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 12px;
  padding: 48px 20px;
  text-align: center;
}

.creator-hero {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 20px 32px;
  padding: 24px 28px;
  background: linear-gradient(180deg, #faf9f6 0%, #ffffff 65%);
}

.creator-identity {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
}

.creator-avatar {
  display: inline-flex;
  width: 54px;
  height: 54px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  background: #18181b;
  color: #ffffff;
  font-size: 20px;
  font-weight: 700;
  box-shadow: 0 2px 8px rgba(24, 24, 27, 0.14);
}

.creator-kpis {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 16px 0;
  margin: 0;
}

.creator-kpi {
  min-width: 84px;
  padding: 0 20px;
  border-left: 1px solid rgba(24, 24, 27, 0.08);
}

.creator-kpi:first-child {
  padding-left: 0;
  border-left: none;
}

.creator-kpi dt {
  font-size: 12px;
  font-weight: 500;
  color: #8a8a93;
}

.creator-kpi dd {
  margin: 4px 0 0;
  font-size: 22px;
  font-weight: 700;
  line-height: 1.1;
  color: #18181b;
}

.creator-projects {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.creator-section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}

.creator-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(280px, 1fr));
  gap: 20px;
  min-width: 0;
}

.creator-grid > * {
  min-width: 0;
}

.creator-empty {
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 6px;
  padding: 40px 20px;
  text-align: center;
}

@media (max-width: 640px) {
  .creator-page {
    padding: 16px 12px 36px;
  }

  .creator-hero {
    padding: 16px;
  }

  .creator-kpis {
    width: 100%;
  }

  .creator-kpi {
    flex: 1 1 0;
    min-width: 0;
  }
}
</style>
