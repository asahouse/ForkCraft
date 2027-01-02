<script setup lang="ts">
// 模块职责：公开作品详情页 —— 数据获取与四态（加载中/404/失败/正常）编排，承载复刻、收藏、
//   可见性管理、默认版本设置等作品级写操作；舞台/时间轴/侧栏分别拆至
//   ProjectStage / ProjectTimeline / ProjectSidebar 子组件。
// 渲染模式：SSR（routeRules 对 /p/** 开启 ssr:true；服务端预取详情并转发 cookie，
//   让作者本人能直接看到自己的私有草稿；404 时同步设置 SSR 响应码利于 SEO）。
// 关键数据流 / 状态机：useAsyncData 拉详情 → actualProject；失败且 slug 命中示例时
//   buildDemoProject 兜底 → project；timelineNodes 把 parent_id 树做 DFS 展平；
//   activeArtifactId 由 pickInitialArtifactId 按 default_artifact_id → default_node_id → 最新
//   的优先级初始化（两个默认字段变化都会重算），并经 select/toggle 事件在舞台与时间轴间同步。
// 安全边界：产物只经 SandboxFrame 在独立沙盒域名渲染（iframe 绝不授予同源权限）；
//   所有写操作走 Go 后端并带 credentials，未登录时经 openAuthModal.onSuccess 续接原操作；
//   demo 兜底数据的非 UUID id 会被 PROJECT_UUID_RE 拦截，绝不发起真实写请求。
import { extractEvalScorecards } from '~/utils/evalScores'
import { buildDemoProject } from '~/utils/demoProject'
import {
  PROJECT_UUID_RE,
  formatDateTime,
  pickInitialArtifactId
} from '~/utils/publicProject'
import type { RichContentInfo } from '~/utils/publicProject'
import type { PublicArtifact, PublicProject, PublicProjectNode, ModelAttribution } from '~/utils/demoProject'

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

// ==================== 1. 路由与数据获取（SSR 预取） ====================
const route = useRoute()
const config = useRuntimeConfig()
const requestUrl = useRequestURL()
const requestEvent = useRequestEvent()
const requestHeaders = useRequestHeaders(['cookie'])
const { authUser, modalOpen, openAuthModal } = useAuthModal()

const slug = computed(() => String(route.params.slug || ''))

function buildDetailUrl(): string {
  const base = String(import.meta.server ? config.internalApiBase : config.public.apiBase || '/api').replace(/\/+$/, '')
  const prefix = import.meta.server ? `${base}/api/v1/public/projects` : `${base}/v1/public/projects`
  return `${prefix}/${encodeURIComponent(slug.value)}`
}

// SSR 端转发浏览器 cookie：私有草稿对作者本人可见；内置演示 slug 直接返回本地演示，避免无效 404 请求。
const { data: detailRes, error: detailError, pending: detailPending, refresh: refreshDetail } = await useAsyncData<ApiEnvelope<PublicProject>>(
  () => `public-project-${slug.value}`,
  async () => {
    const builtInDemo = buildDemoProject(slug.value)
    if (builtInDemo) {
      return { code: 0, message: 'demo', data: builtInDemo }
    }
    return $fetch<ApiEnvelope<PublicProject>>(buildDetailUrl(), {
      timeout: 4000,
      retry: 0,
      headers: import.meta.server && requestHeaders.cookie ? { cookie: requestHeaders.cookie } : undefined
    })
  },
  {
    watch: [slug]
  }
)

// ==================== 2. 加载失败判定与示例兜底 ====================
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
// pending 期间不判定失败，避免客户端路由切换瞬间闪现示例兜底或错误态。
const hasLoadFailure = computed(
  () => !detailPending.value && (Boolean(detailError.value) || (!actualProject.value && !isHardNotFound.value))
)
const demoProject = computed<PublicProject | null>(() => (hasLoadFailure.value ? buildDemoProject(slug.value) : null))
const project = computed<PublicProject | null>(() => actualProject.value || demoProject.value)
const usingDemoFallback = computed(
  () => (!project.value ? false : (!actualProject.value && Boolean(demoProject.value)) || !PROJECT_UUID_RE.test(project.value.id || ''))
)

