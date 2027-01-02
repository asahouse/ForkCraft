<script setup lang="ts">
import { extractMarkdownHeadings } from '~/utils/markdown'
import { formatModelDisplayName } from '~/utils/models'
import { extractEvalScorecards } from '~/utils/evalScores'

interface PublicProjectNode {
  id: string
  parent_id?: string
  branch_label?: string
  role: string
  content: string
  reasoning?: string
  model_provider?: string
  model_name?: string
  model_filing_no?: string
  token_in?: number
  token_out?: number
  cost_credits?: number
  est_cost_cny?: number
  ttft_ms?: number
  latency_ms?: number
  artifact_id?: string
  eval_scores?: Record<string, unknown> | null
  created_at?: string
}

interface PublicArtifact {
  id: string
  artifact_type: string
  title?: string
  source_code?: string
  oss_url?: string
  meta?: Record<string, unknown> | null
  safety_checked?: boolean
  created_at?: string
  sandbox_url?: string
}

interface ModelFiling {
  model_name: string
  model_filing_no?: string
}

interface ModelAttribution {
  model_name: string
  provider?: string
  filing_no?: string
}

interface PublicProject {
  id: string
  slug: string
  title: string
  summary: string
  category: string
  tags?: string[]
  visibility: string
  audit_status?: string
  is_verified?: boolean
  cover_image_url?: string
  default_node_id?: string
  default_artifact_id?: string
  view_count?: number
  fork_count?: number
  is_owner?: boolean
  owner_id?: string
  owner_nickname?: string
  created_at?: string
  updated_at?: string
  nodes?: PublicProjectNode[]
  conversation_nodes?: PublicProjectNode[]
  artifacts?: PublicArtifact[]
  model_filings?: ModelFiling[]
  model_attributions?: ModelAttribution[]
  forked_from?: { slug: string; title: string } | null
}

interface ApiEnvelope<T> {
  code: number
  message?: string
  request_id?: string
  data?: T
}

interface VisibilityResult {
  project_id?: string
  visibility?: string
  audit_status?: string | null
}

type Visibility = 'private' | 'unlisted' | 'public'

const route = useRoute()
const config = useRuntimeConfig()
const requestUrl = useRequestURL()
const requestEvent = useRequestEvent()
const requestHeaders = useRequestHeaders(['cookie'])
const { authUser, openAuthModal } = useAuthModal()

const slug = computed(() => String(route.params.slug || ''))

