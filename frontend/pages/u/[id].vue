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

const creatorId = computed(() => String(route.params.id || '').trim())

const creatorUrl = computed(() => {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/creators` : `${base}/v1/public/creators`
  return `${prefix}/${encodeURIComponent(creatorId.value)}`
})

const { data: creatorRes } = await useFetch<ApiEnvelope<CreatorProfile>>(creatorUrl, {
  key: () => `public-creator-${creatorId.value}`,
  timeout: 4000,
  retry: 0
})

const profile = computed<CreatorProfile | null>(() => {
  const env = creatorRes.value
  if (!env || env.code !== 0 || !env.data) return null
  return env.data
})

const notFound = computed(() => !profile.value)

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
    <div v-if="notFound" class="fc-card creator-notfound">
      <span class="fc-num text-[48px] font-black leading-none text-[#D0D4DA]">404</span>
      <h1 class="text-xl font-black text-[#222222]">创作者不存在</h1>
      <p class="max-w-[420px] text-sm leading-relaxed text-[#606060]">
        该创作者可能不存在或公开主页暂不可用，请检查访问链接是否有误。
      </p>
      <NuxtLink to="/" class="fc-btn fc-btn-secondary px-4 py-2 text-sm">返回发现页</NuxtLink>
    </div>

    <template v-else-if="profile">
      <section class="fc-card creator-hero">
        <div class="creator-identity">
          <div class="creator-avatar" aria-hidden="true">{{ (profile.nickname || '?').slice(0, 1).toUpperCase() }}</div>
          <div class="min-w-0">
            <h1 class="truncate text-[22px] font-black leading-tight text-[#222222]">{{ profile.nickname }}</h1>
            <p class="fc-num mt-1 text-xs text-[#858585]">加入于 {{ joinedDate }}</p>
          </div>
        </div>

        <dl class="creator-kpis">
          <div class="creator-kpi">
            <dt>公开作品</dt>
            <dd class="fc-num">{{ formatNumber(profile.public_project_count) }}</dd>
          </div>
          <div class="creator-kpi">
            <dt>累计浏览</dt>
            <dd class="fc-num">{{ formatNumber(profile.total_views) }}</dd>
          </div>
          <div class="creator-kpi">
            <dt>累计被复刻</dt>
            <dd class="fc-num">{{ formatNumber(profile.total_forks) }}</dd>
          </div>
        </dl>
      </section>

      <section class="creator-projects" aria-label="公开作品">
        <div class="creator-section-head">
          <h2 class="text-base font-black text-[#222222]">公开作品</h2>
          <span class="fc-num text-xs text-[#858585]">共 {{ projects.length }} 个</span>
        </div>

        <div v-if="projects.length" class="creator-grid">
          <NuxtLink
            v-for="item in projects"
            :key="item.id || item.slug"
            :to="`/p/${item.slug}`"
            class="fc-card creator-card group flex flex-col"
          >
            <div v-if="item.cover_image_url" class="creator-cover">
              <img
                :src="item.cover_image_url"
                :alt="item.title"
                width="315"
                height="210"
                loading="lazy"
                decoding="async"
                class="h-full w-full object-cover transition-transform duration-200 group-hover:scale-[1.02]"
              />
              <span v-if="item.is_verified" class="fc-badge absolute right-2 top-2 bg-[#FA5C5C] text-white">
                ✓ 实测对比
              </span>
            </div>

            <div class="flex flex-1 flex-col gap-1.5 p-3">
              <div class="flex items-center gap-1.5">
                <span class="fc-badge border border-[#E2E2E2] bg-[#F7F7F7] text-[#606060]">
                  {{ categoryLabel(item.category) }}
                </span>
                <span v-if="item.is_verified && !item.cover_image_url" class="fc-badge bg-[#FA5C5C] text-white">
                  ✓ 实测对比
                </span>
              </div>

              <h3 class="line-clamp-2 text-[14.5px] font-extrabold leading-snug text-[#222222] transition-colors group-hover:text-[#FA5C5C]">
                {{ item.title }}
              </h3>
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

              <div class="mt-auto flex items-center justify-between gap-2 pt-2">
                <ModelCostBadge :model-name="item.primary_model || ''" :cost="item.primary_cost_cny ?? null" />
                <span class="fc-num text-[11.5px] text-[#858585]">
                  浏览 {{ formatNumber(item.view_count) }} · Fork {{ formatNumber(item.fork_count) }}
                </span>
              </div>
            </div>
          </NuxtLink>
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
  max-width: 1160px;
  margin: 0 auto;
  padding: 24px 16px 48px;
  display: flex;
  flex-direction: column;
  gap: 20px;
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
  gap: 18px 28px;
  padding: 20px 22px;
}

.creator-identity {
  display: flex;
  align-items: center;
  gap: 14px;
  min-width: 0;
}

.creator-avatar {
  display: inline-flex;
  width: 52px;
  height: 52px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border-radius: 50%;
  background: #fa5c5c;
  color: #ffffff;
  font-size: 22px;
  font-weight: 900;
}

.creator-kpis {
  display: flex;
  flex-wrap: wrap;
  gap: 10px;
  margin: 0;
}

.creator-kpi {
  min-width: 108px;
  padding: 10px 14px;
  border: 1px solid #e8e8e8;
  border-radius: 3px;
  background: #fafafa;
}

.creator-kpi dt {
  font-size: 11.5px;
  font-weight: 600;
  color: #858585;
}

.creator-kpi dd {
  margin: 4px 0 0;
  font-size: 20px;
  font-weight: 900;
  line-height: 1.1;
  color: #222222;
}

.creator-projects {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.creator-section-head {
  display: flex;
  align-items: baseline;
  justify-content: space-between;
  gap: 10px;
}

.creator-grid {
  display: grid;
  grid-template-columns: repeat(auto-fill, minmax(240px, 1fr));
  gap: 18px;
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
