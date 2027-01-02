<script setup lang="ts">
// 模块职责：登录用户的作品管理工作台——按可见性筛选管理自己的作品（行内编辑/切换可见性/删除），并管理收藏列表。
// 渲染模式：SPA（nuxt.config.ts routeRules '/my/**' ssr:false），登录态与列表全部在客户端拉取。
// 关键数据流 / 状态机：filterVis 五个页签（all/public/unlisted/private/favorites）→ watch 触发 loadProjects；
//   favorites 页签走 /v1/favorites，其余走 /v1/projects?visibility=…（all 不带参数）；无分页，服务端一次返回全量。
//   破坏性操作均有确认门槛：删除需二次点击“确认删除”（confirmDeleteId）；公开被 40002 拦截时提供
//   “一键脱敏并重试公开”（redactAndRepublish：先 POST /redact 再重放 changeVisibility('public')）。
// 安全边界：所有请求 credentials:'include' 携带会话 Cookie；401/40101 统一弹登录框；
//   可见性切换失败时回滚下拉框显示值；公开必须经服务端密钥扫描与内容审核，前端不做放行。
import { computed, onMounted, ref, watch } from 'vue'
import { useAuthModal } from '~/composables/useAuth'
import { getImportPlatformMeta } from '~/utils/platforms'
import { formatModelDisplayName } from '~/utils/models'

useHead({ title: '我的作品 — ForkCraft 复刻工坊' })

// ==================== 1. 类型与展示字典 ====================
interface MyProject {
  id: string
  slug: string
  title: string
  summary?: string
  category: string
  tags?: string[]
  visibility: 'private' | 'unlisted' | 'public'
  source_platform: string
  source_url?: string
  node_count: number
  artifact_count: number
  updated_at: string
}

interface FavoriteProject {
  id: string
  slug: string
  title: string
  category?: string
  tags?: string[]
  visibility?: string
  summary?: string
  primary_model?: string
  model_name?: string
  author_name?: string
  owner_name?: string
  updated_at?: string
  created_at?: string
}

// ==================== 2. 状态与列表加载 ====================
const config = useRuntimeConfig()
const { authUser, authLoaded, openAuthModal, fetchMe } = useAuthModal()
const apiBase = computed(() => String(config.public.apiBase || '/api'))

type FilterTab = 'all' | 'public' | 'unlisted' | 'private' | 'favorites'

const filterTabs: { id: FilterTab; label: string }[] = [
  { id: 'all', label: '全部' },
  { id: 'public', label: '公开' },
  { id: 'unlisted', label: '仅链接' },
  { id: 'private', label: '私密草稿' },
  { id: 'favorites', label: '我的收藏' }
]

const filterVis = ref<FilterTab>('all')
const items = ref<MyProject[]>([])
const favorites = ref<FavoriteProject[]>([])
const stats = ref({ public_count: 0, total_views: 0, total_forks: 0 })
const loading = ref(false)
const feedback = ref<{ type: 'ok' | 'error'; text: string } | null>(null)
// 列表加载失败与操作反馈分离：loadError 驱动专属错误横幅（含重新加载），并抑制空态误导。
const loadError = ref<string | null>(null)

// 行内编辑同一时刻只开一行（editingId）；busyId 标记在途写操作以禁用该行按钮；
// confirmDeleteId 实现“点删除→再点确认”两段式确认，防止误删；
// redactionRetryProjectId 记录被 40002 拦截的作品，驱动“一键脱敏并重试公开”按钮。
const editingId = ref<string | null>(null)
const editingTitle = ref('')
const editingSummary = ref('')
const editingCategory = ref('html_app')
const editingTags = ref('')
const confirmDeleteId = ref<string | null>(null)
const busyId = ref<string | null>(null)
const redactionRetryProjectId = ref<string | null>(null)
const redactingId = ref<string | null>(null)

const categoryLabel: Record<string, string> = {
  html_app: '交互应用',
  doc_report: '文稿研报',
  image_gallery: '图集作品'
}

const visLabel: Record<string, string> = {
  public: '公开',
  unlisted: '仅链接',
  private: '私密草稿'
}