function buildDetailUrl(): string {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/projects` : `${base}/v1/public/projects`
  return `${prefix}/${encodeURIComponent(slug.value)}`
}

const { data: detailRes, error: detailError, refresh: refreshDetail } = await useAsyncData<ApiEnvelope<PublicProject>>(
  () => `public-project-${slug.value}`,
  () =>
    $fetch<ApiEnvelope<PublicProject>>(buildDetailUrl(), {
      timeout: 4000,
      retry: 0,
      headers: import.meta.server && requestHeaders.cookie ? { cookie: requestHeaders.cookie } : undefined
    }),
  {
    watch: [slug]
  }
)

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

import { DEMO_SOLAR_V1_HTML, DEMO_SOLAR_V2_HTML } from '~/utils/demoSolar'

function buildDemoProject(targetSlug: string): PublicProject | null {
  if (targetSlug === 'solar-system-3d') {
    return {
      id: 'demo-solar-system',
      slug: 'solar-system-3d',
      title: '3D 交互太阳系网页',
      summary: '保留行星轨道动画、拖拽缩放与星尘背景，单文件直接在线运行，可回看两版生成产物。',
      category: 'html_app',
      visibility: 'public',
      audit_status: 'approved',
      is_verified: true,
      cover_image_url: '/covers/solar-system.svg',
      default_node_id: 'demo-n4',
      default_artifact_id: 'demo-solar-v2',
      view_count: 1840,
      fork_count: 126,
      is_owner: false,
      created_at: '2026-12-28T09:00:00Z',
      updated_at: '2026-12-28T09:05:40Z',
      conversation_nodes: [
        {
          id: 'demo-n1',
          branch_label: '主分支',
          role: 'user',
          content:
            '请用单文件 HTML + Canvas 制作一个可拖拽缩放的 3D 太阳系网页，包含太阳与行星公转轨道、悬停标签和深空星尘背景。',
          created_at: '2026-12-28T09:00:00Z'
        },
        {
          id: 'demo-n2',
          branch_label: '主分支',
          role: 'assistant',
          content:
            '已完成初版：搭建 Canvas 渲染循环，绘制太阳、行星轨道与深空背景，并加入基础拖拽旋转与滚轮缩放。',
          reasoning:
            '先确定等距投影的轨道椭圆参数，再按公转周期分配角速度，最后用离屏画布生成星尘纹理降低每帧开销。',
          model_provider: '硅基流动（SiliconFlow）',
          model_name: 'deepseek-ai/DeepSeek-V3',
          model_filing_no: '已完成生成式人工智能服务备案',
          token_in: 420,
          token_out: 1280,
          est_cost_cny: 0.011,
          ttft_ms: 380,
          latency_ms: 5400,
          artifact_id: 'demo-solar-v1',
          created_at: '2026-12-28T09:00:35Z'
        },
        {
          id: 'demo-n3',
          branch_label: '主分支',
          role: 'user',
          content: '再把行星轨道改为可拖拽旋转，并加上星尘粒子背景，手机上也要流畅。',
          created_at: '2026-12-28T09:05:00Z'
        },
        {
          id: 'demo-n4',
          branch_label: '主分支',
          role: 'assistant',
          content:
            '已更新终版：加入惯性拖拽旋转、星尘粒子背景与移动端手指缩放适配，同时限制像素比避免手机掉帧。',
          reasoning:
            '把交互事件统一到 Pointer Events，粒子数量按屏幕宽度分档，渲染时按设备像素比上限 2 缩放。',
          model_provider: '阿里云百炼（Bailian）',
          model_name: 'qwen-max',
          model_filing_no: '已完成生成式人工智能服务备案',
          token_in: 360,
          token_out: 1420,
          est_cost_cny: 0.006,
          ttft_ms: 320,
          latency_ms: 4200,
          artifact_id: 'demo-solar-v2',
          created_at: '2026-12-28T09:05:40Z'
        }
      ],
      artifacts: [
        {
          id: 'demo-solar-v1',
          artifact_type: 'html',
          title: '初版 · 八大行星轨道',
          source_code: DEMO_SOLAR_V1_HTML,
          safety_checked: true,
          created_at: '2026-12-28T09:00:35Z'
        },
        {
          id: 'demo-solar-v2',
          artifact_type: 'html',
          title: '终版 · 拖拽交互与星尘背景',
          source_code: DEMO_SOLAR_V2_HTML,
          safety_checked: true,
          created_at: '2026-12-28T09:05:40Z'
        }
      ],
      model_attributions: [
        {
          model_name: 'deepseek-ai/DeepSeek-V3',
          provider: '硅基流动（SiliconFlow）',
          filing_no: '已完成生成式人工智能服务备案'
        },
        {
          model_name: 'qwen-max',
          provider: '阿里云百炼（Bailian）',
          filing_no: '已完成生成式人工智能服务备案'
        }
      ]
    }
  }

  if (targetSlug === 'sea-ev-market-report') {
    return {
      id: 'demo-sea-ev-report',
      slug: 'sea-ev-market-report',
      title: '新能源出海商业研报',
      summary: '含关键财务指标对比表与区域渗透率分析，支持一键切换历史版本，完整排版便于直接阅读与引用。',
      category: 'doc_report',
      visibility: 'public',
      audit_status: 'approved',
      is_verified: true,
      cover_image_url: '',
      default_node_id: 'demo-report-n2',
      default_artifact_id: 'demo-report-md',
      view_count: 1120,
      fork_count: 53,
      is_owner: false,
      created_at: '2026-12-26T14:20:00Z',
      updated_at: '2026-12-26T14:21:10Z',
      conversation_nodes: [
        {
          id: 'demo-report-n1',
          branch_label: '主分支',
          role: 'user',
          content:
            '请整理一份 2026 年东南亚新能源出海商业研报，包含区域渗透率对比表、主要市场进入策略与关键风险提示，语言简洁面向业务团队。',
          created_at: '2026-12-26T14:20:00Z'
        },
        {
          id: 'demo-report-n2',
          branch_label: '主分支',
          role: 'assistant',
          content:
            '已完成研报正文：覆盖泰国、印尼、马来西亚与越南四个重点市场的渗透率对比、进入模式建议与供应链风险提示。',
          reasoning:
            '先对齐各国最新渗透率与关税政策口径，再用对比表格呈现差异，最后按短期与中期拆解可执行策略。',
          model_provider: '月之暗面（Moonshot AI）',
          model_name: 'moonshot-v1-32k',
          model_filing_no: '已完成生成式人工智能服务备案',
          token_in: 560,
          token_out: 2380,
          est_cost_cny: 0.031,
          ttft_ms: 410,
          latency_ms: 6800,
          artifact_id: 'demo-report-md',
          created_at: '2026-12-26T14:21:10Z'
        }
      ],
      artifacts: [
        {
          id: 'demo-report-md',
          artifact_type: 'markdown',
          title: '2026 东南亚新能源出海研报',
          source_code: [
            '# 2026 东南亚新能源出海研报',
            '',
            '> 核心结论：本地化组装与渠道合作并行的品牌，在关税与物流成本上拥有更稳健的结构优势。',
            '',
            '## 一、市场渗透率对比',
            '',
            '| 市场 | 乘用车渗透率 | 增长驱动 | 进入建议 |',
            '| --- | --- | --- | --- |',
            '| 泰国 | 24% | 本地补贴与皮卡需求 | 优先本地组装 |',
            '| 印尼 | 15% | 镍矿供应链与低价车型 | 绑定本地经销商 |',
            '| 马来西亚 | 19% | 中产换购与充电网络 | 合作建充电站 |',
            '| 越南 | 12% | 城市限摩政策 | 先以进口试水 |',
            '',
            '## 二、关键进入策略',
            '',
            '1. **本地化组装优先**：在泰国与印尼优先落地 CKD 组装，降低整车进口关税影响。',
            '2. **渠道合作先行**：与本地大型经销商集团共建售后网络，缩短用户信任建立周期。',
            '3. **金融方案配套**：联合本地银行推出低首付分期方案，提升首次购车转化率。',
            '',
            '## 三、风险提示',
            '',
            '- 区域补贴政策存在年度调整风险，需保留多国并行布局弹性。',
            '- 充电基础设施密度不均衡，海外售后备件周转周期需提前规划。',
            '',
            '## 四、结论',
            '',
            '建议以泰国和印尼作为首站，用本地化组装与渠道合作建立样板市场，再向周边区域复制。'
          ].join('\n'),
          safety_checked: true,
          created_at: '2026-12-26T14:21:10Z'
        }
      ],
      model_attributions: [
        {
          model_name: 'moonshot-v1-32k',
          provider: '月之暗面（Moonshot AI）',
          filing_no: '已完成生成式人工智能服务备案'
        },
        {
          model_name: 'deepseek-ai/DeepSeek-V3',
          provider: '硅基流动（SiliconFlow）',
          filing_no: '已完成生成式人工智能服务备案'
        }
      ]
    }
  }

  return null
}

const errorStatus = computed(() => {
  const err = detailError.value as { statusCode?: number; status?: number } | null
  return err?.statusCode || err?.status || 0
})
const errorCode = computed(() => (detailError.value ? detailRes.value?.code : undefined))

const actualProject = computed<PublicProject | null>(() => {
  const res = detailRes.value
  if (!res || res.code !== 0 || !res.data) return null
  return res.data
})

const isHardNotFound = computed(() => errorStatus.value === 404 || errorCode.value === 40401)
const hasLoadFailure = computed(() => Boolean(detailError.value) || (!actualProject.value && !isHardNotFound.value))
const demoProject = computed<PublicProject | null>(() => (hasLoadFailure.value ? buildDemoProject(slug.value) : null))
const project = computed<PublicProject | null>(() => actualProject.value || demoProject.value)
const usingDemoFallback = computed(() => !actualProject.value && Boolean(demoProject.value))

const isNotFound = computed(
  () =>
    !project.value &&
    (isHardNotFound.value || (!detailError.value && !detailRes.value?.data))
)
const isUnavailable = computed(() => !project.value && !isNotFound.value)

if (import.meta.server && requestEvent && isNotFound.value) {
  setResponseStatus(requestEvent, 404)
}

const timelineNodes = computed<PublicProjectNode[]>(() => {
  const p = project.value
  if (!p) return []
  const raw = p.conversation_nodes?.length ? p.conversation_nodes : p.nodes || []
  if (raw.length <= 1) return raw

  const idSet = new Set(raw.map((n) => n.id))
  const childrenMap = new Map<string, PublicProjectNode[]>()
  const roots: PublicProjectNode[] = []

  for (const node of raw) {
    const pid = node.parent_id
    if (!pid || !idSet.has(pid)) {
      roots.push(node)
    } else {
      const list = childrenMap.get(pid) || []
      list.push(node)
      childrenMap.set(pid, list)
    }
  }

  const ordered: PublicProjectNode[] = []
  const visited = new Set<string>()
  const visit = (node: PublicProjectNode) => {
    if (visited.has(node.id)) return
    visited.add(node.id)
    ordered.push(node)
    const kids = childrenMap.get(node.id)
    if (kids) {
      for (const kid of kids) visit(kid)
    }
  }

  for (const root of roots) visit(root)
  for (const node of raw) visit(node)
  return ordered
})

const allArtifacts = computed<PublicArtifact[]>(() => project.value?.artifacts || [])

const persistedEvalScores = computed(() => extractEvalScorecards(timelineNodes.value))

function isPlayableArtifact(artifact: PublicArtifact): boolean {
  const type = (artifact.artifact_type || '').toLowerCase()
  return type === 'html' || type === 'svg'
}

function isMarkdownArtifact(artifact: PublicArtifact): boolean {
  const type = (artifact.artifact_type || '').toLowerCase()
  return type === 'markdown' || type === 'mermaid'
}

function artifactSortValue(artifact: PublicArtifact): number {
  if (!artifact.created_at) return 0
  const value = new Date(artifact.created_at).getTime()
  return Number.isNaN(value) ? 0 : value
}

const versionArtifacts = computed<PublicArtifact[]>(() => {
  const p = project.value
  if (!p) return []
  const list = allArtifacts.value
  if (p.category === 'doc_report') {
    return list
      .filter((artifact) => (artifact.artifact_type || '').toLowerCase() === 'markdown')
      .sort((a, b) => artifactSortValue(a) - artifactSortValue(b))
  }
  const playable = list
    .filter((artifact) => isPlayableArtifact(artifact))
    .sort((a, b) => artifactSortValue(a) - artifactSortValue(b))
  if (playable.length) return playable
  return [...list].sort((a, b) => artifactSortValue(a) - artifactSortValue(b))
})

const activeArtifactId = ref('')

function pickInitialArtifactId(p: PublicProject | null): string {
  if (!p) return ''
  const list = p.category === 'doc_report'
    ? (p.artifacts || [])
        .filter((artifact) => (artifact.artifact_type || '').toLowerCase() === 'markdown')
        .sort((a, b) => artifactSortValue(a) - artifactSortValue(b))
    : (() => {
        const playable = (p.artifacts || [])
          .filter((artifact) => isPlayableArtifact(artifact))
          .sort((a, b) => artifactSortValue(a) - artifactSortValue(b))
        if (playable.length) return playable
        return [...(p.artifacts || [])].sort((a, b) => artifactSortValue(a) - artifactSortValue(b))
      })()
  if (list.length) return list[list.length - 1].id
  return p.default_artifact_id || ''
}

watch(
  [() => project.value?.id, () => project.value?.default_artifact_id],
  () => {
    activeArtifactId.value = pickInitialArtifactId(project.value)
  },
  { immediate: true }
)

const activeArtifact = computed<PublicArtifact | null>(() => {
  if (!versionArtifacts.value.length) return null
  return (
    versionArtifacts.value.find((artifact) => artifact.id === activeArtifactId.value) ||
    versionArtifacts.value[versionArtifacts.value.length - 1] ||
    null
  )
})

const activeArtifactIndex = computed(() =>
  versionArtifacts.value.findIndex((artifact) => artifact.id === activeArtifact.value?.id)
)

const sandboxOrigin = computed(() => String(config.public.sandboxOrigin || 'http://sandbox.localhost').replace(/\/+$/, ''))

function resolveArtifactSandboxUrl(artifact: PublicArtifact | null): string {
  if (!artifact) return ''
  if (artifact.sandbox_url) return artifact.sandbox_url
  if (UUID_RE.test(artifact.id)) return `${sandboxOrigin.value}/render/${encodeURIComponent(artifact.id)}`
  return ''
}

const activeSandboxSrc = computed(() => resolveArtifactSandboxUrl(activeArtifact.value))

const activeSandboxSrcdoc = computed(() => {
  const artifact = activeArtifact.value
  if (!artifact) return ''
  if (activeSandboxSrc.value) return ''
  if (!isPlayableArtifact(artifact)) return ''
  const source = artifact.source_code || ''
  return source.trim() ? source : ''
})

const activeArtifactCaption = computed(() => {
  const artifact = activeArtifact.value
  if (!artifact) return ''
  const version = activeArtifactIndex.value >= 0 ? `v${activeArtifactIndex.value + 1}` : ''
  const title = artifact.title || artifact.artifact_type
  return [version, title].filter(Boolean).join(' · ')
})

const activeMarkdownSource = computed(() => {
  const artifact = activeArtifact.value
  if (!artifact) return ''
  if (isMarkdownArtifact(artifact) && artifact.source_code) {
    if (artifact.artifact_type.toLowerCase() === 'mermaid') {
      return '```mermaid\n' + artifact.source_code + '\n```'
    }
    return artifact.source_code
  }
  return ''
})

const reportMarkdown = computed(() => {
  const p = project.value
  if (!p) return ''
  const active = activeArtifact.value
  if (active) {
    if (isMarkdownArtifact(active) && activeMarkdownSource.value) return activeMarkdownSource.value
    if (p.category !== 'doc_report' && active.source_code && active.source_code.trim()) {
      return active.source_code
    }
  }
  if (p.category === 'doc_report') {
    const markdownArtifact = p.artifacts?.find(
      (artifact) => (artifact.artifact_type || '').toLowerCase() === 'markdown' && artifact.source_code
    )
    if (markdownArtifact?.source_code) return markdownArtifact.source_code
  }
  const lastAssistant = [...timelineNodes.value].reverse().find((node) => node.role === 'assistant' && node.content)
  return lastAssistant?.content || p.summary || ''
})

const reportHeadings = computed(() => extractMarkdownHeadings(reportMarkdown.value))

const activeImageUrl = computed(() => {
  const artifact = activeArtifact.value
  if (!artifact || artifact.artifact_type.toLowerCase() !== 'image') return ''
  return artifact.oss_url || artifact.sandbox_url || ''
})

const isDocReport = computed(() => project.value?.category === 'doc_report')

const activeArtifactMode = computed<'sandbox' | 'markdown' | 'image' | 'empty'>(() => {
  if (!project.value) return 'empty'
  if (isDocReport.value) return reportMarkdown.value ? 'markdown' : 'empty'
  const artifact = activeArtifact.value
  if (!artifact) return 'empty'
  if (isPlayableArtifact(artifact)) return 'sandbox'
  if (isMarkdownArtifact(artifact)) return 'markdown'
  if ((artifact.artifact_type || '').toLowerCase() === 'image') return activeImageUrl.value ? 'image' : 'empty'
  return artifact.source_code || artifact.sandbox_url ? 'markdown' : 'empty'
})

function selectArtifact(artifactId?: string) {
  if (!artifactId) return
  if (!allArtifacts.value.some((artifact) => artifact.id === artifactId)) return
  activeArtifactId.value = artifactId
}

function toggleNodeArtifact(artifactId?: string) {
  if (!artifactId) return
  if (!allArtifacts.value.some((artifact) => artifact.id === artifactId)) return
  if (activeArtifactId.value === artifactId) {
    if (artifactId === latestArtifactId.value) return
    activeArtifactId.value = latestArtifactId.value
    return
  }
  activeArtifactId.value = artifactId
}

function nodeCanShowArtifact(node: PublicProjectNode): boolean {
  if (!node.artifact_id) return false
  return allArtifacts.value.some((artifact) => artifact.id === node.artifact_id)
}

function isActiveNodeArtifact(node: PublicProjectNode): boolean {
  return Boolean(node.artifact_id && node.artifact_id === activeArtifactId.value)
}

const latestArtifactId = computed(() => pickInitialArtifactId(project.value))

function isDefaultLatestNodeArtifact(node: PublicProjectNode): boolean {
  return Boolean(node.artifact_id && node.artifact_id === latestArtifactId.value)
}

const totalTokens = computed(() =>
  timelineNodes.value.reduce((sum, node) => sum + (node.token_in || 0) + (node.token_out || 0), 0)
)

const totalCostCNY = computed(() =>
  timelineNodes.value.reduce((sum, node) => sum + Number(node.est_cost_cny || 0), 0)
)

interface RichContentInfo {
  kind: 'html' | 'markdown'
  title: string
  content: string
  introText: string
  sandboxUrl: string
  lines: number
  chars: number
}

const roModal = ref<{
  open: boolean
  mode: 'html' | 'markdown'
  title: string
  content: string
  sandboxUrl: string
}>({
  open: false,
  mode: 'html',
  title: '',
  content: '',
  sandboxUrl: ''
})

function findLinkedArtifact(node: PublicProjectNode): PublicArtifact | null {
  if (!node.artifact_id) return null
  return allArtifacts.value.find((a) => a.id === node.artifact_id) || null
}

function detectNodeRichContent(node: PublicProjectNode): RichContentInfo | null {
  if (node.role !== 'assistant') return null
  const raw = node.content || ''
  const linked = findLinkedArtifact(node)
  const linkedType = (linked?.artifact_type || '').toLowerCase()

  const hasHtmlFence = /```html\b/i.test(raw)
  const hasHtmlDoc = /<!doctype\s+html|<html[\s>]/i.test(raw)

  if (linkedType === 'html' || linkedType === 'svg' || hasHtmlFence || hasHtmlDoc) {
    let fullHtml = linked?.source_code || ''
    let introText = ''
    if (hasHtmlFence) {
      const idx = raw.search(/```html\b/i)
      introText = raw.slice(0, idx).trim()
      if (!fullHtml) {
        const m = raw.match(/```html\s*([\s\S]*?)```/i)
        fullHtml = m ? m[1].trim() : raw.slice(idx).replace(/^```html\s*/i, '').trim()
      }
    } else if (hasHtmlDoc) {
      const idx = raw.search(/<!doctype\s+html|<html[\s>]/i)
      introText = raw.slice(0, idx).trim()
      if (!fullHtml) fullHtml = raw.slice(idx).trim()
    } else {
      introText = raw.trim()
    }
    if (!fullHtml) fullHtml = raw
    return {
      kind: 'html',
      title: linked?.title || 'HTML 产物源码',
      content: fullHtml,
      introText,
      sandboxUrl: resolveArtifactSandboxUrl(linked || null),
      lines: fullHtml.split(/\r?\n/).length,
      chars: fullHtml.length
    }
  }

  const hasMdHeading = /^#{1,3}\s+\S/m.test(raw)
  const hasMdTable = /\n\|.+\|\n\|[\s:-]+\|/.test(raw)

  if (linkedType === 'markdown' || linkedType === 'mermaid' || hasMdHeading || hasMdTable) {
    const fullMd = linked?.source_code || raw
    let introText = ''
    const firstHeadingIdx = raw.search(/^#{1,3}\s+\S/m)
    if (firstHeadingIdx > 0) {
      introText = raw.slice(0, firstHeadingIdx).trim()
    } else if (linked?.source_code && raw.length <= 240) {
      introText = raw.trim()
    } else if (firstHeadingIdx === -1 && linked?.source_code) {
      introText = raw.trim()
    }
    return {
      kind: 'markdown',
      title: linked?.title || 'Markdown 文档',
      content: fullMd,
      introText,
      sandboxUrl: '',
      lines: fullMd.split(/\r?\n/).length,
      chars: fullMd.length
    }
  }

  return null
}

