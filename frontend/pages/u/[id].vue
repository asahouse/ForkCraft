<script setup lang="ts">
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

const route = useRoute()
const config = useRuntimeConfig()
const requestEvent = useRequestEvent()

const creatorId = computed(() => String(route.params.id || '').trim())

function buildCreatorUrl(): string {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/creators` : `${base}/v1/public/creators`
  return `${prefix}/${encodeURIComponent(creatorId.value)}`
}

const { data: creatorRes, error: creatorError, pending: creatorPending, refresh: refreshCreator } = await useAsyncData<ApiEnvelope<CreatorProfile>>(
  () => `public-creator-${creatorId.value}`,
  () => $fetch<ApiEnvelope<CreatorProfile>>(buildCreatorUrl(), { timeout: 4000 }),
  { watch: [creatorId] }
)

const profile = computed<CreatorProfile | null>(() => {
  const env = creatorRes.value
  if (!env || env.code !== 0 || !env.data) return null
  return env.data
})

const errorStatus = computed(() => {
  const err = creatorError.value as { statusCode?: number; status?: number } | null
  return err?.statusCode || err?.status || 0
})

const isLoadError = computed(() => !creatorPending.value && !profile.value && Boolean(creatorError.value) && errorStatus.value !== 404)
const notFound = computed(() => !creatorPending.value && !profile.value && !isLoadError.value)

if (import.meta.server && requestEvent && notFound.value) {
  setResponseStatus(requestEvent, 404)
}

const projects = computed<CreatorProjectItem[]>(() => profile.value?.items ?? [])

const joinedDate = computed(() => {
  const raw = profile.value?.created_at || ''
  return raw.length >= 10 ? raw.slice(0, 10) : raw
})

const pageTitle = computed(() =>
  profile.value
    ? `${profile.value.nickname} 的主页 — ForkCraft 复刻工坊`
    : '创作者不存在 — ForkCraft 复刻工坊'
)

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

const categoryLabels: Record<string, string> = {
  html_app: '可运行网页',
  doc_report: '研报图文',
  image_gallery: '图文画廊'
}

function categoryLabel(category?: string) {
  if (!category) return '作品'
  return categoryLabels[category] || category
}

function visibleTags(item: CreatorProjectItem) {
  return (item.tags || []).slice(0, 3)
}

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

.creator-card {
  overflow: hidden;
}

.creator-cover {
  position: relative;
  aspect-ratio: 315 / 210;
  overflow: hidden;
  border-radius: 3px 3px 0 0;
  background: #eaeaea;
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
