<script setup lang="ts">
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
    return { label: '网页应用', cls: 'bg-[#FFF1F2] text-[#BE123C]' }
  }
  if (props.item.category === 'image_gallery') {
    return { label: '图文画廊', cls: 'bg-[#FEF3C7] text-[#92400E]' }
  }
  return { label: '研报文档', cls: 'bg-[#EEF2F6] text-[#334155]' }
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
    <div v-if="hasCover" class="relative aspect-[16/10] overflow-hidden bg-[#EFECE6]">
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
        class="absolute left-2.5 top-2.5 rounded-[4px] px-2 py-0.5 text-[10.5px] font-semibold backdrop-blur-sm"
        :class="categoryMeta.cls"
      >
        {{ categoryMeta.label }}
      </span>
      <span
        v-if="item.is_verified"
        class="absolute right-2.5 top-2.5 rounded-[4px] bg-[#18181B]/80 px-2 py-0.5 text-[10.5px] font-semibold text-white backdrop-blur-sm"
      >
        已实测
      </span>
    </div>

    <!-- 无封面图：温润纸感编辑预览区 -->
    <div v-else class="flex flex-col gap-2 bg-[#FAF9F6] px-4 pb-3.5 pt-3.5 border-b border-black/[0.04]">
      <div class="flex items-center justify-between gap-2">
        <span class="rounded-[4px] px-2 py-0.5 text-[10.5px] font-semibold" :class="categoryMeta.cls">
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
      <p v-if="cleanExcerpt" class="line-clamp-3 min-h-[3.75rem] text-[12.5px] leading-[1.6] text-[#52525B]">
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
        </div>

        <span v-if="forkCount > 0" class="fc-num shrink-0 text-[11.5px] font-medium text-[#71717A]">
          Fork {{ forkCount }}
        </span>
        <span
          v-else
          class="shrink-0 text-[11px] font-medium text-[#A1A1AA] transition-colors group-hover:text-[#E5484D]"
        >
          查看 →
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
</style>
