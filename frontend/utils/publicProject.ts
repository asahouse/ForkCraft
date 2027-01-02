// 模块职责：公开作品详情页的纯函数工具集——版本产物列表构建、初始展示版本选择（默认版本优先）、
//   富文本产物识别与展示文案格式化，供 /p/[slug] 页面及其 Stage/Timeline/Sidebar 子组件共享。
// 渲染模式：SSR / SPA 通用（纯函数，不依赖浏览器 API）。
// 关键数据流：PublicProject（真实接口或 demo 兜底）→ buildVersionArtifacts 版本时间轴 →
//   pickInitialArtifactId 按 default_artifact_id → default_node_id → 最新版本 的优先级选初始版本；
//   detectNodeRichContent 供时间轴预计算每轮的富产物卡片信息（避免模板内重复解析）。
// 安全边界：不做任何网络请求与 DOM 操作；产物源码仅作为字符串透传，渲染隔离由 SandboxFrame 负责。
import type { PublicArtifact, PublicProject, PublicProjectNode } from './demoProject'

export const PROJECT_UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i

export function isPlayableArtifact(artifact: PublicArtifact): boolean {
  const type = (artifact.artifact_type || '').toLowerCase()
  return type === 'html' || type === 'svg'
}

export function isMarkdownArtifact(artifact: PublicArtifact): boolean {
  const type = (artifact.artifact_type || '').toLowerCase()
  return type === 'markdown' || type === 'mermaid'
}

export function artifactSortValue(artifact: PublicArtifact): number {
  if (!artifact.created_at) return 0
  const value = new Date(artifact.created_at).getTime()
  return Number.isNaN(value) ? 0 : value
}

// 版本时间轴候选列表：研报只取 markdown；其余优先可运行产物（html/svg），没有再退回全部产物。
export function buildVersionArtifacts(p: PublicProject | null): PublicArtifact[] {
  if (!p) return []
  const list = p.artifacts || []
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
}

export function pickLatestArtifactId(p: PublicProject | null): string {
  const list = buildVersionArtifacts(p)
  return list.length ? list[list.length - 1].id : ''
}

// 初始展示版本优先级（P0 修复）：作者设定的 default_artifact_id（须在候选列表内）→
// default_node_id 对应轮次的产物 → 时间轴最新版本。绝不因“最新”覆盖作者显式指定的默认版本。
export function pickInitialArtifactId(p: PublicProject | null): string {
  if (!p) return ''
  const list = buildVersionArtifacts(p)
  if (!list.length) return p.default_artifact_id || ''

  const defaultArtifactId = p.default_artifact_id || ''
  if (defaultArtifactId && list.some((artifact) => artifact.id === defaultArtifactId)) {
    return defaultArtifactId
  }

  const defaultNodeId = p.default_node_id || ''
  if (defaultNodeId) {
    const nodes = p.conversation_nodes?.length ? p.conversation_nodes : p.nodes || []
    const defaultNode = nodes.find((node) => node.id === defaultNodeId)
    const nodeArtifactId = defaultNode?.artifact_id || ''
    if (nodeArtifactId && list.some((artifact) => artifact.id === nodeArtifactId)) {
      return nodeArtifactId
    }
  }

  return list[list.length - 1].id
}

export function categoryLabel(category?: string): string {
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

export function visibilityLabel(value?: string): string {
  if (!value) return '—'
  return visibilityLabels[value] || value
}

export function formatDateTime(iso?: string): string {
  if (!iso) return '—'
  const date = new Date(iso)
  if (Number.isNaN(date.getTime())) return '—'
  const year = date.getUTCFullYear()
  const month = String(date.getUTCMonth() + 1).padStart(2, '0')
  const day = String(date.getUTCDate()).padStart(2, '0')
  return `${year}-${month}-${day}`
}

export function formatLatency(ms?: number): string {
  if (!ms || ms <= 0) return ''
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

export function nodeTokenTotal(node: PublicProjectNode): number {
  return (node.token_in || 0) + (node.token_out || 0)
}

export interface RichContentInfo {
  kind: 'html' | 'markdown'
  title: string
  content: string
  introText: string
  sandboxUrl: string
  lines: number
  chars: number
}

// 识别助手轮次里的富产物（HTML 源码 / Markdown 全文）：
// 优先信任节点关联产物的类型，其次探测正文中的 ```html 围栏、DOCTYPE 与 Markdown 标题/表格。
// resolveSandboxUrl 由调用方注入（demo 产物返回空串走 srcdoc，真实 UUID 产物拼远程沙盒地址）。
export function detectNodeRichContent(
  node: PublicProjectNode,
  artifacts: PublicArtifact[],
  resolveSandboxUrl: (artifact: PublicArtifact | null) => string
): RichContentInfo | null {
  if (node.role !== 'assistant') return null
  const raw = node.content || ''
  const linked = node.artifact_id ? artifacts.find((a) => a.id === node.artifact_id) || null : null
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
      sandboxUrl: resolveSandboxUrl(linked),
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