const visClass: Record<string, string> = {
  public: 'bg-[#ECFDF5] text-[#166534]',
  unlisted: 'bg-[#EFF6FF] text-[#1D4ED8]',
  private: 'bg-[#F4F4F4] text-[#606060]'
}

// 未登录直接清空返回，避免发必 401 的请求；三层 Array.isArray 回退兼容后端 数组 / items / favorites 三种返回形状。
async function loadFavorites() {
  if (!authUser.value) {
    favorites.value = []
    return
  }
  loading.value = true
  loadError.value = null
  try {
    const res = await fetch(`${apiBase.value}/v1/favorites`, { credentials: 'include' })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      loadError.value = payload?.message || '读取收藏列表失败，请稍后重试。'
      return
    }
    const data = payload?.data
    const list = Array.isArray(data)
      ? data
      : Array.isArray(data?.items)
        ? data.items
        : Array.isArray(data?.favorites)
          ? data.favorites
          : []
    favorites.value = list
  } catch {
    loadError.value = '网络异常，暂无法读取收藏列表。'
  } finally {
    loading.value = false
  }
}

// POST /favorite 为切换语义（收藏↔取消）；成功后才从本地列表移除——先服务端确认再更新视图，失败无需回滚。
async function removeFavorite(proj: FavoriteProject) {
  if (busyId.value === proj.id) return
  busyId.value = proj.id
  feedback.value = null
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(proj.id)}/favorite`, {
      method: 'POST',
      credentials: 'include',
      headers: { Accept: 'application/json' }
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      feedback.value = { type: 'error', text: payload?.message || '取消收藏失败，请稍后重试。' }
      return
    }
    favorites.value = favorites.value.filter((item) => item.id !== proj.id)
    feedback.value = { type: 'ok', text: `已取消收藏「${proj.title || proj.slug}」。` }
  } catch {
    feedback.value = { type: 'error', text: '网络异常，取消收藏失败。' }
  } finally {
    busyId.value = null
  }
}

// 进入即清除脱敏重试标记，防止切页签后“一键脱敏”按钮指向已不在列表中的作品；favorites 页签委托 loadFavorites。
async function loadProjects() {
  redactionRetryProjectId.value = null
  if (filterVis.value === 'favorites') {
    await loadFavorites()
    return
  }
  if (!authUser.value) {
    items.value = []
    stats.value = { public_count: 0, total_views: 0, total_forks: 0 }
    return
  }
  loading.value = true
  loadError.value = null
  try {
    const query = filterVis.value === 'all' ? '' : `?visibility=${filterVis.value}`
    const res = await fetch(`${apiBase.value}/v1/projects${query}`, { credentials: 'include' })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      loadError.value = payload?.message || '读取作品列表失败，请稍后重试。'
      return
    }
    items.value = Array.isArray(payload?.data?.items) ? payload.data.items : []
    const nextStats = payload?.data?.stats
    stats.value = {
      public_count: Number(nextStats?.public_count) || 0,
      total_views: Number(nextStats?.total_views) || 0,
      total_forks: Number(nextStats?.total_forks) || 0
    }
  } catch {
    loadError.value = '网络异常，暂无法读取作品列表。'
  } finally {
    loading.value = false
  }
}

// 中英文逗号/空白均可分隔，去 # 前缀、按小写去重、最多 5 个，与服务端标签约束对齐。
function parseTags(raw: string): string[] {
  const result: string[] = []
  const seen = new Set<string>()
  for (const part of raw.split(/[\s,，]+/)) {
    const tag = part.trim().replace(/^#+/, '').trim()
    if (!tag) continue
    const key = tag.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    result.push(tag)
    if (result.length >= 5) break
  }
  return result
}

// ==================== 3. 行内编辑、可见性与删除 ====================
function startRename(proj: MyProject) {
  editingId.value = proj.id
  editingTitle.value = proj.title
  editingSummary.value = proj.summary || ''
  editingCategory.value = proj.category || 'html_app'
  editingTags.value = (proj.tags || []).map((tag) => `#${tag}`).join(' ')
  feedback.value = null
}

function cancelRename() {
  editingId.value = null
  editingTitle.value = ''
  editingSummary.value = ''
  editingCategory.value = 'html_app'
  editingTags.value = ''
}

