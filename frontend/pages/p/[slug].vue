<script setup lang="ts">
interface ModelAttribution {
  model_name: string
  provider: string
  filing_no: string
}

interface TimelineNode {
  id: string
  role: 'system' | 'user' | 'assistant'
  content: string
  reasoning?: string | null
  model_name?: string | null
  model_filing_no?: string | null
  token_in?: number
  token_out?: number
  est_cost_cny?: number
  artifact_id?: string | null
}

interface PublicProjectDetail {
  id: string
  slug: string
  title: string
  summary: string
  category: string
  cover_image_url?: string
  default_artifact_id?: string
  view_count?: number
  fork_count?: number
  nodes?: TimelineNode[]
  model_attributions?: ModelAttribution[]
}

interface ApiEnvelope<T> {
  code: number
  message: string
  request_id: string
  data: T
}

const route = useRoute()
const config = useRuntimeConfig()
const slug = computed(() => String(route.params.slug || 'solar-system-3d'))

const detailUrl = computed(() => {
  const base = import.meta.server ? config.internalApiBase : config.public.apiBase
  return import.meta.server
    ? `${base}/api/v1/public/projects/${encodeURIComponent(slug.value)}`
    : `${base}/v1/public/projects/${encodeURIComponent(slug.value)}`
})

const { data: detailRes, error: detailError } = await useFetch<ApiEnvelope<PublicProjectDetail>>(
  detailUrl,
  {
    key: () => `project-${slug.value}`,
    timeout: 3000,
    lazy: false
  }
)

const fallbackProject = computed<PublicProjectDetail>(() => ({
  id: 'demo-solar-system',
  slug: slug.value,
  title: slug.value === 'solar-system-3d'
    ? '3D 交互太阳系网页（10 轮压缩为 1 轮直出）'
    : `示例作品：${slug.value}`,
  summary: '通过 ForkCraft 在线预览的交互式 HTML 作品，支持从任意历史节点继续分叉并跨模型对比成本与质量。',
  category: 'html_app',
  default_artifact_id: 'demo-artifact-001',
  view_count: 1840,
  fork_count: 126,
  nodes: [
    {
      id: 'n1',
      role: 'user',
      content: '请用单文件 HTML + Three.js 制作一个可拖拽缩放的 3D 交互太阳系网页，包含八大行星公转轨道、悬停标签与深空星空背景。'
    },
    {
      id: 'n2',
      role: 'assistant',
      content: '已生成自包含单文件 HTML，仅引用白名单资源库，并完成移动端与桌面端自适应视口优化。点击上方预览即可实时交互。',
      reasoning: '先初始化场景与相机轨道控制器，再按比例创建太阳与八大行星纹理占位球体，最后添加轨道环与动画循环。',
      model_name: 'deepseek-ai/DeepSeek-V3',
      model_filing_no: '网信算备（待配置真实备案号）',
      token_in: 680,
      token_out: 1940,
      est_cost_cny: 0.015,
      artifact_id: 'demo-artifact-001'
    }
  ],
  model_attributions: [
    {
      model_name: 'deepseek-ai/DeepSeek-V3',
      provider: '硅基流动（SiliconFlow）',
      filing_no: '上游已备案基础模型 · 请在生产环境配置真实备案号'
    },
    {
      model_name: 'qwen-max',
      provider: '阿里云百炼（Bailian）',
      filing_no: '上游已备案基础模型 · 请在生产环境配置真实备案号'
    }
  ]
}))

const project = computed<PublicProjectDetail>(() => {
  if (!detailError.value && detailRes.value?.data) {
    return detailRes.value.data
  }
  return fallbackProject.value
})

const isDemoFallback = computed(() => Boolean(detailError.value) || !detailRes.value?.data)

const viewportMode = ref<'desktop' | 'mobile'>('desktop')
const activeArtifactId = ref<string>(project.value.default_artifact_id || 'demo-artifact-001')
const reloadSeed = ref(0)

watch(
  () => project.value.default_artifact_id,
  (val) => {
    if (val) activeArtifactId.value = val
  }
)

const sandboxSrc = computed(() => {
  const origin = (config.public.sandboxOrigin || 'http://sandbox.localhost').replace(/\/$/, '')
  return `${origin}/render/${encodeURIComponent(activeArtifactId.value)}?v=${reloadSeed.value}`
})