const isNotFound = computed(
  () =>
    !detailPending.value &&
    !project.value &&
    (isHardNotFound.value || (!detailError.value && !detailRes.value?.data))
)
const isUnavailable = computed(() => !detailPending.value && !project.value && !isNotFound.value)

// SSR 命中真实 404 时同步响应码，避免搜索引擎把「作品不存在」页当正常内容收录。
if (import.meta.server && requestEvent && isNotFound.value) {
  setResponseStatus(requestEvent, 404)
}

// ==================== 3. 对话树展平与版本选择 ====================
// 后端节点按 parent_id 组成树（分叉会产生兄弟分支）；这里做 DFS 展平，
// 让每个分支紧跟其父节点展示；孤儿节点兜底追加，visited 防环。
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

const activeArtifactId = ref('')

// 初始展示版本：default_artifact_id → default_node_id 的产物 → 最新版本（见 utils/publicProject）。
// 两个默认字段任一变化（如作者刚 PATCH 了 default_node_id）都必须重算。
watch(
  [() => project.value?.id, () => project.value?.default_artifact_id, () => project.value?.default_node_id],
  () => {
    activeArtifactId.value = pickInitialArtifactId(project.value)
  },
  { immediate: true }
)

const initialArtifactId = computed(() => pickInitialArtifactId(project.value))

const sandboxOrigin = computed(() => String(config.public.sandboxOrigin || 'http://sandbox.localhost').replace(/\/+$/, ''))

function selectArtifact(artifactId?: string) {
  if (!artifactId) return
  if (!allArtifacts.value.some((artifact) => artifact.id === artifactId)) return
  activeArtifactId.value = artifactId
}

// 「取消展示此对话」回退到初始默认版本（而非盲目回到最新版），与徽标口径一致。
function toggleNodeArtifact(artifactId?: string) {
  if (!artifactId) return
  if (!allArtifacts.value.some((artifact) => artifact.id === artifactId)) return
  if (activeArtifactId.value === artifactId) {
    if (artifactId === initialArtifactId.value) return
    activeArtifactId.value = initialArtifactId.value
    return
  }
  activeArtifactId.value = artifactId
}

const totalCostCNY = computed(() =>
  timelineNodes.value.reduce((sum, node) => sum + Number(node.est_cost_cny || 0), 0)
)

// ==================== 4. 富产物只读弹窗 ====================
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

// ==================== 5. 作者操作：默认展示版本与可见性 ====================
const promotingDefaultNodeId = ref('')
const defaultPromoteMsg = ref('')