function openRichContent(info: RichContentInfo) {
  roModal.value = {
    open: true,
    mode: info.kind,
    title: info.title,
    content: info.content,
    sandboxUrl: info.sandboxUrl
  }
}

function closeRichModal() {
  roModal.value.open = false
}

function nodeTokenTotal(node: PublicProjectNode): number {
  return (node.token_in || 0) + (node.token_out || 0)
}

function formatDateTime(iso?: string): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  const year = date.getUTCFullYear()
  const month = String(date.getUTCMonth() + 1).padStart(2, '0')
  const day = String(date.getUTCDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

function formatLatency(ms?: number): string {
  if (!ms || ms <= 0) return ''
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

function categoryLabel(category?: string): string {
  switch (category) {
    case 'html_app':
      return '可运行网页 / 小游戏'
    case 'doc_report':
      return '商业研报 / 图文'
    case 'image_gallery':
      return '图文对比画廊'
    default:
      return 'AI 作品'
  }
}

const visibilityLabels: Record<string, string> = {
  private: '私有（仅自己可见）',
  unlisted: '仅链接可见',
  public: '公开'
}

function visibilityLabel(value?: string): string {
  if (!value) return '—'
  return visibilityLabels[value] || value
}

const modelDisclosures = computed<ModelAttribution[]>(() => {
  const p = project.value
  if (!p) return []
  if (p.model_attributions?.length) {
    return p.model_attributions.map((item) => ({
      model_name: item.model_name,
      provider: item.provider || '已备案上游模型渠道',
      filing_no: item.filing_no || '由上游模型服务商依法合规提供'
    }))
  }
  if (p.model_filings?.length) {
    return p.model_filings.map((item) => ({
      model_name: item.model_name,
      provider: '已备案上游模型渠道',
      filing_no: item.model_filing_no || '由上游模型服务商依法合规提供'
    }))
  }
  const seen = new Map<string, ModelAttribution>()
  for (const node of timelineNodes.value) {
    if (!node.model_name || seen.has(node.model_name)) continue
    seen.set(node.model_name, {
      model_name: node.model_name,
      provider: node.model_provider || '已备案上游模型渠道',
      filing_no: node.model_filing_no || '由上游模型服务商依法合规提供'
    })
  }
  return Array.from(seen.values())
})

const primaryModelName = computed(() => {
  const assistant = timelineNodes.value.find((node) => node.role === 'assistant' && node.model_name)
  return assistant?.model_name || modelDisclosures.value[0]?.model_name || '未标注模型'
})

const visibility = ref<Visibility>('private')
const savingVisibility = ref(false)
const visibilityMessage = ref('')
const visibilityTone = ref<'success' | 'error' | ''>('')
const needsRedactionFix = ref(false)
const redacting = ref(false)

watch(
  () => project.value?.id,
  () => {
    const raw = (project.value?.visibility || 'private') as Visibility
    visibility.value = raw === 'public' || raw === 'unlisted' ? raw : 'private'
    visibilityMessage.value = ''
    visibilityTone.value = ''
    needsRedactionFix.value = false
  },
  { immediate: true }
)

function onVisibilityChange(event: Event) {
  const selectEl = event.target as HTMLSelectElement
  const next = selectEl.value as Visibility
  if (next === visibility.value) return
  patchVisibility(next, selectEl)
}

async function patchVisibility(next: Visibility, selectEl: HTMLSelectElement | null) {
  const p = project.value
  if (!p || savingVisibility.value) return
  const prev = visibility.value
  savingVisibility.value = true
  visibilityMessage.value = ''
  visibilityTone.value = ''
  needsRedactionFix.value = false

  const resetSelect = () => {
    visibility.value = prev
    if (selectEl) selectEl.value = prev
  }

  try {
    const base = String(config.public.apiBase || '/api').replace(/\/+$/, '')
    const response = await fetch(`${base}/v1/projects/${encodeURIComponent(p.id)}/visibility`, {
      method: 'PATCH',
      credentials: 'include',
      headers: {
        'Content-Type': 'application/json',
        Accept: 'application/json'
      },
      body: JSON.stringify({ visibility: next })
    })

    let body: ApiEnvelope<VisibilityResult> | null = null
    try {
      body = (await response.json()) as ApiEnvelope<VisibilityResult>
    } catch {
      body = null
    }

    if (response.ok && (!body || body.code === 0)) {
      visibility.value = next
      if (selectEl) selectEl.value = next
      const auditStatus = body?.data?.audit_status
      if (next === 'public') {
        visibilityMessage.value =
          auditStatus === 'approved'
            ? '已设为公开，作品将在发现页展示。'
            : '已设为公开，内容审核通过后将在发现页展示。'
      } else if (next === 'unlisted') {
        visibilityMessage.value = '已设为仅链接可见，持有链接的人可以访问。'
      } else {
        visibilityMessage.value = '已设为私有，仅你自己可见。'
      }
      visibilityTone.value = 'success'
      return
    }

    const code = body?.code
    if (code === 40101 || response.status === 401) {
      resetSelect()
      visibilityMessage.value = '请先登录后再修改作品可见性。'
      visibilityTone.value = 'error'
      openAuthModal()
      return
    }

    if (code === 40002) {
      resetSelect()
      needsRedactionFix.value = true
      const rawCategories = (body?.data as { categories?: unknown } | undefined)?.categories
      const categoryText = Array.isArray(rawCategories)
        ? rawCategories.filter((item): item is string => typeof item === 'string').join('、')
        : ''
      visibilityMessage.value = categoryText
        ? `检测到未脱敏的高危信息（${categoryText}），请先处理后再切换可见性。`
        : '检测到未脱敏的高危信息，请先处理后再切换可见性。'
      visibilityTone.value = 'error'
      return
    }

    if (code === 40301) {
      resetSelect()
      visibilityMessage.value = '内容审核未通过，暂时无法公开该作品。'
      visibilityTone.value = 'error'
      return
    }

    resetSelect()
    visibilityMessage.value = body?.message || '修改失败，请稍后重试。'
    visibilityTone.value = 'error'
  } catch {
    resetSelect()
    visibilityMessage.value = '网络异常，修改失败，请稍后重试。'
    visibilityTone.value = 'error'
  } finally {
    savingVisibility.value = false
  }
}

async function redactAndRepublish() {
  const p = project.value
  if (!p || redacting.value || savingVisibility.value) return
  redacting.value = true
  try {
    const response = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(p.id)}/redact`, {
      method: 'POST',
      credentials: 'include',
      headers: { Accept: 'application/json' }
    })
    const body = (await response.json().catch(() => null)) as ApiEnvelope<{ redacted_count?: number }> | null
    if (response.status === 401 || body?.code === 40101) {
      visibilityMessage.value = '请先登录后再执行脱敏。'
      visibilityTone.value = 'error'
      openAuthModal()
      return
    }
    if (response.ok && body?.code === 0) {
      needsRedactionFix.value = false
      const count = Number(body.data?.redacted_count) || 0
      await patchVisibility('public', null)
      if (visibilityTone.value === 'success') {
        visibilityMessage.value = `已自动脱敏 ${count} 处敏感信息。${visibilityMessage.value}`
      }
      return
    }
    visibilityMessage.value = body?.message || '脱敏失败，请稍后重试。'
    visibilityTone.value = 'error'
  } catch {
    visibilityMessage.value = '网络异常，脱敏失败，请稍后重试。'
    visibilityTone.value = 'error'
  } finally {
    redacting.value = false
  }
}

const forking = ref(false)
const forkError = ref('')
const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

const favorited = ref(false)
const favoriteCount = ref(0)
const togglingFavorite = ref(false)

async function loadFavoriteState(projectId: string) {
  if (import.meta.server) return
  if (!UUID_RE.test(projectId)) {
    favorited.value = false
    favoriteCount.value = 0
    return
  }
  try {
    const response = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(projectId)}/favorite`, {
      credentials: 'include',
      headers: { Accept: 'application/json' }
    })
    const body = (await response.json().catch(() => null)) as
      | ApiEnvelope<{ favorited?: boolean; is_favorited?: boolean; count?: number; favorite_count?: number; favoriteCount?: number }>
      | null
    if (response.ok && body?.code === 0 && body.data) {
      favorited.value = Boolean(body.data.favorited ?? body.data.is_favorited ?? false)
      const count = body.data.count ?? body.data.favorite_count ?? body.data.favoriteCount
      favoriteCount.value = Number(count) || 0
    }
  } catch {
    // 未登录或网络异常时保持默认未收藏状态
  }
}

