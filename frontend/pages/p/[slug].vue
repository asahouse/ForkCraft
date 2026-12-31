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

// SSR 阶段直连内网 go-api:8080；客户端走同域 /api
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
  summary: '通过 ForkCraft 独立安全沙盒隔离渲染的交互式 HTML 作品，支持任意历史节点 Fork 分叉并跨模型并发对比成本与质量。',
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
      content: '已生成自包含单文件 HTML，仅引用白名单 CDN（Three.js），并完成移动端与桌面端自适应视口优化。点击上方沙盒即可实时交互。',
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

// 独立沙盒域 URL：严禁使用主站同域地址渲染用户 HTML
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
    <!-- 顶部面包屑与作品元信息 -->
    <div class="flex flex-col gap-4 md:flex-row md:items-start md:justify-between">
      <div class="max-w-3xl">
        <div class="flex items-center gap-2 text-xs text-slate-400">
          <NuxtLink to="/" class="hover:text-cyan-300 transition-colors">精选广场</NuxtLink>
          <span>/</span>
          <span class="text-slate-300">{{ project.slug }}</span>
          <span
            v-if="isDemoFallback"
            class="ml-2 rounded border border-amber-400/30 bg-amber-400/10 px-2 py-0.5 text-[11px] text-amber-300"
          >
            骨架预览数据
          </span>
        </div>
        <h1 class="mt-2 text-2xl font-bold tracking-tight text-white sm:text-3xl">
          {{ project.title }}
        </h1>
        <p class="mt-2 text-sm leading-relaxed text-slate-300">
          {{ project.summary }}
        </p>
      </div>

      <div class="flex shrink-0 flex-wrap items-center gap-2.5">
        <NuxtLink
          :to="`/studio/${project.id}`"
          class="rounded-xl bg-cyan-400 px-4 py-2 text-sm font-semibold text-slate-950 hover:bg-cyan-300 transition-colors"
        >
          ⑂ 从此作品 Fork 对比
        </NuxtLink>
      </div>
    </div>

    <!-- 关键指标条 -->
    <div class="mt-6 grid grid-cols-2 gap-3 sm:grid-cols-4">
      <div class="fc-glass rounded-xl px-4 py-3">
        <p class="text-[11px] text-slate-400">对话轮次</p>
        <p class="mt-0.5 text-lg font-bold text-white">{{ (project.nodes || []).length }}</p>
      </div>
      <div class="fc-glass rounded-xl px-4 py-3">
        <p class="text-[11px] text-slate-400">累计 Token</p>
        <p class="mt-0.5 font-mono text-lg font-bold text-white">{{ totalTokens.toLocaleString() }}</p>
      </div>
      <div class="fc-glass rounded-xl px-4 py-3">
        <p class="text-[11px] text-slate-400">预估成本</p>
        <p class="mt-0.5 font-mono text-lg font-bold text-emerald-300">¥{{ totalCost.toFixed(3) }}</p>
      </div>
      <div class="fc-glass rounded-xl px-4 py-3">
        <p class="text-[11px] text-slate-400">沙盒安全等级</p>
        <p class="mt-0.5 text-sm font-semibold text-cyan-300">独立域隔离 · 无外联</p>
      </div>
    </div>

    <!-- 上方：独立安全沙盒预览区 -->
    <section class="mt-6 overflow-hidden rounded-2xl border border-slate-800 bg-slate-900/70">
      <div class="flex flex-wrap items-center justify-between gap-2 border-b border-slate-800 bg-slate-900 px-4 py-2.5">
        <div class="flex items-center gap-2 text-xs">
          <span class="h-2.5 w-2.5 rounded-full bg-emerald-400"></span>
          <span class="font-medium text-slate-200">独立沙盒实时运行视图</span>
          <span class="hidden sm:inline font-mono text-[11px] text-slate-500">
            {{ sandboxSrc }}
          </span>
        </div>

        <div class="flex items-center gap-1.5 text-xs">
          <button
            type="button"
            class="rounded-md px-2.5 py-1 transition-colors"
            :class="viewportMode === 'desktop' ? 'bg-slate-700 text-white' : 'text-slate-400 hover:text-white'"
            @click="viewportMode = 'desktop'"
          >
            桌面视口
          </button>
          <button
            type="button"
            class="rounded-md px-2.5 py-1 transition-colors"
            :class="viewportMode === 'mobile' ? 'bg-slate-700 text-white' : 'text-slate-400 hover:text-white'"
            @click="viewportMode = 'mobile'"
          >
            移动视口
          </button>
          <button
            type="button"
            class="rounded-md border border-slate-700 px-2.5 py-1 text-slate-300 hover:border-cyan-400/50 hover:text-cyan-200 transition-colors"
            @click="reloadSeed += 1"
          >
            ↻ 刷新沙盒
          </button>
        </div>
      </div>

      <div class="flex justify-center bg-slate-950 p-3 sm:p-5">
        <div
          class="overflow-hidden rounded-xl border border-slate-800 bg-slate-900 transition-all duration-200"
          :class="viewportMode === 'mobile' ? 'w-[375px] h-[600px]' : 'w-full h-[500px]'"
        >
          <!-- 安全铁律：严格隔离 iframe 权限，绝不授予主站同源访问能力 -->
          <iframe
            :key="`${activeArtifactId}-${reloadSeed}`"
            :src="sandboxSrc"
            title="ForkCraft 独立安全沙盒预览"
            sandbox="allow-scripts allow-forms allow-popups"
            referrerpolicy="no-referrer"
            class="h-full w-full border-0 bg-slate-950"
          ></iframe>
        </div>
      </div>
    </section>

    <!-- 下方：可折叠过程时间轴（SSR 直出完整对话文本供搜索引擎收录） -->
    <section class="mt-10">
      <div class="flex items-center justify-between">
        <h2 class="text-xl font-bold text-white">生成过程时间轴</h2>
        <span class="text-xs text-slate-400">点击含产物的回复节点可切换上方沙盒版本</span>
      </div>

      <div class="mt-4 space-y-4">
        <article
          v-for="(node, idx) in project.nodes || []"
          :key="node.id"
          class="fc-glass rounded-2xl p-5"
        >
          <div class="flex flex-wrap items-center justify-between gap-2 text-xs">
            <div class="flex items-center gap-2">
              <span
                class="fc-badge"
                :class="
                  node.role === 'user'
                    ? 'bg-indigo-500/20 text-indigo-300'
                    : 'bg-cyan-500/20 text-cyan-300'
                "
              >
                {{ node.role === 'user' ? '用户提示词' : '模型输出' }} #{{ idx + 1 }}
              </span>
              <span v-if="node.model_name" class="font-mono text-slate-300">
                {{ node.model_name }}
              </span>
            </div>

            <div class="flex items-center gap-3 text-slate-400">
              <span v-if="node.est_cost_cny" class="font-mono text-emerald-300">
                ¥{{ node.est_cost_cny.toFixed(3) }}
              </span>
              <button
                v-if="node.artifact_id"
                type="button"
                class="rounded-md border border-cyan-400/30 bg-cyan-400/10 px-2.5 py-0.5 text-cyan-300 hover:bg-cyan-400/20 transition-colors"
                @click="switchToNodeArtifact(node)"
              >
                在沙盒中查看此版本
              </button>
            </div>
          </div>

          <details v-if="node.reasoning" class="mt-3 rounded-lg border border-slate-800 bg-slate-950/70 p-3 text-xs text-slate-400">
            <summary class="cursor-pointer font-medium text-slate-300">查看思维链（Reasoning）</summary>
            <p class="mt-2 whitespace-pre-wrap leading-relaxed">{{ node.reasoning }}</p>
          </details>

          <p class="mt-3 whitespace-pre-wrap text-sm leading-relaxed text-slate-200">
            {{ node.content }}
          </p>
        </article>
      </div>
    </section>

    <!-- 底部合规角标：上游模型名称与官方备案号公示 -->
    <section class="mt-10 rounded-2xl border border-slate-800 bg-slate-900/50 p-5">
      <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
        <div>
          <h3 class="text-sm font-semibold text-slate-200">生成式 AI 模型合规与备案公示</h3>
          <p class="mt-1 text-xs text-slate-400">
            本作品涉及的所有内容由以下上游已备案大模型服务生成，仅作技术演示与对比评测；如发现违规内容请联系平台处理。
          </p>
        </div>
        <span class="shrink-0 rounded-full border border-slate-700 px-3 py-1 text-[11px] text-slate-400">
          内容已启用合规机审守卫
        </span>
      </div>

      <div class="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2">
        <div
          v-for="attr in modelAttributions"
          :key="attr.model_name"
          class="rounded-xl border border-slate-800/90 bg-slate-950/70 px-4 py-3 text-xs"
        >
          <p class="font-mono font-semibold text-cyan-300">{{ attr.model_name }}</p>
          <p class="mt-1 text-slate-400">服务提供方：{{ attr.provider }}</p>
          <p class="mt-0.5 text-slate-500">备案信息：{{ attr.filing_no }}</p>
        </div>
      </div>
    </section>
  </div>
</template>
