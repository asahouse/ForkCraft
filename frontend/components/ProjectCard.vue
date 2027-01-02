<script setup lang="ts">
import { formatModelDisplayName } from '~/utils/models'

export interface ShowcaseProjectItem {
  id?: string
  slug: string
  title: string
  summary?: string
  category: string
  tags?: string[]
  cover_image_url?: string
  is_verified?: boolean
  view_count?: number
  fork_count?: number
  primary_model?: string
  primary_cost_cny?: number | null
  has_html?: boolean
  has_doc?: boolean
  has_compare?: boolean
  excerpt?: string
  models?: string[]
  author_name?: string
}

const props = withDefaults(
  defineProps<{
    item: ShowcaseProjectItem
    hideAuthor?: boolean
  }>(),
  {
    hideAuthor: false
  }
)

const hasCover = computed(() => Boolean(props.item.cover_image_url && props.item.cover_image_url.trim()))

const categoryMeta = computed(() => {
  if (props.item.category === 'html_app') {
    return {
      key: 'html_app' as const,
      label: '网页应用',
      cls: 'bg-[#FFF1F2] text-[#BE123C]',
      previewCls: 'fc-preview-canvas'
    }
  }
  if (props.item.category === 'image_gallery') {
    return {
      key: 'image_gallery' as const,
      label: '图文画廊',
      cls: 'bg-[#FEF3C7] text-[#92400E]',
      previewCls: 'fc-preview-gallery'
    }
  }
  return {
    key: 'doc_report' as const,
    label: '研报文档',
    cls: 'bg-[#EEF2F6] text-[#334155]',
    previewCls: 'fc-preview-editorial'
  }
})

const cleanExcerpt = computed(() => {
  const summary = (props.item.summary || '').trim()
  const raw = summary || (props.item.excerpt || '').trim()
  if (!raw) return ''
  return raw
    .replace(/^(?:请)?(?:帮我|给我|帮忙)?(?:写|做|生成|制作|设计|创建|模拟)(?:一个|一份|一段)?/u, '')
    .trim() || raw
})

const visibleTags = computed(() => (props.item.tags || []).slice(0, 3))

const primaryModel = computed(() => props.item.primary_model || props.item.models?.[0] || '')
const primaryModelLabel = computed(() => (primaryModel.value ? formatModelDisplayName(primaryModel.value) : ''))

const primaryCost = computed<number | null>(() => {
  if (props.item.primary_cost_cny === null || props.item.primary_cost_cny === undefined) return null
  const num = Number(props.item.primary_cost_cny)
  return Number.isFinite(num) && num > 0 ? num : null
})

const displayAuthor = computed(() => {
  if (props.hideAuthor) return ''
  const name = (props.item.author_name || '').trim()
  if (!name || name === '社区创作者') return ''
  return name
})

const forkCount = computed(() => Number(props.item.fork_count || 0))
</script>