const totalCost = computed(() =>
  (project.value.nodes || []).reduce((sum, n) => sum + (n.est_cost_cny || 0), 0)
)

const totalTokens = computed(() =>
  (project.value.nodes || []).reduce((sum, n) => sum + (n.token_in || 0) + (n.token_out || 0), 0)
)

const modelAttributions = computed<ModelAttribution[]>(() => {
  if (project.value.model_attributions?.length) return project.value.model_attributions
  const seen = new Map<string, ModelAttribution>()
  for (const node of project.value.nodes || []) {
    if (node.model_name && !seen.has(node.model_name)) {
      seen.set(node.model_name, {
        model_name: node.model_name,
        provider: '已备案上游模型渠道',
        filing_no: node.model_filing_no || '请在后端模型注册表补齐官方备案号'
      })
    }
  }
  return Array.from(seen.values())
})

function switchToNodeArtifact(node: TimelineNode) {
  if (node.artifact_id) {
    activeArtifactId.value = node.artifact_id
    reloadSeed.value += 1
  }
}

useSeoMeta({
  title: () => `${project.value.title} — ForkCraft 作品展示`,
  description: () => project.value.summary,
  ogTitle: () => project.value.title,
  ogDescription: () => project.value.summary,
  ogImage: () => project.value.cover_image_url || undefined,
  ogType: 'article',
  twitterCard: 'summary_large_image'
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-4 md:flex-row md:items-start md:justify-between">
      <div class="max-w-3xl">
        <div class="flex items-center gap-2 text-xs text-[#858585]">
          <NuxtLink to="/" class="transition-colors hover:text-[#222222]">发现作品</NuxtLink>
          <span>/</span>
          <span class="text-[#606060]">{{ project.slug }}</span>
          <span
            v-if="isDemoFallback"
            class="ml-2 rounded-[3px] border border-[#F3DFA8] bg-[#FFF9E8] px-2 py-0.5 text-[11px] text-[#8A6400]"
          >
            示例作品
          </span>
        </div>
        <h1 class="mt-2 text-2xl font-bold tracking-tight text-[#222222] sm:text-3xl">
          {{ project.title }}
        </h1>
        <p class="mt-2 text-sm leading-relaxed text-[#606060]">
          {{ project.summary }}
        </p>
      </div>

      <div class="flex shrink-0 flex-wrap items-center gap-2.5">
        <NuxtLink :to="`/studio/${project.id}`" class="fc-btn fc-btn-primary px-4 py-2 text-sm">
          从此刻继续分叉对比
        </NuxtLink>
      </div>
    </div>

    <div class="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div class="fc-card px-4 py-3">
        <p class="text-[11px] text-[#858585]">创作轮次</p>
        <p class="fc-num mt-0.5 text-lg font-bold text-[#222222]">{{ (project.nodes || []).length }}</p>
      </div>
      <div class="fc-card px-4 py-3">
        <p class="text-[11px] text-[#858585]">累计 Token</p>
        <p class="fc-num mt-0.5 text-lg font-bold text-[#222222]">{{ totalTokens.toLocaleString() }}</p>
      </div>
      <div class="fc-card px-4 py-3">
        <p class="text-[11px] text-[#858585]">预估花费</p>
        <p class="fc-num mt-0.5 text-lg font-bold text-[#16A34A]">¥{{ totalCost.toFixed(3) }}</p>
      </div>
      <div class="fc-card px-4 py-3">
        <p class="text-[11px] text-[#858585]">在线预览</p>
        <p class="mt-0.5 text-sm font-semibold text-[#FA5C5C]">独立隔离播放</p>
      </div>
    </div>

    <section class="fc-card mt-6 overflow-hidden">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-[#E8E8E8] bg-white px-4 py-2.5">
        <div class="flex items-center gap-2 text-xs">
          <span class="h-2.5 w-2.5 rounded-full bg-[#16A34A]"></span>
          <span class="font-medium text-[#222222]">在线运行视图</span>
        </div>

        <div class="flex items-center gap-1.5 text-xs">
          <button
            type="button"
            class="rounded-[3px] px-2.5 py-1 transition-colors"
            :class="viewportMode === 'desktop' ? 'bg-[#222222] text-white' : 'text-[#606060] hover:text-[#222222]'"
            @click="viewportMode = 'desktop'"
          >
            桌面视口
          </button>
          <button
            type="button"
            class="rounded-[3px] px-2.5 py-1 transition-colors"
            :class="viewportMode === 'mobile' ? 'bg-[#222222] text-white' : 'text-[#606060] hover:text-[#222222]'"
            @click="viewportMode = 'mobile'"
          >
            移动视口
          </button>
          <button
            type="button"
            class="rounded-[3px] border border-[#DADADA] px-2.5 py-1 text-[#606060] transition-colors hover:border-[#BCBCBC] hover:text-[#222222]"
            @click="reloadSeed += 1"
          >
            刷新预览
          </button>
        </div>
      </div>

      <div class="flex justify-center bg-[#F9F9F9] p-3 sm:p-5">
        <div
          class="overflow-hidden rounded-[3px] border border-[#E8E8E8] bg-white transition-all duration-200"
          :class="viewportMode === 'mobile' ? 'h-[600px] w-[375px]' : 'h-[500px] w-full'"
        >
          <iframe
            :key="`${activeArtifactId}-${reloadSeed}`"
            :src="sandboxSrc"
            title="ForkCraft 作品在线预览"
            sandbox="allow-scripts allow-forms allow-popups"
            referrerpolicy="no-referrer"
            class="h-full w-full border-0 bg-white"
          ></iframe>
        </div>
      </div>
    </section>

    <section class="mt-10">
      <div class="flex flex-wrap items-end justify-between gap-2">
        <h2 class="text-xl font-bold text-[#222222]">创作过程记录</h2>
        <span class="text-xs text-[#858585]">点击含作品的回复节点可切换上方预览版本</span>
      </div>

      <div class="mt-4 space-y-4">
        <article v-for="(node, idx) in project.nodes || []" :key="node.id" class="fc-card p-5">
          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div class="flex items-center gap-2">
              <span
                class="fc-badge"
                :class="node.role === 'user' ? 'bg-[#F4F4F4] text-[#606060]' : 'bg-[#FDECEC] text-[#FA5C5C]'"
              >
                {{ node.role === 'user' ? '用户需求' : '模型输出' }} #{{ idx + 1 }}
              </span>
              <span v-if="node.model_name" class="fc-num text-[#606060]">{{ node.model_name }}</span>
            </div>

            <div class="flex items-center gap-3 text-[#858585]">
              <span v-if="node.est_cost_cny" class="fc-num text-[#16A34A]">¥{{ node.est_cost_cny.toFixed(3) }}</span>
              <button
                v-if="node.artifact_id"
                type="button"
                class="rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-2.5 py-0.5 text-[#FA5C5C] transition-colors hover:bg-[#FBDADA]"
                @click="switchToNodeArtifact(node)"
              >
                查看此版本
              </button>
            </div>
          </div>

          <details v-if="node.reasoning" class="mt-3 rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-3 text-xs text-[#606060]">
            <summary class="cursor-pointer font-medium text-[#222222]">查看思考过程</summary>
            <p class="mt-2 whitespace-pre-wrap leading-relaxed">{{ node.reasoning }}</p>
          </details>

          <p class="mt-3 whitespace-pre-wrap text-sm leading-relaxed text-[#222222]">{{ node.content }}</p>
        </article>
      </div>
    </section>

    <section class="fc-card mt-10 p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 class="text-sm font-semibold text-[#222222]">生成模型合规与备案公示</h3>
          <p class="mt-1 text-xs text-[#606060]">
            本作品涉及的内容由以下已备案大模型服务生成，仅作创作记录与对比评测；如发现违规内容请联系平台处理。
          </p>
        </div>
        <span class="shrink-0 rounded-[3px] border border-[#E8E8E8] px-3 py-1 text-[11px] text-[#858585]">
          内容已经过合规审核
        </span>
      </div>

      <div class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div v-for="attr in modelAttributions" :key="attr.model_name" class="fc-subpanel px-4 py-3 text-xs">
          <p class="fc-num font-semibold text-[#FA5C5C]">{{ attr.model_name }}</p>
          <p class="mt-1 text-[#606060]">服务提供方：{{ attr.provider }}</p>
          <p class="mt-0.5 text-[#858585]">备案信息：{{ attr.filing_no }}</p>
        </div>
      </div>
    </section>
  </div>
</template>