watch(
  () => project.value?.id,
  (id) => {
    if (id) void loadFavoriteState(id)
  },
  { immediate: true }
)

const favoriteFeedback = ref('')

watch(authUser, (user, prevUser) => {
  if (user && !prevUser) {
    void refreshDetail()
    if (project.value?.id && !togglingFavorite.value) void loadFavoriteState(project.value.id)
  } else if (!user && prevUser) {
    favorited.value = false
  }
})

async function handleToggleFavorite() {
  if (togglingFavorite.value) return
  favoriteFeedback.value = ''
  const p = project.value
  if (!p || usingDemoFallback.value || !UUID_RE.test(p.id || '')) {
    favoriteFeedback.value = '示例作品暂不支持收藏，可浏览社区公开作品进行收藏。'
    return
  }
  if (!authUser.value) {
    openAuthModal({
      reason: '登录后即可收藏该作品，随时在「我的作品 → 我的收藏」回看。',
      onSuccess: () => {
        void handleToggleFavorite()
      }
    })
    return
  }
  togglingFavorite.value = true
  try {
    const response = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(p.id)}/favorite`, {
      method: 'POST',
      credentials: 'include',
      headers: { Accept: 'application/json' }
    })
    const body = (await response.json().catch(() => null)) as
      | ApiEnvelope<{ favorited?: boolean; is_favorited?: boolean; count?: number; favorite_count?: number; favoriteCount?: number }>
      | null
    if (response.status === 401 || body?.code === 40101) {
      openAuthModal({
        reason: '登录状态已过期，重新登录后将自动完成收藏。',
        onSuccess: () => {
          void handleToggleFavorite()
        }
      })
      return
    }
    if (response.ok && body?.code === 0) {
      const data = body.data || {}
      const nextFavorited = typeof data.favorited === 'boolean'
        ? data.favorited
        : typeof data.is_favorited === 'boolean'
          ? data.is_favorited
          : !favorited.value
      favorited.value = nextFavorited
      const nextCount = data.count ?? data.favorite_count ?? data.favoriteCount
      if (nextCount !== undefined) {
        favoriteCount.value = Number(nextCount) || 0
      } else {
        favoriteCount.value = Math.max(0, favoriteCount.value + (nextFavorited ? 1 : -1))
      }
    } else {
      favoriteFeedback.value = body?.message || '收藏操作失败，请稍后重试。'
    }
  } catch {
    favoriteFeedback.value = '网络异常，收藏操作暂未生效，请稍后重试。'
  } finally {
    togglingFavorite.value = false
  }
}

const showEmbed = ref(false)
const copiedEmbed = ref(false)
let embedCopyTimer: ReturnType<typeof setTimeout> | null = null

const embedCode = computed(() => {
  if (activeArtifactMode.value !== 'sandbox') return ''
  const src = activeSandboxSrc.value
  if (!src) return ''
  return `<iframe src="${src}" sandbox="allow-scripts" width="100%" height="520" frameborder="0" loading="lazy"></iframe>`
})

async function copyEmbedCode() {
  if (!embedCode.value || typeof navigator === 'undefined' || !navigator.clipboard) return
  try {
    await navigator.clipboard.writeText(embedCode.value)
    copiedEmbed.value = true
    if (embedCopyTimer) clearTimeout(embedCopyTimer)
    embedCopyTimer = setTimeout(() => {
      copiedEmbed.value = false
      embedCopyTimer = null
    }, 1800)
  } catch {
    copiedEmbed.value = false
  }
}

async function handleFork(fromNodeId?: string) {
  if (forking.value) return
  const forkFrom = typeof fromNodeId === 'string' && UUID_RE.test(fromNodeId) ? fromNodeId : ''
  const p = project.value
  if (usingDemoFallback.value || !p || !UUID_RE.test(p.id || '')) {
    await navigateTo('/studio/demo')
    return
  }
  if (!authUser.value) {
    openAuthModal({
      reason: '登录后将自动复刻该作品到你的空间，并进入对比实验室换模型测试。',
      onSuccess: () => {
        void handleFork(forkFrom)
      }
    })
    return
  }
  forking.value = true
  forkError.value = ''
  try {
    const base = String(config.public.apiBase || '/api').replace(/\/+$/, '')
    const response = await fetch(`${base}/v1/projects/${encodeURIComponent(p.id)}/fork`, {
      method: 'POST',
      credentials: 'include',
      headers: forkFrom
        ? { Accept: 'application/json', 'Content-Type': 'application/json' }
        : { Accept: 'application/json' },
      body: forkFrom ? JSON.stringify({ from_node_id: forkFrom }) : undefined
    })
    let body: ApiEnvelope<{ project_id?: string }> | null = null
    try {
      body = (await response.json()) as ApiEnvelope<{ project_id?: string }>
    } catch {
      body = null
    }
    if (response.status === 401 || body?.code === 40101) {
      openAuthModal({
        reason: '登录状态已过期，重新登录后将自动完成复刻。',
        onSuccess: () => {
          void handleFork(forkFrom)
        }
      })
      return
    }
    if (response.ok && body?.code === 0 && body.data?.project_id) {
      await navigateTo(`/studio/${encodeURIComponent(body.data.project_id)}`)
      return
    }
    forkError.value = body?.message || '复刻失败，请稍后重试。'
  } catch {
    forkError.value = '网络异常，复刻失败，请稍后重试。'
  } finally {
    forking.value = false
  }
}

const reportOpen = ref(false)
const reportReason = ref('侵权或抄袭')
const reportDetail = ref('')
const copiedReportLink = ref(false)
const reportReasons = ['侵权或抄袭', '违规或有害内容', '泄露个人隐私', '虚假误导信息', '其他问题']

const reportLink = computed(() => {
  const origin = requestUrl.origin
  return `${origin}/p/${encodeURIComponent(project.value?.slug || slug.value)}`
})

const reportMailto = computed(() => {
  const title = project.value?.title || slug.value
  const subject = encodeURIComponent(`举报作品：${title}`)
  const body = encodeURIComponent(
    `作品链接：${reportLink.value}\n举报类型：${reportReason.value}\n补充说明：${reportDetail.value || '（无）'}`
  )
  return `mailto:report@forkcraft.ai?subject=${subject}&body=${body}`
})

async function copyReportLink() {
  try {
    await navigator.clipboard.writeText(reportLink.value)
    copiedReportLink.value = true
    setTimeout(() => {
      copiedReportLink.value = false
    }, 1800)
  } catch {
    copiedReportLink.value = false
  }
}

const stageRef = ref<HTMLElement | null>(null)
const isStageFullscreen = ref(false)
const copiedPromptNodeId = ref('')
let promptCopyTimer: ReturnType<typeof setTimeout> | null = null

function syncStageFullscreen() {
  if (typeof document === 'undefined') return
  isStageFullscreen.value = Boolean(stageRef.value && document.fullscreenElement === stageRef.value)
}

async function toggleStageFullscreen() {
  if (typeof document === 'undefined') return
  try {
    if (document.fullscreenElement) {
      await document.exitFullscreen()
      return
    }
    const stage = stageRef.value
    if (!stage || typeof stage.requestFullscreen !== 'function') return
    await stage.requestFullscreen()
  } catch {
    syncStageFullscreen()
  }
}

async function copyPrompt(node: PublicProjectNode) {
  if (typeof navigator === 'undefined' || !navigator.clipboard) return
  try {
    await navigator.clipboard.writeText(node.content || '')
    copiedPromptNodeId.value = node.id
    if (promptCopyTimer) clearTimeout(promptCopyTimer)
    promptCopyTimer = setTimeout(() => {
      if (copiedPromptNodeId.value === node.id) copiedPromptNodeId.value = ''
      promptCopyTimer = null
    }, 1800)
  } catch {
    copiedPromptNodeId.value = ''
  }
}

onMounted(() => {
  if (typeof document === 'undefined') return
  document.addEventListener('fullscreenchange', syncStageFullscreen)
})

onBeforeUnmount(() => {
  if (typeof document !== 'undefined') {
    document.removeEventListener('fullscreenchange', syncStageFullscreen)
  }
  if (promptCopyTimer) {
    clearTimeout(promptCopyTimer)
    promptCopyTimer = null
  }
  if (embedCopyTimer) {
    clearTimeout(embedCopyTimer)
    embedCopyTimer = null
  }
})

const defaultOgImage = new URL('/covers/solar-system.svg', requestUrl.origin).toString()
const seoTitle = computed(() => (project.value ? `${project.value.title} — ForkCraft 作品展示` : '作品未找到 — ForkCraft'))
const seoDescription = computed(
  () => project.value?.summary || '浏览 ForkCraft 复刻工坊上的可运行 AI 作品与结构化研报。'
)
const seoOgImage = computed(() => {
  const cover = project.value?.cover_image_url
  if (!cover) return defaultOgImage
  try {
    return new URL(cover, requestUrl.origin).toString()
  } catch {
    return defaultOgImage
  }
})

useSeoMeta({
  title: () => seoTitle.value,
  description: () => seoDescription.value,
  ogTitle: () => (project.value?.title || seoTitle.value),
  ogDescription: () => seoDescription.value,
  ogImage: () => seoOgImage.value,
  ogType: 'article',
  twitterCard: 'summary_large_image',
  twitterTitle: () => (project.value?.title || seoTitle.value),
  twitterDescription: () => seoDescription.value,
  robots: () => (project.value ? 'index,follow' : 'noindex,follow')
})
</script>

<template>
  <div class="fc-detail-backdrop">
    <div v-if="!project" class="fc-detail-sheet fc-notfound">
      <span class="fc-num text-[48px] font-black leading-none text-[#D0D4DA]">{{ isNotFound ? '404' : '···' }}</span>
      <h1 class="text-xl font-black text-[#222222]">
        {{ isNotFound ? '作品不存在或尚未公开' : '作品暂时无法加载' }}
      </h1>
      <p class="max-w-[420px] text-sm leading-relaxed text-[#606060]">
        {{
          isNotFound
            ? '该作品可能已被设为私有、已删除，或访问链接有误。'
            : '服务暂时不太稳定，请稍后重试，或先返回发现页看看其他作品。'
        }}
      </p>
      <div class="mt-2 flex flex-wrap items-center justify-center gap-2">
        <button
          v-if="isNotFound && !authUser"
          type="button"
          class="fc-btn fc-btn-primary px-4 py-2 text-sm"
          @click="openAuthModal({ reason: '如果这是私有作品链接，登录后即可立即查看。', onSuccess: () => void refreshDetail() })"
        >
          登录账号查看
        </button>
        <button
          v-if="isUnavailable"
          type="button"
          class="fc-btn fc-btn-primary px-4 py-2 text-sm"
          @click="refreshDetail()"
        >
          重新加载
        </button>
        <NuxtLink to="/" class="fc-btn fc-btn-secondary px-4 py-2 text-sm">返回发现页</NuxtLink>
      </div>
    </div>

    <div v-else class="fc-detail-sheet">
      <div class="detail-toolbar">
        <NuxtLink to="/" class="inline-flex items-center gap-1.5 text-xs font-semibold text-[#52525B] transition-colors hover:text-[#18181B]">
          <span aria-hidden="true">←</span>
          <span>发现作品</span>
        </NuxtLink>
        <div class="flex flex-wrap items-center gap-2">
          <span class="fc-badge bg-[#F2F1ED] text-[#52525B]">{{ categoryLabel(project.category) }}</span>
          <span
            v-if="usingDemoFallback"
            class="fc-badge bg-[#FEF3C7] text-[#92400E]"
          >
            示例作品
          </span>
          <template v-if="activeArtifactMode === 'sandbox'">
            <button
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm"
              :aria-pressed="isStageFullscreen"
              @click="toggleStageFullscreen"
            >
              {{ isStageFullscreen ? '退出全屏' : '全屏' }}
            </button>
            <button
              v-if="activeSandboxSrc"
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm"
              :aria-expanded="showEmbed"
              @click="showEmbed = !showEmbed"
            >
              嵌入
            </button>
          </template>
        </div>
      </div>

      <div v-if="showEmbed && embedCode" class="embed-panel">
        <p class="text-[11.5px] font-bold text-[#606060]">
          嵌入代码（仅允许脚本执行，作品在独立沙箱域名中隔离渲染）
        </p>
        <div class="mt-1.5 flex flex-wrap items-center gap-2">
          <input
            readonly
            :value="embedCode"
            class="fc-input min-w-0 flex-1 text-xs"
            aria-label="嵌入代码"
            @focus="($event.target as HTMLInputElement).select()"
          />
          <button
            type="button"
            class="fc-btn fc-btn-primary shrink-0 px-3 py-1.5 text-xs"
            @click="copyEmbedCode"
          >
            {{ copiedEmbed ? '已复制' : '复制嵌入代码' }}
          </button>
        </div>
      </div>

      <div ref="stageRef" class="detail-stage">
        <SandboxFrame
          v-if="activeArtifactMode === 'sandbox'"
          :src="activeSandboxSrc"
          :srcdoc="activeSandboxSrcdoc"
          :title="`${project.title} 在线预览`"
          :caption="activeArtifactCaption"
        />

        <section v-else-if="activeArtifactMode === 'markdown'" class="report-stage">
          <details v-if="reportHeadings.length" class="report-toc-mobile md:hidden">
            <summary class="cursor-pointer select-none text-xs font-semibold text-[#52525B]">目录（{{ reportHeadings.length }} 节）</summary>
            <ul class="mt-2.5 flex flex-col gap-1.5 pl-1">
              <li
                v-for="heading in reportHeadings"
                :key="`m-${heading.id}`"
                :class="{ 'pl-3': heading.level === 2 }"
              >
                <a :href="`#${heading.id}`" class="report-toc-link">{{ heading.text }}</a>
              </li>
            </ul>
          </details>
          <aside v-if="reportHeadings.length" class="report-toc hidden md:block" aria-label="文档目录">
            <p class="report-toc-title">目录</p>
            <ul class="report-toc-list">
              <li
                v-for="heading in reportHeadings"
                :key="heading.id"
                :class="{ 'pl-3': heading.level === 2 }"
              >
                <a :href="`#${heading.id}`" class="report-toc-link">{{ heading.text }}</a>
              </li>
            </ul>
          </aside>
          <div class="report-body">
            <SafeMarkdown :source="reportMarkdown" />
          </div>
        </section>

        <section v-else-if="activeArtifactMode === 'image'" class="bg-[#F9F9F9] p-5">
          <div class="flex justify-center overflow-hidden rounded-[3px] border border-[#E8E8E8] bg-white p-3">
            <img
              :src="activeImageUrl"
              :alt="project.title"
              class="max-h-[560px] max-w-full object-contain"
              loading="lazy"
              decoding="async"
            />
          </div>
        </section>

        <section v-else class="flex flex-col items-center justify-center gap-2 bg-[#F9F9F9] px-6 py-14 text-center">
          <p class="text-sm font-semibold text-[#222222]">该作品暂无可展示的预览内容</p>
          <p class="text-xs text-[#858585]">你可以在下方查看完整对话过程与作品信息。</p>
        </section>

        <div v-if="versionArtifacts.length" class="version-bar">
          <span class="shrink-0 text-[11.5px] font-bold text-[#858585]">版本时间轴</span>
          <div class="flex flex-wrap items-center gap-1.5">
            <button
              v-for="(artifact, index) in versionArtifacts"
              :key="artifact.id"
              type="button"
              class="version-pill"
              :class="{ active: artifact.id === activeArtifactId }"
              :aria-pressed="artifact.id === activeArtifactId"
              @click="selectArtifact(artifact.id)"
            >
              <span class="fc-num font-bold">v{{ index + 1 }}</span>
              <span class="max-w-[180px] truncate">{{ artifact.title || '生成版本' }}</span>
            </button>
          </div>
        </div>
      </div>

      <div class="detail-content">
        <div class="min-w-0">
          <section class="detail-main-head">
            <div class="flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-[#8A8A93]">
              <NuxtLink
                v-if="project.owner_id"
                :to="'/u/' + project.owner_id"
                class="font-semibold text-[#52525B] transition-colors hover:text-[#E5484D] hover:underline"
              >{{ project.owner_nickname || '创作者' }}</NuxtLink>
              <span class="fc-num">发布于 {{ formatDateTime(project.created_at) }}</span>
              <span v-if="project.is_verified" class="inline-flex items-center gap-1 font-medium text-[#15803D]">
                <span class="h-1.5 w-1.5 rounded-full bg-[#22C55E]" aria-hidden="true"></span>
                已实测对比
              </span>
            </div>
            <h1 class="mt-2 text-[24px] font-bold leading-[1.32] tracking-tight text-[#18181B]">
              {{ project.title }}
            </h1>
            <p v-if="project.forked_from?.slug" class="mt-1.5 text-xs text-[#8A8A93]">
              复刻自 <NuxtLink
                :to="'/p/' + project.forked_from.slug"
                class="font-semibold text-[#52525B] underline-offset-2 hover:text-[#E5484D] hover:underline"
              >{{ project.forked_from.title }}</NuxtLink>
            </p>
            <p v-if="project.summary" class="mt-2.5 max-w-[640px] text-sm leading-relaxed text-[#52525B]">
              {{ project.summary }}
            </p>
            <div class="mt-4 flex flex-wrap items-center gap-3">
              <button
                type="button"
                class="fc-btn fc-btn-primary px-4 py-2 text-sm disabled:cursor-not-allowed disabled:opacity-60"
                :disabled="forking"
                @click="handleFork()"
              >
                <svg class="h-4 w-4" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <circle cx="5" cy="3.5" r="1.5" />
                  <circle cx="11" cy="3.5" r="1.5" />
                  <circle cx="8" cy="12.5" r="1.5" />
                  <path d="M5 5v1.5a2.5 2.5 0 0 0 2.5 2.5h1A2.5 2.5 0 0 0 11 6.5V5M8 9v2" />
                </svg>
                <span>{{ forking ? '正在复刻…' : '复刻并换模型对比' }}</span>
              </button>
              <button
                type="button"
                class="fc-btn fc-btn-secondary px-4 py-2 text-sm disabled:cursor-not-allowed disabled:opacity-60"
                :class="{ 'favorite-btn-active': favorited }"
                :disabled="togglingFavorite"
                :aria-pressed="favorited"
                @click="handleToggleFavorite"
              >
                <svg class="h-3.5 w-3.5" viewBox="0 0 16 16" :fill="favorited ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M3.5 2.5h9a1 1 0 0 1 1 1v10.5l-5.5-3.2L2.5 14V3.5a1 1 0 0 1 1-1z" />
                </svg>
                <span>{{ favorited ? '已收藏' : '收藏' }}</span>
                <span v-if="favoriteCount > 0" class="fc-num ml-0.5">{{ favoriteCount }}</span>
              </button>
              <NuxtLink
                v-if="project.is_owner && UUID_RE.test(project.id || '')"
                :to="`/studio/${encodeURIComponent(project.id)}`"
                class="fc-btn fc-btn-secondary px-4 py-2 text-sm"
              >
                进入对比实验室
              </NuxtLink>
              <span v-if="forkError || favoriteFeedback" class="text-xs text-[#DC2626]" role="status">{{ forkError || favoriteFeedback }}</span>
              <span class="inline-flex items-center gap-1.5 text-xs text-[#8A8A93]">
                <span>使用模型</span>
                <ModelCostBadge :model-name="primaryModelName" :cost="totalCostCNY" size="md" />
              </span>
            </div>
          </section>

          <section class="mt-7">
            <div class="mb-3 flex items-center justify-between gap-2">
              <h2 class="text-sm font-bold text-[#18181B]">创作对话</h2>
              <span class="fc-num text-xs text-[#8A8A93]">
                {{ timelineNodes.length }} 轮对话<template v-if="totalTokens > 0">，{{ totalTokens.toLocaleString() }} Token</template>
              </span>
            </div>

            <div v-if="timelineNodes.length" class="flex flex-col gap-3">
              <article
                v-for="node in timelineNodes"
                :key="node.id"
                class="turn-card"
                :class="{
                  'turn-card-active': node.role === 'assistant' && isActiveNodeArtifact(node),
                  'turn-card-user': node.role === 'user'
                }"
              >
                <header class="flex flex-wrap items-center justify-between gap-2">
                  <div class="flex flex-wrap items-center gap-1.5">
                    <span
                      class="fc-badge"
                      :class="
                        node.role === 'user'
                          ? 'bg-[#F2F1ED] text-[#52525B]'
                          : node.role === 'system'
                            ? 'bg-[#EEF2F6] text-[#475569]'
                            : 'bg-[#FFF1F2] text-[#BE123C]'
                      "
                    >
                      {{ node.role === 'user' ? '我' : node.role === 'assistant' ? '模型回复' : 'System Prompt' }}
                    </span>
                    <span
                      v-if="node.branch_label && node.branch_label !== 'main'"
                      class="text-[11px] text-[#8A8A93]"
                    >
                      {{ node.branch_label }}
                    </span>
                  </div>
                  <div class="flex items-center gap-1.5">
                    <ModelCostBadge
                      v-if="node.role === 'assistant' && node.model_name"
                      :model-name="node.model_name"
                      :cost="node.est_cost_cny"
                    />
                    <span v-else-if="node.role === 'assistant'" class="text-[11px] text-[#858585]">AI 助手</span>
                    <button
                      v-if="node.role === 'user' || node.role === 'system'"
                      type="button"
                      class="fc-btn fc-btn-secondary fc-btn-sm"
                      @click="copyPrompt(node)"
                    >
                      {{ copiedPromptNodeId === node.id ? '已复制' : '复制提示词' }}
                    </button>
                    <button
                      v-if="!usingDemoFallback && UUID_RE.test(node.id)"
                      type="button"
                      class="fc-btn fc-btn-secondary fc-btn-sm"
                      :disabled="forking"
                      @click="handleFork(node.id)"
                    >
                      从此轮分叉
                    </button>
                  </div>
                </header>

                <template v-if="detectNodeRichContent(node)">
                  <p v-if="detectNodeRichContent(node)!.introText" class="turn-content">
                    {{ detectNodeRichContent(node)!.introText }}
                  </p>
                  <button
                    type="button"
                    class="rich-artifact-card"
                    :class="detectNodeRichContent(node)!.kind === 'html' ? 'rich-artifact-html' : 'rich-artifact-md'"
                    @click="openRichContent(detectNodeRichContent(node)!)"
                  >
                    <span class="rich-artifact-icon" aria-hidden="true">
                      {{ detectNodeRichContent(node)!.kind === 'html' ? '</>' : 'MD' }}
                    </span>
                    <span class="min-w-0 flex-1 text-left">
                      <span class="block text-xs font-bold tracking-tight">
                        {{ detectNodeRichContent(node)!.kind === 'html' ? 'HTML 源码' : 'Markdown 原文' }}
                        <template v-if="detectNodeRichContent(node)!.title"> · {{ detectNodeRichContent(node)!.title }}</template>
                      </span>
                      <span class="fc-num mt-0.5 block text-[11px] opacity-75">
                        {{ detectNodeRichContent(node)!.lines }} 行，{{ detectNodeRichContent(node)!.chars.toLocaleString() }} 字
                      </span>
                    </span>
                    <span class="shrink-0 text-xs font-semibold">{{ detectNodeRichContent(node)!.kind === 'html' ? '查看源码' : '阅读全文' }}</span>
                  </button>
                </template>
                <p v-else class="turn-content">{{ node.content }}</p>

                <details v-if="node.reasoning" class="turn-reasoning">
                  <summary>查看思考过程</summary>
                  <p class="mt-1.5 whitespace-pre-wrap">{{ node.reasoning }}</p>
                </details>

                <footer
                  v-if="node.role === 'assistant' && (nodeTokenTotal(node) || node.latency_ms || nodeCanShowArtifact(node))"
                  class="flex flex-wrap items-center gap-2 border-t border-[#EFEFEF] pt-2 text-[11px] text-[#858585]"
                >
                  <span v-if="nodeTokenTotal(node)" class="fc-num">Token {{ nodeTokenTotal(node).toLocaleString() }}</span>
                  <span v-if="node.ttft_ms" class="fc-num">首字 {{ formatLatency(node.ttft_ms) }}</span>
                  <span v-if="node.latency_ms" class="fc-num">耗时 {{ formatLatency(node.latency_ms) }}</span>
                  <button
                    v-if="nodeCanShowArtifact(node)"
                    type="button"
                    class="turn-artifact-btn"
                    :class="{ active: isActiveNodeArtifact(node) }"
                    :disabled="isActiveNodeArtifact(node) && isDefaultLatestNodeArtifact(node)"
                    @click="toggleNodeArtifact(node.artifact_id)"
                  >
                    {{
                      isActiveNodeArtifact(node) && isDefaultLatestNodeArtifact(node)
                        ? '当前默认展示'
                        : isActiveNodeArtifact(node)
                          ? '取消展示此对话'
                          : '展示此对话'
                    }}
                  </button>
                </footer>
              </article>
            </div>
            <div v-else class="fc-card px-4 py-8 text-center text-xs text-[#858585]">
              该作品暂无公开的对话过程记录。
            </div>
          </section>
        </div>

        <aside class="min-w-0 space-y-4">
          <section class="fc-card p-4">
            <h2 class="text-sm font-extrabold text-[#222222]">作品信息</h2>
            <dl class="meta-table mt-3">
              <div class="meta-row">
                <dt>创作者</dt>
                <dd>
                  <NuxtLink
                    v-if="project.owner_id"
                    :to="'/u/' + project.owner_id"
                    class="font-semibold text-[#606060] hover:text-[#FA5C5C] hover:underline"
                  >{{ project.owner_nickname || '创作者' }}</NuxtLink>
                  <template v-else>{{ project.owner_nickname || '—' }}</template>
                </dd>
              </div>
              <div class="meta-row">
                <dt>作品类型</dt>
                <dd>{{ categoryLabel(project.category) }}</dd>
              </div>
              <div v-if="project.tags?.length" class="meta-row">
                <dt>作品标签</dt>
                <dd>
                  <div class="flex flex-wrap items-center gap-1.5">
                    <NuxtLink
                      v-for="tag in project.tags"
                      :key="tag"
                      :to="{ path: '/', query: { tag } }"
                      class="inline-flex items-center rounded-[5px] bg-[#F2F1ED] px-2 py-0.5 text-[11px] font-medium leading-tight text-[#52525B] transition-colors hover:bg-[#FFF1F2] hover:text-[#BE123C]"
                    >
                      #{{ tag }}
                    </NuxtLink>
                  </div>
                </dd>
              </div>
              <div class="meta-row">
                <dt>可见性</dt>
                <dd>{{ visibilityLabel(project.is_owner ? visibility : project.visibility) }}</dd>
              </div>
              <div class="meta-row">
                <dt>实测模型</dt>
                <dd>
                  <div v-if="modelDisclosures.length" class="flex flex-wrap items-center gap-1.5">
                    <ModelCostBadge
                      v-for="item in modelDisclosures"
                      :key="item.model_name"
                      :model-name="item.model_name"
                      :show-cost="false"
                    />
                    <span class="text-[11.5px] text-[#606060]">{{ modelDisclosures.length }} 个模型</span>
                  </div>
                  <span v-else>—</span>
                </dd>
              </div>
              <div class="meta-row">
                <dt>浏览</dt>
                <dd class="fc-num">{{ (project.view_count || 0).toLocaleString() }}</dd>
              </div>
              <div class="meta-row">
                <dt>复刻</dt>
                <dd class="fc-num">{{ (project.fork_count || 0).toLocaleString() }}</dd>
              </div>
              <div class="meta-row">
                <dt>发布时间</dt>
                <dd class="fc-num">{{ formatDateTime(project.created_at) }}</dd>
              </div>
              <div class="meta-row">
                <dt>呈现方式</dt>
                <dd>{{ project.category === 'html_app' ? '沙箱在线运行' : '图文阅读' }}</dd>
              </div>
            </dl>

            <div v-if="project.is_owner" class="mt-4 border-t border-[#E8E8E8] pt-3">
              <label for="visibility-select" class="block text-[11.5px] font-bold text-[#606060]">
                切换作品可见性
              </label>
              <select
                id="visibility-select"
                class="fc-input mt-1.5 w-full text-xs"
                :value="visibility"
                :disabled="savingVisibility"
                @change="onVisibilityChange"
              >
                <option value="private">私有（仅自己可见）</option>
                <option value="unlisted">仅链接可见</option>
                <option value="public">公开（所有人可发现）</option>
              </select>
              <p
                v-if="visibilityMessage"
                class="mt-2 text-[11.5px] leading-relaxed"
                :class="visibilityTone === 'success' ? 'text-[#16A34A]' : 'text-[#DC2626]'"
                role="status"
              >
                {{ visibilityMessage }}
              </p>
              <button
                v-if="needsRedactionFix"
                type="button"
                class="fc-btn fc-btn-primary fc-btn-sm mt-2 w-full"
                :disabled="redacting"
                @click="redactAndRepublish"
              >
                {{ redacting ? '正在脱敏…' : '一键脱敏并重新公开' }}
              </button>
            </div>
          </section>

          <section v-if="persistedEvalScores.length" class="fc-card p-4">
            <h2 class="text-sm font-bold text-[#18181B]">AI 5 维评分</h2>
            <ul class="mt-3 space-y-2.5">
              <li
                v-for="card in persistedEvalScores"
                :key="card.nodeId"
                class="fc-subpanel px-3 py-2.5"
              >
                <div class="flex items-center justify-between gap-2">
                  <p class="min-w-0 truncate text-xs font-semibold text-[#18181B]" :title="card.modelName">
                    {{ formatModelDisplayName(card.modelName) }}
                  </p>
                  <span class="fc-num shrink-0 text-xs font-bold text-[#E5484D]">{{ card.overallScore.toFixed(1) }} / 10</span>
                </div>
                <div class="mt-2 space-y-1.5">
                  <div v-for="dim in card.dimensions" :key="dim.key" class="flex items-center gap-2">
                    <span class="w-[62px] shrink-0 text-[10.5px] leading-tight text-[#8A8A93]">{{ dim.label }}</span>
                    <div class="h-1.5 min-w-0 flex-1 overflow-hidden rounded-full bg-[#F2F1ED]">
                      <div
                        class="h-full rounded-full bg-[#E5484D]"
                        :style="{ width: `${dim.score * 10}%` }"
                      ></div>
                    </div>
                    <span class="fc-num w-6 shrink-0 text-right text-[10.5px] font-semibold text-[#52525B]">{{ dim.score.toFixed(1) }}</span>
                  </div>
                </div>
                <p v-if="card.verdict" class="mt-2 truncate text-[11px] text-[#71717A]" :title="card.verdict">
                  {{ card.verdict }}
                </p>
              </li>
            </ul>
          </section>

          <section v-if="modelDisclosures.length" class="fc-card p-4">
            <h2 class="text-sm font-bold text-[#18181B]">模型来源</h2>
            <ul class="mt-3 space-y-2">
              <li
                v-for="item in modelDisclosures"
                :key="`${item.model_name}-${item.filing_no}`"
                class="fc-subpanel px-3 py-2.5"
              >
                <div class="flex items-start gap-2.5">
                  <ModelCostBadge :model-name="item.model_name" :show-cost="false" />
                  <div class="min-w-0">
                    <p class="truncate text-xs font-semibold text-[#18181B]" :title="item.model_name">
                      {{ formatModelDisplayName(item.model_name) }}
                    </p>
                    <p class="mt-0.5 text-[11px] text-[#71717A]">
                      {{ item.filing_no && !item.filing_no.includes('依法合规') ? item.filing_no : '由对应上游模型服务商提供' }}
                    </p>
                  </div>
                </div>
              </li>
            </ul>
          </section>

          <div class="px-1 pt-1">
            <button
              type="button"
              class="inline-flex items-center gap-1.5 text-xs text-[#8A8A93] transition-colors hover:text-[#18181B]"
              :aria-expanded="reportOpen"
              @click="reportOpen = !reportOpen"
            >
              <svg class="h-3.5 w-3.5" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                <path d="M3 2.5v11M3 3.5h8.5l-1.5 3 1.5 3H3" />
              </svg>
              <span>{{ reportOpen ? '收起举报表单' : '反馈侵权或违规内容' }}</span>
            </button>

            <section v-if="reportOpen" class="fc-card mt-2.5 p-4">
              <p class="text-[11.5px] leading-relaxed text-[#71717A]">
                如发现侵权、违规或泄露隐私内容，欢迎及时反馈，我们会尽快核查处理。
              </p>
              <div class="mt-3 space-y-2.5">
                <div>
                  <label for="report-reason" class="block text-[11.5px] font-semibold text-[#52525B]">举报类型</label>
                  <select id="report-reason" v-model="reportReason" class="fc-input mt-1 w-full text-xs">
                    <option v-for="reason in reportReasons" :key="reason" :value="reason">{{ reason }}</option>
                  </select>
                </div>
                <div>
                  <label for="report-detail" class="block text-[11.5px] font-semibold text-[#52525B]">补充说明</label>
                  <textarea
                    id="report-detail"
                    v-model="reportDetail"
                    rows="3"
                    maxlength="500"
                    class="fc-input mt-1 w-full text-xs"
                    placeholder="请描述具体问题，便于我们快速定位"
                  ></textarea>
                </div>
                <div class="flex flex-wrap items-center gap-2">
                  <a :href="reportMailto" class="fc-btn fc-btn-primary px-3 py-1.5 text-xs">发送举报邮件</a>
                  <button type="button" class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs" @click="copyReportLink">
                    {{ copiedReportLink ? '链接已复制' : '复制作品链接' }}
                  </button>
                </div>
              </div>
            </section>
          </div>
        </aside>
      </div>
    </div>

    <ReadOnlyArtifactModal
      :open="roModal.open"
      :mode="roModal.mode"
      :title="roModal.title"
      :content="roModal.content"
      :sandbox-url="roModal.sandboxUrl"
      @close="closeRichModal"
    />
  </div>