async function promoteNodeDefault(nodeId: string) {
  const p = project.value
  if (!p || promotingDefaultNodeId.value || !PROJECT_UUID_RE.test(nodeId) || !PROJECT_UUID_RE.test(p.id || '')) return
  if (!authUser.value) {
    openAuthModal({
      reason: '登录后即可将该轮结果设为作品默认展示版本。',
      onSuccess: () => {
        void promoteNodeDefault(nodeId)
      }
    })
    return
  }
  promotingDefaultNodeId.value = nodeId
  defaultPromoteMsg.value = ''
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(p.id)}`, {
      method: 'PATCH',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json', Accept: 'application/json' },
      body: JSON.stringify({ default_node_id: nodeId })
    })
    const body = (await res.json().catch(() => null)) as ApiEnvelope<unknown> | null
    if (res.status === 401 || body?.code === 40101) {
      openAuthModal({
        reason: '登录状态已过期，重新登录后将自动完成设置。',
        onSuccess: () => {
          void promoteNodeDefault(nodeId)
        }
      })
      return
    }
    if (res.ok && body?.code === 0) {
      await refreshDetail()
      defaultPromoteMsg.value = '已设为默认展示版本，访客打开详情页将优先看到这一版。'
      return
    }
    defaultPromoteMsg.value = body?.message || '设置默认展示失败，请稍后重试。'
  } catch {
    defaultPromoteMsg.value = '网络异常，设置默认展示未生效，请稍后重试。'
  } finally {
    promotingDefaultNodeId.value = ''
  }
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

// 失败时 resetSelect 同时回滚响应式值与原生 select 的 DOM value，
// 因为 select 用 :value 绑定 + @change 手动提交，失败后 DOM 已停在新选项上。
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
    const response = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(p.id)}/visibility`, {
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

function onSidebarVisibilityChange(next: string, selectEl: HTMLSelectElement) {
  void patchVisibility(next as Visibility, selectEl)
}

// 40002（检测到未脱敏高危信息）后的补救链路：先服务端一键脱敏，成功后自动重试公开。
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

// ==================== 6. 复刻、收藏与登录意图续接 ====================
const forking = ref(false)
const forkError = ref('')
const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

const favorited = ref(false)
const favoriteCount = ref(0)
const togglingFavorite = ref(false)

async function loadFavoriteState(projectId: string) {
  if (import.meta.server) return
  if (!PROJECT_UUID_RE.test(projectId)) {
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
// pendingFavoriteResume：登录成功会触发 authUser watcher 里的 GET 收藏状态；
// 若此时正要续跑「登录后自动收藏」的 POST，GET 的旧状态可能晚到并覆盖 POST 结果（竞态）。
// 置位期间 watcher 跳过 GET，由续跑的 POST 响应作为唯一状态来源。
let pendingFavoriteResume = false

watch(authUser, (user, prevUser) => {
  if (user && !prevUser) {
    void refreshDetail()
    if (pendingFavoriteResume || togglingFavorite.value) {
      pendingFavoriteResume = false
    } else if (project.value?.id) {
      void loadFavoriteState(project.value.id)
    }
  } else if (!user && prevUser) {
    favorited.value = false
  }
})

// 登录弹窗被关闭但仍未登录（用户放弃登录）：立即清除续跑标记，
// 避免下一次任何登录成功时被陈旧的 GET 跳过逻辑或误续跑影响。
watch(modalOpen, (open) => {
  if (!open && !authUser.value) {
    pendingFavoriteResume = false
  }
})

async function handleToggleFavorite() {
  if (togglingFavorite.value) return
  favoriteFeedback.value = ''
  const p = project.value
  if (!p || usingDemoFallback.value || !PROJECT_UUID_RE.test(p.id || '')) {
    favoriteFeedback.value = '示例作品暂不支持收藏，可浏览社区公开作品进行收藏。'
    return
  }
  if (!authUser.value) {
    pendingFavoriteResume = true
    openAuthModal({
      reason: '登录后即可收藏该作品，随时在「我的作品 → 我的收藏」回看。',
      onSuccess: () => {
        pendingFavoriteResume = false
        void handleToggleFavorite()
      }
    })
    return
  }
  togglingFavorite.value = true
  let resumeScheduled = false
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
      pendingFavoriteResume = true
      resumeScheduled = true
      openAuthModal({
        reason: '登录状态已过期，重新登录后将自动完成收藏。',
        onSuccess: () => {
          pendingFavoriteResume = false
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
    if (!resumeScheduled) pendingFavoriteResume = false
  }
}

async function handleFork(fromNodeId?: string) {
  if (forking.value) return
  const forkFrom = typeof fromNodeId === 'string' && PROJECT_UUID_RE.test(fromNodeId) ? fromNodeId : ''
  const p = project.value
  if (usingDemoFallback.value || !p || !PROJECT_UUID_RE.test(p.id || '')) {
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
    const response = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(p.id)}/fork`, {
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

// ==================== 7. SEO 元信息 ====================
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
    <div v-if="detailPending && !project" class="fc-detail-sheet" aria-busy="true" aria-label="正在加载作品详情">
      <div class="h-[46px] animate-pulse border-b border-black/[0.06] bg-[#FAF9F6]"></div>
      <div class="h-[420px] animate-pulse bg-[#F2F1ED]"></div>
      <div class="detail-content">
        <div class="min-w-0 space-y-3">
          <div class="h-7 w-2/3 animate-pulse rounded-[6px] bg-[#F2F1ED]"></div>
          <div class="h-4 w-1/2 animate-pulse rounded-[6px] bg-[#F2F1ED]"></div>
          <div class="h-28 animate-pulse rounded-[8px] bg-[#F7F6F3]"></div>
          <div class="h-28 animate-pulse rounded-[8px] bg-[#F7F6F3]"></div>
        </div>
        <div class="hidden min-w-0 space-y-3 min-[901px]:block">
          <div class="h-48 animate-pulse rounded-[8px] bg-[#F7F6F3]"></div>
          <div class="h-32 animate-pulse rounded-[8px] bg-[#F7F6F3]"></div>
        </div>
      </div>
    </div>

    <div v-else-if="!project" class="fc-detail-sheet fc-notfound">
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
          class="fc-btn fc-btn-primary px-4 py-2 text-sm disabled:cursor-not-allowed disabled:opacity-60"
          :disabled="detailPending"
          @click="refreshDetail()"
        >
          {{ detailPending ? '正在加载…' : '重新加载' }}
        </button>
        <NuxtLink to="/" class="fc-btn fc-btn-secondary px-4 py-2 text-sm">返回发现页</NuxtLink>
      </div>
    </div>

    <div v-else class="fc-detail-sheet">
      <ProjectStage
        :project="project"
        :nodes="timelineNodes"
        :active-artifact-id="activeArtifactId"
        :sandbox-origin="sandboxOrigin"
        @select-artifact="selectArtifact"
      >
        <template #toolbar-badges>
          <span v-if="usingDemoFallback" class="fc-badge bg-[#FEF3C7] text-[#92400E]">示例作品</span>
        </template>
      </ProjectStage>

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
                :disabled="togglingFavorite || usingDemoFallback"
                :title="usingDemoFallback ? '内置演示作品暂不支持收藏，欢迎点击「复刻并换模型对比」体验' : undefined"
                :aria-pressed="favorited"
                @click="handleToggleFavorite"
              >
                <svg class="h-3.5 w-3.5" viewBox="0 0 16 16" :fill="favorited ? 'currentColor' : 'none'" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
                  <path d="M3.5 2.5h9a1 1 0 0 1 1 1v10.5l-5.5-3.2L2.5 14V3.5a1 1 0 0 1 1-1z" />
                </svg>
                <span>{{ usingDemoFallback ? '示例不支持收藏' : favorited ? '已收藏' : '收藏' }}</span>
                <span v-if="!usingDemoFallback && favoriteCount > 0" class="fc-num ml-0.5">{{ favoriteCount }}</span>
              </button>
              <NuxtLink
                v-if="project.is_owner && PROJECT_UUID_RE.test(project.id || '')"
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

          <ProjectTimeline
            :project="project"
            :nodes="timelineNodes"
            :artifacts="allArtifacts"
            :active-artifact-id="activeArtifactId"
            :default-display-artifact-id="initialArtifactId"
            :sandbox-origin="sandboxOrigin"
            :using-demo-fallback="usingDemoFallback"
            :forking="forking"
            :promoting-node-id="promotingDefaultNodeId"
            :promote-message="defaultPromoteMsg"
            @toggle-artifact="toggleNodeArtifact"
            @fork="handleFork"
            @promote-default="promoteNodeDefault"
            @open-rich="openRichContent"
          />
        </div>

        <ProjectSidebar
          :project="project"
          :visibility="visibility"
          :saving-visibility="savingVisibility"
          :visibility-message="visibilityMessage"
          :visibility-tone="visibilityTone"
          :needs-redaction-fix="needsRedactionFix"
          :redacting="redacting"
          :model-disclosures="modelDisclosures"
          :eval-cards="persistedEvalScores"
          @visibility-change="onSidebarVisibilityChange"
          @redact-republish="redactAndRepublish"
        />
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

@media (max-width: 900px) {
  .detail-content {
    grid-template-columns: 1fr;
    gap: 22px;
    padding: 20px 16px 26px;
  }
}

@media (max-width: 560px) {
  .fc-detail-backdrop {
    padding: 12px 10px 36px;
  }
}
</style>