// trim+slice 与输入框 maxlength 双保险；成功后优先用服务端回写值（可能被规范化），
// 直接原地修改响应式的 proj 实现行内更新，无需重拉整表。
async function saveRename(proj: MyProject) {
  const nextTitle = editingTitle.value.trim().slice(0, 200)
  if (!nextTitle) {
    feedback.value = { type: 'error', text: '作品标题不能为空。' }
    return
  }
  const nextSummary = editingSummary.value.trim().slice(0, 500)
  const nextCategory = editingCategory.value
  const nextTags = parseTags(editingTags.value)
  busyId.value = proj.id
  feedback.value = null
  redactionRetryProjectId.value = null
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(proj.id)}`, {
      method: 'PATCH',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ title: nextTitle, summary: nextSummary, category: nextCategory, tags: nextTags })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      feedback.value = { type: 'error', text: payload?.message || '更新失败，请稍后重试。' }
      return
    }
    proj.title = payload?.data?.title || nextTitle
    proj.summary = typeof payload?.data?.summary === 'string' ? payload.data.summary : nextSummary
    proj.category = payload?.data?.category || nextCategory
    proj.tags = Array.isArray(payload?.data?.tags) ? payload.data.tags : nextTags
    cancelRename()
    feedback.value = { type: 'ok', text: '已更新作品信息。' }
  } catch {
    feedback.value = { type: 'error', text: '网络异常，更新失败。' }
  } finally {
    busyId.value = null
  }
}

// select 的 DOM 显示值已被用户手动改动：失败/未登录时必须 revertSelect 拨回 proj.visibility，
// 否则界面与数据脱节。40002（未脱敏密钥）时记下 redactionRetryProjectId，暴露“一键脱敏并重试公开”入口。
async function changeVisibility(proj: MyProject, nextVis: string, selectEl?: HTMLSelectElement | null) {
  if (nextVis === proj.visibility) return
  busyId.value = proj.id
  feedback.value = null
  redactionRetryProjectId.value = null
  const revertSelect = () => {
    if (selectEl) selectEl.value = proj.visibility
  }
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(proj.id)}/visibility`, {
      method: 'PATCH',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ visibility: nextVis })
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      revertSelect()
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      revertSelect()
      if (payload?.code === 40002) {
        redactionRetryProjectId.value = proj.id
        feedback.value = {
          type: 'error',
          text: `无法公开「${proj.title}」：检测到未脱敏的高危密钥（错误码 40002），可一键脱敏后重试公开。`
        }
      } else {
        feedback.value = { type: 'error', text: payload?.message || '可见性更新失败。' }
      }
      return
    }
    // 成功后若当前筛选页签与新可见性不符，把该行移出列表，保持“所见即所筛”。
    proj.visibility = nextVis as MyProject['visibility']
    feedback.value = { type: 'ok', text: `「${proj.title}」已切换为${visLabel[nextVis] || nextVis}。` }
    if (filterVis.value !== 'all' && filterVis.value !== nextVis) {
      items.value = items.value.filter((item) => item.id !== proj.id)
    }
  } catch {
    revertSelect()
    feedback.value = { type: 'error', text: '网络异常，切换可见性失败。' }
  } finally {
    busyId.value = null
  }
}

function onVisibilitySelect(proj: MyProject, event: Event) {
  const selectEl = event.target as HTMLSelectElement
  void changeVisibility(proj, selectEl.value, selectEl)
}