</template>

<style scoped>
.fc-detail-backdrop {
  min-height: calc(100vh - 54px);
  background: var(--bg);
  padding: 20px 24px 48px;
}

.fc-detail-sheet {
  max-width: 1216px;
  margin: 0 auto;
  overflow: hidden;
  border: 1px solid rgba(24, 24, 27, 0.08);
  border-radius: 10px;
  background: #ffffff;
  box-shadow: var(--shadow-card);
}

.fc-notfound {
  display: flex;
  max-width: 560px;
  flex-direction: column;
  align-items: center;
  gap: 12px;
  padding: 64px 24px;
  text-align: center;
}

.detail-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 11px 20px;
  border-bottom: 1px solid rgba(24, 24, 27, 0.07);
  background: #faf9f6;
}

.embed-panel {
  padding: 12px 20px;
  border-bottom: 1px solid rgba(24, 24, 27, 0.07);
  background: #f7f6f3;
}

.favorite-btn-active {
  border-color: rgba(229, 72, 77, 0.4);
  background: #fff1f2;
  color: #be123c;
}

.favorite-btn-active:hover {
  border-color: rgba(229, 72, 77, 0.6);
  background: #ffe4e6;
  color: #9f1239;
}

.detail-stage {
  border-bottom: 1px solid rgba(24, 24, 27, 0.07);
  background: #f7f6f3;
}