<template>
  <NuxtLink
    :to="`/p/${item.slug}`"
    class="fc-project-card group flex flex-col overflow-hidden rounded-[8px] border border-black/[0.07] bg-white transition-all duration-200 hover:-translate-y-0.5 hover:border-black/[0.14]"
  >
    <!-- 有封面图 -->
    <div v-if="hasCover" class="relative aspect-[16/10] overflow-hidden bg-[#EFECE6] ring-1 ring-inset ring-black/[0.05]">
      <img
        :src="item.cover_image_url"
        :alt="item.title"
        width="320"
        height="200"
        loading="lazy"
        decoding="async"
        class="h-full w-full object-cover transition-transform duration-300 group-hover:scale-[1.03]"
      />
      <span
        class="absolute left-2.5 top-2.5 inline-flex items-center gap-1 rounded-[5px] px-2 py-0.5 text-[10.5px] font-semibold backdrop-blur-sm"
        :class="categoryMeta.cls"
      >
        <svg v-if="categoryMeta.key === 'html_app'" class="h-2.5 w-2.5" viewBox="0 0 12 12" fill="currentColor" aria-hidden="true">
          <path d="M3 2.2v7.6L9.8 6 3 2.2z" />
        </svg>
        <svg v-else-if="categoryMeta.key === 'image_gallery'" class="h-2.5 w-2.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
          <rect x="2" y="3" width="12" height="10" rx="1.5" />
          <path d="M2.5 11l3.5-3.5 3 2.8 2-1.8 2.5 2.5" />
        </svg>
        <svg v-else class="h-2.5 w-2.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
          <path d="M4 2.5h6l3 3v8a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-10a1 1 0 0 1 1-1z" />
          <path d="M5.5 8.5h5M5.5 11h3.5" />
        </svg>
        {{ categoryMeta.label }}
      </span>
      <span
        v-if="item.is_verified"
        class="absolute right-2.5 top-2.5 rounded-[5px] bg-[#18181B]/80 px-2 py-0.5 text-[10.5px] font-semibold text-white backdrop-blur-sm"
      >
        已实测
      </span>
    </div>

    <!-- 无封面图：按产物类型呈现克制的编辑质感预览区 -->
    <div
      v-else
      class="flex flex-col gap-2.5 border-b border-black/[0.05] px-4 pb-3.5 pt-3.5"
      :class="categoryMeta.previewCls"
    >
      <div class="flex items-center justify-between gap-2">
        <span class="inline-flex items-center gap-1 rounded-[5px] px-2 py-0.5 text-[10.5px] font-semibold" :class="categoryMeta.cls">
          <svg v-if="categoryMeta.key === 'html_app'" class="h-2.5 w-2.5" viewBox="0 0 12 12" fill="currentColor" aria-hidden="true">
            <path d="M3 2.2v7.6L9.8 6 3 2.2z" />
          </svg>
          <svg v-else-if="categoryMeta.key === 'image_gallery'" class="h-2.5 w-2.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
            <rect x="2" y="3" width="12" height="10" rx="1.5" />
            <path d="M2.5 11l3.5-3.5 3 2.8 2-1.8 2.5 2.5" />
          </svg>
          <svg v-else class="h-2.5 w-2.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">
            <path d="M4 2.5h6l3 3v8a1 1 0 0 1-1 1H4a1 1 0 0 1-1-1v-10a1 1 0 0 1 1-1z" />
            <path d="M5.5 8.5h5M5.5 11h3.5" />
          </svg>
          {{ categoryMeta.label }}
        </span>
        <span
          v-if="item.is_verified"
          class="inline-flex items-center gap-1 text-[10.5px] font-semibold text-[#15803D]"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" aria-hidden="true"></span>
          已实测
        </span>
      </div>
      <div
        v-if="categoryMeta.key === 'html_app' && cleanExcerpt"
        class="overflow-hidden rounded-[6px] border border-black/[0.07] bg-white/85 shadow-[0_1px_2px_rgba(24,24,27,0.03)]"
      >
        <div class="flex items-center gap-1 border-b border-black/[0.05] bg-[#F5F4F0]/90 px-2.5 py-1.5" aria-hidden="true">
          <span class="h-1.5 w-1.5 rounded-full bg-black/[0.14]"></span>
          <span class="h-1.5 w-1.5 rounded-full bg-black/[0.14]"></span>
          <span class="h-1.5 w-1.5 rounded-full bg-black/[0.14]"></span>
          <span class="ml-auto text-[9.5px] font-medium text-[#8A8A93]">可运行预览</span>
        </div>
        <div class="px-2.5 py-2">
          <p class="line-clamp-2 min-h-[2.4rem] text-[12px] leading-[1.6] text-[#52525B]">
            {{ cleanExcerpt }}
          </p>
        </div>
      </div>
      <p
        v-else-if="cleanExcerpt"
        class="line-clamp-3 min-h-[3.9rem] text-[12.5px] leading-[1.68] text-[#52525B]"
        :class="categoryMeta.key === 'doc_report' ? 'border-l-2 border-black/[0.14] pl-3.5' : ''"
      >
        {{ cleanExcerpt }}
      </p>
    </div>

    <!-- 卡片主体 -->
    <div class="flex flex-1 flex-col gap-2 px-4 pb-3.5 pt-3.5">
      <h2 class="line-clamp-2 text-[15px] font-bold leading-[1.38] tracking-[-0.01em] text-[#18181B] transition-colors group-hover:text-[#E5484D]">
        {{ item.title }}
      </h2>

      <p v-if="hasCover && cleanExcerpt" class="line-clamp-2 text-xs leading-relaxed text-[#52525B]">
        {{ cleanExcerpt }}
      </p>

      <div v-if="visibleTags.length" class="flex flex-wrap items-center gap-1.5 pt-0.5">
        <span
          v-for="tag in visibleTags"
          :key="tag"
          class="rounded-[4px] bg-[#F2F1ED] px-1.5 py-0.5 text-[10.5px] font-medium text-[#52525B]"
        >
          #{{ tag }}
        </span>
      </div>

      <div class="mt-auto flex items-center justify-between gap-2 border-t border-black/[0.05] pt-2.5 text-xs text-[#8A8A93]">
        <div class="flex min-w-0 items-center gap-2">
          <ModelCostBadge v-if="primaryModel" :model-name="primaryModel" :cost="primaryCost" />
          <span v-if="displayAuthor" class="truncate text-[11.5px] text-[#71717A]">{{ displayAuthor }}</span>
          <span v-else-if="primaryModelLabel" class="truncate text-[11.5px] font-medium text-[#71717A]">{{ primaryModelLabel }}</span>
        </div>

        <span v-if="forkCount > 0" class="fc-num inline-flex shrink-0 items-center gap-1 text-[11.5px] font-medium text-[#71717A]">
          <svg class="h-3 w-3 opacity-75" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <circle cx="5" cy="3.5" r="1.5" />
            <circle cx="11" cy="3.5" r="1.5" />
            <circle cx="8" cy="12.5" r="1.5" />
            <path d="M5 5v1.5a2.5 2.5 0 0 0 2.5 2.5h1A2.5 2.5 0 0 0 11 6.5V5M8 9v2" />
          </svg>
          {{ forkCount }}
        </span>
        <span
          v-else
          class="inline-flex shrink-0 items-center gap-0.5 text-[11px] font-medium text-[#A1A1AA] transition-colors group-hover:text-[#E5484D]"
        >
          <span>查看</span>
          <span class="transition-transform duration-150 group-hover:translate-x-0.5" aria-hidden="true">→</span>
        </span>
      </div>
    </div>
  </NuxtLink>
</template>

<style scoped>
.fc-project-card {
  box-shadow: var(--shadow-card);
}

.fc-project-card:hover {
  box-shadow: var(--shadow-card-hover);
}

.fc-preview-canvas {
  background-color: #faf9f6;
  background-image: radial-gradient(rgba(24, 24, 27, 0.065) 1px, transparent 1px);
  background-size: 14px 14px;
}

.fc-preview-editorial {
  background-color: #faf8f4;
}

.fc-preview-gallery {
  background-color: #fbf9f4;
}
</style>