// 40002 的补救链路：先 POST /redact 由服务端重脱敏，成功后自动重放 changeVisibility('public')；
// 仅当公开也成功（feedback 为 ok）才把脱敏处数拼进提示，避免“脱敏成功但公开失败”被误读为整体成功。
async function redactAndRepublish() {
  const proj = items.value.find((item) => item.id === redactionRetryProjectId.value)
  if (!proj || redactingId.value) return
  redactingId.value = proj.id
  feedback.value = null
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(proj.id)}/redact`, {
      method: 'POST',
      credentials: 'include',
      headers: { Accept: 'application/json' }
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      feedback.value = { type: 'error', text: payload?.message || '脱敏失败，请稍后重试。' }
      return
    }
    redactionRetryProjectId.value = null
    const count = Number(payload?.data?.redacted_count) || 0
    await changeVisibility(proj, 'public')
    if (feedback.value?.type === 'ok') {
      feedback.value.text = `已自动脱敏 ${count} 处敏感信息。${feedback.value.text}`
    }
  } catch {
    feedback.value = { type: 'error', text: '网络异常，脱敏失败。' }
  } finally {
    redactingId.value = null
  }
}

// 只有模板中二次确认（confirmDeleteId）后才会调用；服务端确认删除成功才移除本地行并复位确认态。
async function deleteProject(proj: MyProject) {
  busyId.value = proj.id
  feedback.value = null
  redactionRetryProjectId.value = null
  try {
    const res = await fetch(`${apiBase.value}/v1/projects/${encodeURIComponent(proj.id)}`, {
      method: 'DELETE',
      credentials: 'include'
    })
    const payload = await res.json().catch(() => null)
    if (res.status === 401 || payload?.code === 40101) {
      openAuthModal()
      return
    }
    if (!res.ok || payload?.code !== 0) {
      feedback.value = { type: 'error', text: payload?.message || '删除失败，请稍后重试。' }
      return
    }
    items.value = items.value.filter((item) => item.id !== proj.id)
    confirmDeleteId.value = null
    feedback.value = { type: 'ok', text: `已删除「${proj.title}」。` }
  } catch {
    feedback.value = { type: 'error', text: '网络异常，删除失败。' }
  } finally {
    busyId.value = null
  }
}

// ==================== 4. 展示辅助与生命周期 ====================
function sourcePlatformLabel(raw?: string): string {
  const value = (raw || '').trim()
  if (!value) return '未知来源'
  const meta = getImportPlatformMeta(value.toLowerCase())
  if (meta) return meta.label
  return formatModelDisplayName(value)
}

function formatDate(raw: string): string {
  if (!raw) return ''
  const d = new Date(raw)
  if (Number.isNaN(d.getTime())) return ''
  return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`
}

// 页签切换即重拉列表（筛选是内存态，不同步 URL query）。
watch(filterVis, () => {
  void loadProjects()
})

// 覆盖弹窗内登录成功的场景：登录自动拉取；登出立即清空列表/收藏/统计，防止上一账号数据残留。
watch(authUser, (val) => {
  if (val) void loadProjects()
  else {
    items.value = []
    favorites.value = []
    stats.value = { public_count: 0, total_views: 0, total_forks: 0 }
    loadError.value = null
  }
})

// authLoaded 守卫：全局登录态未初始化才主动 fetchMe，避免与其他页面重复请求会话接口。
onMounted(async () => {
  if (!authLoaded.value) {
    await fetchMe(apiBase.value)
  }
  await loadProjects()
})
</script>