.detail-stage:fullscreen {
  overflow: auto;
  background: #f7f6f3;
}

.detail-stage :deep(.fc-sandbox) {
  border: none;
  border-radius: 0;
}

.version-bar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 8px;
  border-top: 1px solid rgba(24, 24, 27, 0.07);
  background: #ffffff;
  padding: 10px 20px;
}

.rich-artifact-card {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 12px;
  margin-top: 8px;
  border-radius: 6px;
  border: 1px solid rgba(24, 24, 27, 0.08);
  padding: 12px 14px;
  cursor: pointer;
  transition: transform 0.14s ease, box-shadow 0.14s ease, border-color 0.14s ease;
}

.rich-artifact-card:hover {
  transform: translateY(-1px);
  box-shadow: var(--shadow-card);
}

.rich-artifact-html {
  background: #fff8f1;
  border-color: #fed7aa;
  color: #9a3412;
}

.rich-artifact-html:hover {
  border-color: #fb923c;
}

.rich-artifact-md {
  background: #f5f7fb;
  border-color: #cbd5e1;
  color: #1e3a5f;
}

.rich-artifact-md:hover {
  border-color: #94a3b8;
}

.rich-artifact-icon {
  display: flex;
  height: 40px;
  width: 48px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border-radius: 5px;
  background: rgba(255, 255, 255, 0.92);
  border: 1px solid rgba(24, 24, 27, 0.08);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 13px;
  font-weight: 800;
}

