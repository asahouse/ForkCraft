<script setup lang="ts">
// 模块职责：作品详情页的「展示舞台」——顶部工具条（返回/分类/全屏/嵌入/下载源码）、
//   沙盒运行 / 研报阅读 / 图片 / 空态四种预览模式，以及底部版本时间轴切换条。
// 渲染模式：随 /p/[slug] SSR 直出；全屏、下载、复制等浏览器交互仅在事件回调中触发，SSR 安全。
// 关键数据流：props 输入 project / nodes / activeArtifactId / sandboxOrigin；
//   组件内部派生 versionArtifacts → activeArtifact → 预览模式与沙盒 src/srcdoc；
//   版本切换经 select-artifact 事件交还父页面统一校验并更新 activeArtifactId。
// 安全边界：真实 UUID 产物拼独立沙盒域名 render URL，demo 产物走 srcdoc（null-origin 沙盒 iframe）；
//   嵌入代码仅授予 allow-scripts，绝不授予同源权限；下载仅打包产物源码字符串，不发网络请求。
import { extractMarkdownHeadings } from '~/utils/markdown'
import {
  PROJECT_UUID_RE,
  buildVersionArtifacts,
  categoryLabel,
  isMarkdownArtifact,
  isPlayableArtifact
} from '~/utils/publicProject'
import type { PublicArtifact, PublicProject, PublicProjectNode } from '~/utils/demoProject'

const props = defineProps<{
  project: PublicProject
  nodes: PublicProjectNode[]
  activeArtifactId: string
  sandboxOrigin: string
}>()

const emit = defineEmits<{
  (e: 'select-artifact', artifactId: string): void
}>()

// ==================== 1. 版本列表与当前产物派生 ====================
const versionArtifacts = computed<PublicArtifact[]>(() => buildVersionArtifacts(props.project))

const activeArtifact = computed<PublicArtifact | null>(() => {
  if (!versionArtifacts.value.length) return null
  return (
    versionArtifacts.value.find((artifact) => artifact.id === props.activeArtifactId) ||
    versionArtifacts.value[versionArtifacts.value.length - 1] ||
    null
  )
})

const activeArtifactIndex = computed(() =>
  versionArtifacts.value.findIndex((artifact) => artifact.id === activeArtifact.value?.id)
)

// 只有真实 UUID 产物才拼沙盒 render URL；demo 产物（demo-solar-v2 等）走 srcdoc 注入。
function resolveArtifactSandboxUrl(artifact: PublicArtifact | null): string {
  if (!artifact) return ''
  if (artifact.sandbox_url) return artifact.sandbox_url
  if (PROJECT_UUID_RE.test(artifact.id)) return `${props.sandboxOrigin}/render/${encodeURIComponent(artifact.id)}`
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

// ==================== 2. 研报 Markdown / 图片 / 预览模式 ====================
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
  const p = props.project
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
  const lastAssistant = [...props.nodes].reverse().find((node) => node.role === 'assistant' && node.content)
  return lastAssistant?.content || p.summary || ''
})

const reportHeadings = computed(() => extractMarkdownHeadings(reportMarkdown.value))

const activeImageUrl = computed(() => {
  const artifact = activeArtifact.value
  if (!artifact || artifact.artifact_type.toLowerCase() !== 'image') return ''
  return artifact.oss_url || artifact.sandbox_url || ''
})

const isDocReport = computed(() => props.project.category === 'doc_report')

const activeArtifactMode = computed<'sandbox' | 'markdown' | 'image' | 'empty'>(() => {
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
  emit('select-artifact', artifactId)
}

// ==================== 3. 源码下载 ====================
const downloadSource = computed<{ content: string; ext: string; mime: string } | null>(() => {
  const artifact = activeArtifact.value
  const source = artifact?.source_code && artifact.source_code.trim() ? artifact.source_code : ''
  if (source) {
    const type = (artifact?.artifact_type || '').toLowerCase()
    if (type === 'html') return { content: source, ext: 'html', mime: 'text/html' }
    if (type === 'svg') return { content: source, ext: 'svg', mime: 'image/svg+xml' }
    return { content: source, ext: 'md', mime: 'text/markdown' }
  }
  if (reportMarkdown.value.trim()) {
    return { content: reportMarkdown.value, ext: 'md', mime: 'text/markdown' }
  }
  return null
})

function downloadSourceFile() {
  const info = downloadSource.value
  if (!info || typeof document === 'undefined') return
  const safeSlug = (props.project.slug || 'forkcraft-artifact').replace(/[^A-Za-z0-9_-]+/g, '-')
  const blob = new Blob([info.content], { type: `${info.mime};charset=utf-8` })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = `${safeSlug}.${info.ext}`
  document.body.appendChild(link)
  link.click()
  link.remove()
  setTimeout(() => URL.revokeObjectURL(url), 1000)
}

// ==================== 4. 嵌入代码与复制 ====================
const showEmbed = ref(false)
const copiedEmbed = ref(false)
let embedCopyTimer: ReturnType<typeof setTimeout> | null = null

// 嵌入代码只授予 allow-scripts：产物在独立沙盒域名中运行，绝不授予同源权限。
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

// ==================== 5. 舞台全屏 ====================
const stageRef = ref<HTMLElement | null>(null)
const isStageFullscreen = ref(false)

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

onMounted(() => {
  if (typeof document === 'undefined') return
  document.addEventListener('fullscreenchange', syncStageFullscreen)
})

onBeforeUnmount(() => {
  if (typeof document !== 'undefined') {
    document.removeEventListener('fullscreenchange', syncStageFullscreen)
  }
  if (embedCopyTimer) {
    clearTimeout(embedCopyTimer)
    embedCopyTimer = null
  }
})

// 版本切换（父层重置 activeArtifactId）时收起嵌入面板，避免展示旧版本的嵌入代码。
watch(
  () => props.activeArtifactId,
  () => {
    showEmbed.value = false
  }
)
</script>

<template>
  <div>
    <div class="detail-toolbar">
      <NuxtLink to="/" class="inline-flex items-center gap-1.5 text-xs font-semibold text-[#52525B] transition-colors hover:text-[#18181B]">
        <span aria-hidden="true">←</span>
        <span>发现作品</span>
      </NuxtLink>
      <div class="flex flex-wrap items-center gap-2">
        <span class="fc-badge bg-[#F2F1ED] text-[#52525B]">{{ categoryLabel(project.category) }}</span>
        <slot name="toolbar-badges"></slot>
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
        <button
          v-if="downloadSource"
          type="button"
          class="fc-btn fc-btn-secondary fc-btn-sm"
          @click="downloadSourceFile"
        >
          下载源码
        </button>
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

    <div ref="stageRef" class="detail-stage w-full max-w-full overflow-x-hidden">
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
  </div>
</template>

<style scoped>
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
</style>