<template>
  <div class="mx-auto w-full max-w-7xl px-4 py-7 sm:px-6 lg:px-8">
    <div class="mb-6 flex flex-wrap items-center justify-between gap-3">
      <div class="flex items-center gap-2">
        <h1 class="text-2xl font-bold tracking-tight text-[#18181B]">我的作品</h1>
        <InfoHint text="管理公开作品、仅链接可见页面、私密草稿与收藏列表。" />
      </div>
      <NuxtLink
        v-if="authUser"
        :to="`/u/${encodeURIComponent(authUser.id)}`"
        class="fc-btn fc-btn-secondary fc-btn-sm"
      >
        查看我的公开主页 →
      </NuxtLink>
    </div>

    <div v-if="!authLoaded" class="fc-card p-8 text-center text-xs text-[#8A8A93]">
      正在确认登录状态…
    </div>

    <div
      v-else-if="!authUser"
      class="fc-card mx-auto max-w-md p-8 text-center"
    >
      <p class="text-sm font-semibold text-[#18181B]">登录后管理你的作品与收藏</p>
      <p class="mt-1.5 text-xs leading-relaxed text-[#71717A]">上传的对话默认私密保存，随时可编辑、换模型对比或公开分享。</p>
      <div class="mt-5 flex flex-wrap items-center justify-center gap-2.5">
        <button
          type="button"
          class="fc-btn fc-btn-primary px-5 py-2 text-xs"
          @click="openAuthModal({ reason: '登录后即可管理你的私密草稿、公开作品与收藏列表。' })"
        >
          登录 / 注册
        </button>
        <NuxtLink to="/" class="fc-btn fc-btn-secondary px-4 py-2 text-xs">
          先逛发现页
        </NuxtLink>
      </div>
    </div>

    <template v-else>
      <div class="fc-card mb-5 grid grid-cols-3 divide-x divide-black/[0.06] py-3.5">
        <div class="min-w-0 px-4 sm:px-6">
          <p class="truncate text-xs text-[#8A8A93]">公开作品</p>
          <p class="fc-num mt-1 text-xl font-bold leading-none text-[#18181B]">{{ stats.public_count }}</p>
        </div>
        <div class="min-w-0 px-4 sm:px-6">
          <p class="truncate text-xs text-[#8A8A93]">累计浏览</p>
          <p class="fc-num mt-1 text-xl font-bold leading-none text-[#18181B]">{{ stats.total_views }}</p>
        </div>
        <div class="min-w-0 px-4 sm:px-6">
          <p class="truncate text-xs text-[#8A8A93]">累计被复刻</p>
          <p class="fc-num mt-1 text-xl font-bold leading-none text-[#18181B]">{{ stats.total_forks }}</p>
        </div>
      </div>

      <div class="mb-4 flex min-w-0 flex-wrap items-center gap-1.5">
        <button
          v-for="tab in filterTabs"
          :key="tab.id"
          type="button"
          class="fc-btn fc-btn-sm min-w-0"
          :class="filterVis === tab.id ? '!border-[#222222] !bg-[#222222] !text-white' : ''"
          :aria-pressed="filterVis === tab.id"
          @click="filterVis = tab.id"
        >
          {{ tab.label }}
        </button>
      </div>

      <div
        v-if="feedback"
        class="mb-4 rounded-[6px] border px-3.5 py-2.5 text-xs"
        :class="feedback.type === 'ok'
          ? 'border-[#BBF7D0] bg-[#ECFDF5] text-[#166534]'
          : 'border-[#FECACA] bg-[#FEF2F2] text-[#991B1B]'"
        role="status"
      >
        <span class="leading-relaxed">{{ feedback.text }}</span>
        <div v-if="redactionRetryProjectId" class="mt-2">
          <button
            type="button"
            class="fc-btn fc-btn-primary fc-btn-sm"
            :disabled="redactingId !== null"
            @click="redactAndRepublish"
          >
            {{ redactingId ? '正在脱敏…' : '一键脱敏并重试公开' }}
          </button>
        </div>
      </div>

      <div
        v-if="loadError"
        class="mb-4 flex flex-wrap items-center justify-between gap-2 rounded-[6px] border border-[#FECACA] bg-[#FEF2F2] px-3.5 py-2.5 text-xs text-[#991B1B]"
        role="alert"
      >
        <span class="leading-relaxed">{{ loadError }}</span>
        <button
          type="button"
          class="fc-btn fc-btn-sm shrink-0"
          :disabled="loading"
          @click="loadProjects"
        >
          {{ loading ? '加载中…' : '重新加载' }}
        </button>
      </div>

      <div v-if="loading" class="fc-card p-8 text-center text-xs text-[#858585]">
        正在加载作品列表…
      </div>

      <div v-else-if="loadError" class="fc-card p-8 text-center text-xs text-[#8A8A93]">
        列表加载失败，请点击上方「重新加载」重试。
      </div>

      <div v-else-if="filterVis === 'favorites'" class="space-y-2.5">
        <div v-if="favorites.length === 0" class="fc-card p-8 text-center">
          <p class="text-sm text-[#606060]">还没有收藏作品</p>
          <NuxtLink to="/" class="fc-btn fc-btn-primary mt-3 px-4 py-1.5 text-xs">去发现页逛逛</NuxtLink>
        </div>
        <article
          v-for="proj in favorites"
          :key="proj.id"
          class="fc-card flex min-w-0 flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between"
        >
          <div class="min-w-0 flex-1">
            <div class="flex min-w-0 flex-wrap items-center gap-2">
              <NuxtLink
                :to="`/p/${proj.slug}`"
                class="min-w-0 max-w-full truncate text-sm font-bold text-[#222222] hover:text-[#FA5C5C]"
              >
                {{ proj.title || proj.slug }}
              </NuxtLink>
              <span v-if="proj.category" class="fc-badge shrink-0 bg-[#F4F4F4] text-[#606060]">
                {{ categoryLabel[proj.category] || proj.category }}
              </span>
            </div>
            <p v-if="proj.summary" class="mt-1 line-clamp-2 text-xs leading-relaxed text-[#606060]">
              {{ proj.summary }}
            </p>
            <div v-if="proj.tags?.length" class="mt-1.5 flex flex-wrap items-center gap-1">
              <span
                v-for="tag in proj.tags"
                :key="tag"
                class="inline-flex items-center rounded-[3px] bg-[#F4F4F4] px-1.5 py-0.5 text-[10.5px] font-semibold leading-none text-[#606060]"
              >
                #{{ tag }}
              </span>
            </div>
            <div class="mt-1.5 flex flex-wrap items-center gap-3 text-[11px] text-[#8A8A93]">
              <ModelCostBadge :model-name="proj.primary_model || proj.model_name || '未标注模型'" :show-cost="false" />
              <span v-if="proj.author_name || proj.owner_name">作者：{{ proj.author_name || proj.owner_name }}</span>
              <span v-if="proj.updated_at || proj.created_at" class="fc-num">
                {{ formatDate(proj.updated_at || proj.created_at || '') }}
              </span>
            </div>
          </div>
          <div class="flex min-w-0 flex-wrap items-center gap-1.5 sm:shrink-0 sm:justify-end">
            <NuxtLink :to="`/p/${proj.slug}`" class="fc-btn fc-btn-sm shrink-0">查看</NuxtLink>
            <button
              type="button"
              class="fc-btn fc-btn-sm shrink-0 !text-[#FA5C5C] hover:!border-[#FECACA] hover:!bg-[#FEF2F2]"
              :disabled="busyId === proj.id"
              @click="removeFavorite(proj)"
            >
              取消收藏
            </button>
          </div>
        </article>
      </div>

      <div v-else-if="items.length === 0" class="fc-card p-8 text-center">
        <template v-if="filterVis === 'all'">
          <p class="text-sm text-[#606060]">还没有上传作品</p>
          <NuxtLink to="/import" class="fc-btn fc-btn-primary mt-3 px-4 py-1.5 text-xs">去上传第一份作品</NuxtLink>
        </template>
        <template v-else>
          <p class="text-sm text-[#606060]">当前筛选下暂无作品</p>
          <button type="button" class="fc-btn fc-btn-secondary mt-3 px-4 py-1.5 text-xs" @click="filterVis = 'all'">
            查看全部作品
          </button>
        </template>
      </div>

      <div v-else class="space-y-2.5">
        <article
          v-for="proj in items"
          :key="proj.id"
          class="fc-card flex min-w-0 flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between"
        >
          <div class="min-w-0 flex-1">
            <div v-if="editingId === proj.id" class="min-w-0 space-y-2">
              <input
                v-model="editingTitle"
                type="text"
                class="fc-input w-full py-1.5 text-sm"
                maxlength="200"
                required
                placeholder="作品标题（必填，最多 200 字）"
                aria-label="作品标题"
                @keyup.enter="saveRename(proj)"
                @keyup.esc="cancelRename"
              />
              <textarea
                v-model="editingSummary"
                rows="2"
                maxlength="500"
                class="fc-textarea w-full text-xs"
                placeholder="简要介绍作品亮点、使用场景或实测结论…"
                aria-label="作品简介"
                @keyup.esc="cancelRename"
              ></textarea>
              <div class="flex min-w-0 flex-wrap items-center gap-2">
                <select v-model="editingCategory" class="fc-select min-w-0 !w-auto !py-1.5 text-xs" aria-label="作品类型">
                  <option value="html_app">网页应用</option>
                  <option value="doc_report">研报文档</option>
                  <option value="image_gallery">图文画廊</option>
                </select>
                <input
                  v-model="editingTags"
                  type="text"
                  class="fc-input min-w-0 flex-1 py-1.5 text-xs"
                  placeholder="标签，用逗号或空格分隔，最多 5 个"
                  aria-label="作品标签"
                  @keyup.enter="saveRename(proj)"
                  @keyup.esc="cancelRename"
                />
                <button
                  type="button"
                  class="fc-btn fc-btn-primary fc-btn-sm shrink-0"
                  :disabled="busyId === proj.id"
                  @click="saveRename(proj)"
                >
                  保存
                </button>
                <button type="button" class="fc-btn fc-btn-sm shrink-0" @click="cancelRename">取消</button>
              </div>
            </div>
            <div v-else class="flex flex-wrap items-center gap-2">
              <NuxtLink :to="`/p/${proj.slug}`" class="min-w-0 max-w-full truncate text-sm font-bold text-[#222222] hover:text-[#FA5C5C]">
                {{ proj.title }}
              </NuxtLink>
              <span class="fc-badge shrink-0" :class="visClass[proj.visibility]">{{ visLabel[proj.visibility] }}</span>
              <span class="fc-badge shrink-0 bg-[#F4F4F4] text-[#606060]">{{ categoryLabel[proj.category] || proj.category }}</span>
            </div>

            <p v-if="proj.summary && editingId !== proj.id" class="mt-1 line-clamp-2 text-xs leading-relaxed text-[#52525B]">
              {{ proj.summary }}
            </p>

            <div v-if="proj.tags?.length" class="mt-1.5 flex flex-wrap items-center gap-1">
              <span
                v-for="tag in proj.tags"
                :key="tag"
                class="inline-flex items-center rounded-[3px] bg-[#F4F4F4] px-1.5 py-0.5 text-[10.5px] font-semibold leading-none text-[#606060]"
              >
                #{{ tag }}
              </span>
            </div>

            <div class="mt-1.5 flex flex-wrap items-center gap-3 text-[11px] text-[#858585]">
              <span>来源：{{ sourcePlatformLabel(proj.source_platform) }}</span>
              <span class="fc-num">{{ proj.node_count }} 个节点</span>
              <span class="fc-num">{{ proj.artifact_count }} 个产物</span>
              <span class="fc-num">更新于 {{ formatDate(proj.updated_at) }}</span>
            </div>
          </div>

          <div class="flex min-w-0 flex-wrap items-center gap-1.5 sm:shrink-0 sm:justify-end">
            <select
              :value="proj.visibility"
              class="fc-select min-w-0 max-w-full !w-auto !py-1 text-xs"
              :disabled="busyId === proj.id"
              aria-label="切换可见性"
              @change="onVisibilitySelect(proj, $event)"
            >
              <option value="private">私密草稿</option>
              <option value="unlisted">仅链接可见</option>
              <option value="public">公开展示</option>
            </select>

            <NuxtLink :to="`/p/${proj.slug}`" class="fc-btn fc-btn-sm shrink-0">查看</NuxtLink>
            <NuxtLink :to="`/studio/${proj.id}`" class="fc-btn fc-btn-sm shrink-0">实验室</NuxtLink>
            <button type="button" class="fc-btn fc-btn-sm shrink-0" @click="startRename(proj)">编辑</button>

            <template v-if="confirmDeleteId === proj.id">
              <button
                type="button"
                class="fc-btn fc-btn-sm shrink-0 !border-[#DC2626] !bg-[#DC2626] !text-white"
                :disabled="busyId === proj.id"
                @click="deleteProject(proj)"
              >
                确认删除
              </button>
              <button type="button" class="fc-btn fc-btn-sm shrink-0" @click="confirmDeleteId = null">取消</button>
            </template>
            <button
              v-else
              type="button"
              class="fc-btn fc-btn-sm shrink-0 !text-[#DC2626] hover:!border-[#FECACA] hover:!bg-[#FEF2F2]"
              @click="confirmDeleteId = proj.id"
            >
              删除
            </button>
          </div>
        </article>
      </div>
    </template>
  </div>
</template>