.version-pill {
  display: inline-flex;
  align-items: center;
  gap: 5px;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: #ffffff;
  padding: 4px 9px;
  font-size: 11.5px;
  color: #52525b;
  cursor: pointer;
  transition: border-color 0.15s ease, background-color 0.15s ease, color 0.15s ease;
}

.version-pill:hover {
  border-color: #c7c4bc;
  color: #18181b;
}

.version-pill.active {
  border-color: rgba(229, 72, 77, 0.4);
  background: #fff1f2;
  color: #be123c;
  font-weight: 600;
}

.report-toc-mobile {
  margin-bottom: 14px;
  border-radius: 6px;
  background: #f7f6f3;
  padding: 10px 12px;
}

.report-stage {
  display: grid;
  grid-template-columns: 200px minmax(0, 1fr);
  gap: 28px;
  padding: 28px 32px 32px;
  background: #ffffff;
}

.report-toc {
  align-self: start;
  position: sticky;
  top: 72px;
  border-left: 2px solid rgba(24, 24, 27, 0.08);
  padding-left: 14px;
}

.report-toc-title {
  margin: 0 0 8px;
  font-size: 11px;
  font-weight: 700;
  letter-spacing: 0.04em;
  color: #8a8a93;
}

.report-toc-list {
  display: flex;
  flex-direction: column;
  gap: 7px;
  margin: 0;
  padding: 0;
  list-style: none;
}

.report-toc-link {
  display: block;
  font-size: 12.5px;
  line-height: 1.45;
  color: #52525b;
  text-decoration: none;
  transition: color 0.15s ease;
}

.report-toc-link:hover {
  color: #e5484d;
}

.report-body {
  min-width: 0;
  max-width: 740px;
}

.detail-content {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 296px;
  gap: 32px;
  padding: 28px 32px 36px;
}

.detail-main-head {
  padding-bottom: 20px;
  border-bottom: 1px solid rgba(24, 24, 27, 0.07);
}

.turn-card {
  border: 1px solid rgba(24, 24, 27, 0.08);
  border-radius: 8px;
  background: #ffffff;
  padding: 14px 16px;
  transition: border-color 0.15s ease, background-color 0.15s ease, box-shadow 0.15s ease;
}

.turn-card-user {
  background: #faf9f6;
}

.turn-card-active {
  border-color: rgba(229, 72, 77, 0.35);
  background: #fffdfd;
  box-shadow: 0 0 0 1px rgba(229, 72, 77, 0.12);
}

.turn-content {
  margin: 10px 0 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 13.5px;
  line-height: 1.72;
  color: #27272a;
}

.turn-reasoning {
  margin-top: 10px;
  border-radius: 6px;
  background: #f7f6f3;
  padding: 7px 10px;
  font-size: 12px;
  color: #52525b;
}

.turn-reasoning summary {
  cursor: pointer;
  font-weight: 600;
  color: #52525b;
}

.turn-reasoning[open] summary {
  margin-bottom: 4px;
}

.turn-card footer {
  margin-top: 10px;
}

.turn-artifact-btn {
  margin-left: auto;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: #ffffff;
  padding: 3px 9px;
  font-size: 11px;
  font-weight: 600;
  color: #52525b;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.turn-artifact-btn:hover {
  border-color: #c7c4bc;
  color: #18181b;
}

.turn-artifact-btn.active {
  border-color: rgba(229, 72, 77, 0.35);
  background: #fff1f2;
  color: #be123c;
}

.turn-artifact-btn:disabled {
  cursor: default;
  opacity: 0.78;
}

.meta-table {
  display: flex;
  flex-direction: column;
  margin: 0;
}

.meta-row {
  display: grid;
  grid-template-columns: 72px minmax(0, 1fr);
  gap: 8px;
  align-items: start;
  padding: 8px 0;
  border-bottom: 1px solid rgba(24, 24, 27, 0.05);
  font-size: 12px;
  line-height: 1.5;
}

.meta-row:last-child {
  border-bottom: none;
}

.meta-row dt {
  color: #8a8a93;
}

.meta-row dd {
  margin: 0;
  color: #18181b;
  font-weight: 600;
}

@media (max-width: 900px) {
  .detail-content {
    grid-template-columns: 1fr;
    gap: 22px;
    padding: 20px 16px 26px;
  }
}

@media (max-width: 760px) {
  .report-stage {
    grid-template-columns: 1fr;
    gap: 14px;
    padding: 18px 16px 22px;
  }

  .report-toc {
    position: static;
    border-left: none;
    border-bottom: 1px solid #e8e8e8;
    padding-left: 0;
    padding-bottom: 10px;
  }
}

@media (max-width: 560px) {
  .fc-detail-backdrop {
    padding: 12px 10px 36px;
  }
}
</style>
