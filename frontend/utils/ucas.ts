// 模块职责：UCAS v1.0（ForkCraft 统一对话契约，JSON 字段 snake_case）的前端归一化与导入分析。
// 渲染模式：SSR / SPA 通用（纯函数，仅依赖 TextEncoder 等标准 API）。
// 关键数据流：异构导出（UCAS JSON / mapping 对话树 JSON / 通用 messages JSON / Markdown 对话 / 单文件 HTML）
//   → 格式嗅探 → 归一化为 UCASDocument → 平台 / 类别推断 → 导入向导预览，用户确认后提交 Go 后端。
// 安全边界：本模块只做结构校验与归一化，绝不执行用户 HTML/JS（渲染仅允许在跨域沙盒中进行）；
//   redaction_stats 仅承载两类脱敏计数（secrets_masked 密钥类 / pii_masked 个人隐私类），真正的脱敏、
//   公开前 PII 复扫与内容机审由 Go 服务端强制执行；新作品默认 private，可见性不在此处决定。
// 章节地图：1 契约常量/类型 → 2 类型守卫/助手 → 3 文档归一化 → 4 Markdown 对话解析 → 5 mapping 对话树转换
//   → 6 parseToUCAS 入口 → 7 导入分析类型/平台推断规则 → 8 文本提取/产物扫描 → 9 单文件 HTML 导入
//   → 10 通用 JSON 兼容层 → 11 各格式分析器 → 12 综合入口与上下文覆写。
// ==================== 1. 契约常量与类型定义 ====================
export const UCAS_SCHEMA_VERSION = '1.0' as const
// 容量上限与 Go 后端校验对齐：前端提前拒绝，避免白白上传并保证两端报错口径一致。
export const MAX_UCAS_NODES = 100
export const MAX_ARTIFACT_BYTES = 524288
export const MAX_TITLE_RUNES = 200

export const VALID_SOURCE_PLATFORMS = [
  'qoder',
  'trae',
  'minimax',
  'workbuddy',
  'claude',
  'chatgpt',
  'cursor',
  'deepseek',
  'doubao',
  'kimi',
  'qwen',
  'zhipu',
  'yuanbao',
  'wenxin',
  'stepfun',
  'manual'
] as const
export type UCASSourcePlatform = (typeof VALID_SOURCE_PLATFORMS)[number]

export const VALID_CATEGORIES = ['html_app', 'doc_report', 'image_gallery'] as const
export type UCASCategory = (typeof VALID_CATEGORIES)[number]

export const VALID_ROLES = ['system', 'user', 'assistant'] as const
export type UCASRole = (typeof VALID_ROLES)[number]

export const VALID_ARTIFACT_TYPES = ['html', 'svg', 'mermaid', 'markdown', 'image'] as const
export type UCASArtifactType = (typeof VALID_ARTIFACT_TYPES)[number]

export interface UCASRedactionStats {
  secrets_masked: number
  pii_masked: number
}

export interface UCASArtifact {
  artifact_type: UCASArtifactType
  title: string
  source_code: string
  meta?: unknown
}

export interface UCASNode {
  client_id: string
  parent_client_id: string | null
  branch_label: string
  role: UCASRole
  content: string
  reasoning: string | null
  model_name: string | null
  artifacts: UCASArtifact[]
}

export interface UCASDocument {
  schema_version: '1.0'
  source_platform: UCASSourcePlatform
  source_url: string
  title: string
  category: UCASCategory
  exported_at: string
  redaction_confirmed: boolean
  redaction_stats: UCASRedactionStats
  nodes: UCASNode[]
}

export interface ParseToUCASOptions {
  sourcePlatform?: string
  category?: string
}

// ==================== 2. 类型守卫与通用助手 ====================
const textEncoder = new TextEncoder()

// 按 UTF-8 字节数而非 string.length 计量：中文占多字节，512KB 限制必须与后端同口径。
function utf8ByteLength(value: string): number {
  return textEncoder.encode(value).length
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value)
}

function isSourcePlatform(value: unknown): value is UCASSourcePlatform {
  return typeof value === 'string' && (VALID_SOURCE_PLATFORMS as readonly string[]).includes(value)
}

function isCategory(value: unknown): value is UCASCategory {
  return typeof value === 'string' && (VALID_CATEGORIES as readonly string[]).includes(value)
}

function isRole(value: unknown): value is UCASRole {
  return typeof value === 'string' && (VALID_ROLES as readonly string[]).includes(value)
}

function isArtifactType(value: unknown): value is UCASArtifactType {
  return typeof value === 'string' && (VALID_ARTIFACT_TYPES as readonly string[]).includes(value)
}

// 按 Unicode 码点（Array.from）截断，避免切断代理对（emoji 等）产生乱码。
function truncateRunes(value: string, max: number): string {
  const runes = Array.from(value)
  if (runes.length <= max) return value
  return runes.slice(0, max).join('')
}

function toNonNegativeInt(value: unknown): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return 0
  return Math.floor(value)
}

// ==================== 3. 标题 / 类别推导与 UCAS 文档归一化 ====================
// 标题兜底：取首条 user 消息的首个非空行，剥掉 Markdown 标题标记后截断到 60 字。
function deriveTitle(nodes: UCASNode[]): string {
  const source = nodes.find((node) => node.role === 'user') ?? nodes[0]
  if (!source) return '未命名对话'
  const firstLine = source.content
    .split(/\r?\n/)
    .map((line) => line.trim())
    .find((line) => line.length > 0)
  if (!firstLine) return '未命名对话'
  const cleaned = firstLine.replace(/^#{1,6}\s*/, '').trim()
  return truncateRunes(cleaned, 60) || '未命名对话'
}

// 类别粗判（归一化路径）：出现 HTML/SVG/Mermaid 等可渲染产物即归 html_app，否则 doc_report。
function detectCategory(nodes: UCASNode[]): UCASCategory {
  for (const node of nodes) {
    for (const artifact of node.artifacts) {
      if (
        artifact.artifact_type === 'html' ||
        artifact.artifact_type === 'svg' ||
        artifact.artifact_type === 'mermaid'
      ) {
        return 'html_app'
      }
    }
    if (/```(?:html|htm|svg|xml|mermaid)\b/i.test(node.content)) {
      return 'html_app'
    }
    if (/<(?:!doctype\s+html|html|body)[\s>]/i.test(node.content)) {
      return 'html_app'
    }
  }
  return 'doc_report'
}

function normalizeArtifact(rawArtifact: unknown, nodeIndex: number, artifactIndex: number): UCASArtifact {
  if (!isRecord(rawArtifact)) {
    throw new Error(`第 ${nodeIndex + 1} 个对话节点的第 ${artifactIndex + 1} 个产物格式非法。`)
  }
  if (!isArtifactType(rawArtifact.artifact_type)) {
    throw new Error(`第 ${nodeIndex + 1} 个对话节点的第 ${artifactIndex + 1} 个产物 artifact_type 非法。`)
  }
  const sourceCode = typeof rawArtifact.source_code === 'string' ? rawArtifact.source_code : ''
  if (utf8ByteLength(sourceCode) > MAX_ARTIFACT_BYTES) {
    throw new Error(
      `第 ${nodeIndex + 1} 个对话节点的第 ${artifactIndex + 1} 个产物源码超过 512KB 限制，请精简后再导入。`
    )
  }
  const artifact: UCASArtifact = {
    artifact_type: rawArtifact.artifact_type,
    title: typeof rawArtifact.title === 'string' ? rawArtifact.title : '',
    source_code: sourceCode
  }
  if (rawArtifact.meta !== undefined) {
    artifact.meta = rawArtifact.meta
  }
  return artifact
}

function normalizeNode(rawNode: unknown, index: number, seenClientIDs: Set<string>): UCASNode {
  if (!isRecord(rawNode)) {
    throw new Error(`第 ${index + 1} 个对话节点格式非法。`)
  }
  if (!isRole(rawNode.role)) {
    throw new Error(`第 ${index + 1} 个对话节点 role 非法，仅支持 system / user / assistant。`)
  }
  if (typeof rawNode.content !== 'string' || rawNode.content.trim() === '') {
    throw new Error(`第 ${index + 1} 个对话节点 content 不能为空。`)
  }

  // client_id 缺失时自动生成 n{序号} 并跳过已占用值；重复 id 直接报错——
  // parent_client_id 的树引用依赖唯一性，重复会使分支结构产生歧义。
  let clientID = typeof rawNode.client_id === 'string' ? rawNode.client_id.trim() : ''
  if (!clientID) {
    let n = index + 1
    while (seenClientIDs.has(`n${n}`)) n++
    clientID = `n${n}`
  }
  if (seenClientIDs.has(clientID)) {
    throw new Error(`第 ${index + 1} 个对话节点存在重复的 client_id。`)
  }
  seenClientIDs.add(clientID)

  let parentClientID: string | null = null
  if (rawNode.parent_client_id !== undefined && rawNode.parent_client_id !== null) {
    if (typeof rawNode.parent_client_id !== 'string') {
      throw new Error(`第 ${index + 1} 个对话节点 parent_client_id 非法。`)
    }
    const trimmed = rawNode.parent_client_id.trim()
    parentClientID = trimmed === '' ? null : trimmed
  }

  let artifacts: UCASArtifact[] = []
  if (rawNode.artifacts !== undefined && rawNode.artifacts !== null) {
    if (!Array.isArray(rawNode.artifacts)) {
      throw new Error(`第 ${index + 1} 个对话节点的 artifacts 必须为数组。`)
    }
    artifacts = rawNode.artifacts.map((artifact, artifactIndex) =>
      normalizeArtifact(artifact, index, artifactIndex)
    )
  }

  return {
    client_id: clientID,
    parent_client_id: parentClientID,
    branch_label:
      typeof rawNode.branch_label === 'string' && rawNode.branch_label.trim() !== ''
        ? rawNode.branch_label.trim()
        : 'main',
    role: rawNode.role,
    content: rawNode.content,
    reasoning: typeof rawNode.reasoning === 'string' ? rawNode.reasoning : null,
    model_name: typeof rawNode.model_name === 'string' ? rawNode.model_name : null,
    artifacts
  }
}

// 字段优先级：调用方显式指定 > 文档自声明 > 默认推导（manual / 自动类别 / 当前时间）。
// redaction_confirmed 仅严格 === true 才透传，其余取值一律视为未确认脱敏。
function normalizeUCASDocument(
  input: Record<string, unknown>,
  requestedPlatform?: UCASSourcePlatform,
  requestedCategory?: UCASCategory
): UCASDocument {
  const version = input.schema_version === undefined ? UCAS_SCHEMA_VERSION : input.schema_version
  if (version !== UCAS_SCHEMA_VERSION) {
    throw new Error(`不支持的 UCAS schema_version：${String(version)}（当前仅支持 1.0）。`)
  }
  if (!Array.isArray(input.nodes)) {
    throw new Error('UCAS JSON 缺少 nodes 数组。')
  }
  if (input.nodes.length < 1 || input.nodes.length > MAX_UCAS_NODES) {
    throw new Error(
      `UCAS 对话节点数量必须在 1–${MAX_UCAS_NODES} 之间（当前 ${input.nodes.length} 个）。`
    )
  }

  const seenClientIDs = new Set<string>()
  const nodes = input.nodes.map((rawNode, index) =>
    normalizeNode(rawNode, index, seenClientIDs)
  )

  let sourcePlatform: UCASSourcePlatform
  if (requestedPlatform) {
    sourcePlatform = requestedPlatform
  } else if (isSourcePlatform(input.source_platform)) {
    sourcePlatform = input.source_platform
  } else if (input.source_platform === undefined || input.source_platform === '') {
    sourcePlatform = 'manual'
  } else {
    throw new Error(
      `source_platform 非法：仅支持 ${VALID_SOURCE_PLATFORMS.join(' / ')}。`
    )
  }

  let category: UCASCategory
  if (requestedCategory) {
    category = requestedCategory
  } else if (isCategory(input.category)) {
    category = input.category
  } else if (input.category === undefined || input.category === '') {
    category = detectCategory(nodes)
  } else {
    throw new Error('category 非法：仅支持 html_app / doc_report / image_gallery。')
  }

  const rawStats = isRecord(input.redaction_stats) ? input.redaction_stats : {}
  const titleInput = typeof input.title === 'string' ? input.title.trim() : ''

  return {
    schema_version: UCAS_SCHEMA_VERSION,
    source_platform: sourcePlatform,
    source_url: typeof input.source_url === 'string' ? input.source_url : '',
    title: truncateRunes(titleInput || deriveTitle(nodes), MAX_TITLE_RUNES),
    category,
    exported_at:
      typeof input.exported_at === 'string' && input.exported_at.trim() !== ''
        ? input.exported_at
        : new Date().toISOString(),
    redaction_confirmed: input.redaction_confirmed === true,
    redaction_stats: {
      secrets_masked: toNonNegativeInt(rawStats.secrets_masked),
      pii_masked: toNonNegativeInt(rawStats.pii_masked)
    },
    nodes
  }
}

// ==================== 4. Markdown 对话解析（角色头识别） ====================
function mapRoleKeyword(keyword: string): UCASRole {
  switch (keyword.toLowerCase()) {
    case 'user':
    case '用户':
      return 'user'
    case 'assistant':
    case '助手':
      return 'assistant'
    default:
      return 'system'
  }
}

// 兼容异构导出的角色头形态：中英文角色名、**加粗**、全 / 半角冒号、「## 角色」标题；
// 仅标题形态允许「角色名独占一行」，普通文本行必须带冒号，降低把正文误判为角色头的概率。
function matchRoleHeader(line: string): { role: UCASRole; rest: string } | null {
  const trimmed = line.trim()
  if (!trimmed) return null

  let candidate = trimmed
  let isHeading = false
  const heading = /^#{1,6}\s*(.*)$/.exec(trimmed)
  if (heading) {
    isHeading = true
    candidate = heading[1].trim()
  }

  const withColon =
    /^\*{0,2}\s*(User|Assistant|System|用户|助手|系统)\s*\*{0,2}\s*[:：]\s*\*{0,2}\s*(.*)$/i.exec(
      candidate
    )
  if (withColon) {
    return { role: mapRoleKeyword(withColon[1]), rest: withColon[2].trim() }
  }

  if (isHeading) {
    const headerOnly = /^\*{0,2}\s*(User|Assistant|System|用户|助手|系统)\s*\*{0,2}$/i.exec(
      candidate
    )
    if (headerOnly) {
      return { role: mapRoleKeyword(headerOnly[1]), rest: '' }
    }
  }
  return null
}

function trimBlankLines(lines: string[]): string {
  let start = 0
  let end = lines.length
  while (start < end && lines[start].trim() === '') start++
  while (end > start && lines[end - 1].trim() === '') end--
  return lines.slice(start, end).join('\n')
}

// 按角色头把多轮对话切块，压平为线性 main 链（parent 指向上一节点）；
// 解析产物一律 redaction_confirmed=false，要求用户先走脱敏确认再提交。
function parseMarkdownDialogue(
  input: string,
  requestedPlatform?: UCASSourcePlatform,
  requestedCategory?: UCASCategory
): UCASDocument {
  const lines = input.replace(/\r\n?/g, '\n').split('\n')
  const blocks: { role: UCASRole; lines: string[] }[] = []
  let current: { role: UCASRole; lines: string[] } | null = null

  for (const line of lines) {
    const header = matchRoleHeader(line)
    if (header) {
      if (current) blocks.push(current)
      current = { role: header.role, lines: [] }
      if (header.rest !== '') current.lines.push(header.rest)
      continue
    }
    if (current) current.lines.push(line)
  }
  if (current) blocks.push(current)

  const nodes: UCASNode[] = []
  for (const block of blocks) {
    const content = trimBlankLines(block.lines)
    if (content.trim() === '') continue
    const index = nodes.length
    const clientID = `n${index + 1}`
    nodes.push({
      client_id: clientID,
      parent_client_id: index === 0 ? null : `n${index}`,
      branch_label: 'main',
      role: block.role,
      content,
      reasoning: null,
      model_name: null,
      artifacts: []
    })
  }

  if (nodes.length === 0) {
    throw new Error(
      '未识别到有效的对话轮次：请使用 User: / Assistant: 或 ## User / ## Assistant 分隔对话内容。'
    )
  }
  if (nodes.length > MAX_UCAS_NODES) {
    throw new Error(
      `对话节点数量必须在 1–${MAX_UCAS_NODES} 之间（当前 ${nodes.length} 个）。`
    )
  }

  return {
    schema_version: UCAS_SCHEMA_VERSION,
    source_platform: requestedPlatform ?? 'manual',
    source_url: '',
    title: truncateRunes(deriveTitle(nodes), MAX_TITLE_RUNES),
    category: requestedCategory ?? detectCategory(nodes),
    exported_at: new Date().toISOString(),
    redaction_confirmed: false,
    redaction_stats: { secrets_masked: 0, pii_masked: 0 },
    nodes
  }
}

// ==================== 5. conversations.json（mapping 对话树）转换 ====================
interface ChatGPTMappingNode {
  id?: unknown
  parent?: unknown
  children?: unknown
  message?: unknown
}

// 以 mapping 字段识别官方导出；支持单会话对象、会话数组、{conversations:[…]} 三种包装。
function isChatGPTConversation(value: unknown): value is Record<string, unknown> {
  return isRecord(value) && isRecord(value.mapping)
}

function isChatGPTExport(value: unknown): boolean {
  if (Array.isArray(value)) return value.some(isChatGPTConversation)
  if (!isRecord(value)) return false
  if (isChatGPTConversation(value)) return true
  if (Array.isArray(value.conversations)) {
    return value.conversations.some(isChatGPTConversation)
  }
  return false
}

function extractChatGPTConversations(parsed: unknown): Record<string, unknown>[] {
  if (Array.isArray(parsed)) return parsed.filter(isChatGPTConversation)
  if (isRecord(parsed)) {
    if (isChatGPTConversation(parsed)) return [parsed]
    if (Array.isArray(parsed.conversations)) {
      return parsed.conversations.filter(isChatGPTConversation)
    }
  }
  return []
}

function mapChatGPTRole(role: unknown): UCASRole | null {
  switch (role) {
    case 'system':
      return 'system'
    case 'user':
      return 'user'
    case 'assistant':
      return 'assistant'
    default:
      return null
  }
}

// content 兼容 string / {parts:[…]} / {content_type:'code',text} / {text} 等历史结构。
function extractChatGPTContent(content: unknown): string {
  if (typeof content === 'string') return content
  if (!isRecord(content)) return ''
  if (content.content_type === 'code' && typeof content.text === 'string') {
    return content.text
  }
  if (Array.isArray(content.parts)) {
    const segments: string[] = []
    for (const part of content.parts) {
      if (typeof part === 'string') {
        segments.push(part)
      } else if (isRecord(part) && typeof part.text === 'string') {
        segments.push(part.text)
      }
    }
    return segments.join('')
  }
  if (typeof content.text === 'string') return content.text
  return ''
}

// mapping 是含「编辑 / 重新生成」分支的对话树，这里按 DFS 压平为节点序列：
// children 优先，缺失时用 parent 反向推导子列表；visited 防环；
// is_visually_hidden_from_conversation 的系统隐藏消息不导入。
function convertChatGPTMapping(conversation: Record<string, unknown>): UCASNode[] {
  const mapping = conversation.mapping as Record<string, unknown>
  const entries = Object.entries(mapping).filter((entry): entry is [string, ChatGPTMappingNode] =>
    isRecord(entry[1])
  )
  if (entries.length === 0) return []

  const ids = new Set(entries.map(([id]) => id))
  const parentDerived = new Map<string, string[]>()
  const roots: string[] = []

  for (const [id, node] of entries) {
    const parent = typeof node.parent === 'string' ? node.parent : ''
    if (parent && ids.has(parent)) {
      const list = parentDerived.get(parent) ?? []
      list.push(id)
      parentDerived.set(parent, list)
    } else {
      roots.push(id)
    }
  }
  if (roots.length === 0) roots.push(entries[0][0])

  const nodes: UCASNode[] = []
  const visited = new Set<string>()
  let counter = 0

  const childrenOf = (id: string, node: ChatGPTMappingNode): string[] => {
    if (Array.isArray(node.children)) {
      const explicit = node.children.filter(
        (child): child is string => typeof child === 'string' && ids.has(child)
      )
      if (explicit.length > 0) return explicit
    }
    return parentDerived.get(id) ?? []
  }

  const traverse = (mappingID: string, parentClientID: string | null): void => {
    if (visited.has(mappingID)) return
    visited.add(mappingID)
    const rawNode = mapping[mappingID]
    if (!isRecord(rawNode)) return
    const node = rawNode as ChatGPTMappingNode
    let nextParent = parentClientID

    const message = isRecord(node.message) ? node.message : null
    if (message) {
      const author = isRecord(message.author) ? message.author : null
      const role = mapChatGPTRole(author?.role)
      const metadata = isRecord(message.metadata) ? message.metadata : null
      const hidden = metadata?.is_visually_hidden_from_conversation === true
      const content = role && !hidden ? extractChatGPTContent(message.content) : ''
      if (role && content.trim() !== '') {
        counter++
        const clientID = `cg_${counter}`
        nodes.push({
          client_id: clientID,
          parent_client_id: nextParent,
          branch_label: 'main',
          role,
          content,
          reasoning: null,
          model_name: null,
          artifacts: []
        })
        nextParent = clientID
      }
    }

    for (const childID of childrenOf(mappingID, node)) {
      traverse(childID, nextParent)
    }
  }

  // 主遍历后再兜底扫一遍孤儿节点，保证父引用断裂的消息不被静默丢弃
  for (const root of roots) traverse(root, null)
  for (const [id] of entries) {
    if (!visited.has(id)) traverse(id, null)
  }
  return nodes
}

// 导出文件可能含多个会话：取节点数最多且不超过 1–100 限制的一个；
// 全部超限时用最大节点数报错，提示用户先精简对话。
function convertChatGPTExport(
  parsed: unknown,
  requestedPlatform?: UCASSourcePlatform,
  requestedCategory?: UCASCategory
): UCASDocument {
  const conversations = extractChatGPTConversations(parsed)
  if (conversations.length === 0) {
    throw new Error('未在 conversations.json 中找到有效的对话。')
  }

  let bestWithinLimit: { conversation: Record<string, unknown>; nodes: UCASNode[] } | null = null
  let largestCount = 0

  for (const conversation of conversations) {
    const nodes = convertChatGPTMapping(conversation)
    if (nodes.length > largestCount) largestCount = nodes.length
    if (nodes.length === 0 || nodes.length > MAX_UCAS_NODES) continue
    if (!bestWithinLimit || nodes.length > bestWithinLimit.nodes.length) {
      bestWithinLimit = { conversation, nodes }
    }
  }

  if (!bestWithinLimit) {
    if (largestCount > MAX_UCAS_NODES) {
      throw new Error(
        `对话节点数量必须在 1–${MAX_UCAS_NODES} 之间（当前 ${largestCount} 个），请先精简对话后再导入。`
      )
    }
    throw new Error(
      '未在 conversations.json 中提取到有效的对话消息（仅支持 user / assistant / system 文本消息）。'
    )
  }

  const { conversation, nodes } = bestWithinLimit
  const rawTitle = typeof conversation.title === 'string' ? conversation.title.trim() : ''

  return {
    schema_version: UCAS_SCHEMA_VERSION,
    source_platform: requestedPlatform ?? 'chatgpt',
    source_url: '',
    title: truncateRunes(rawTitle || deriveTitle(nodes), MAX_TITLE_RUNES),
    category: requestedCategory ?? detectCategory(nodes),
    exported_at: new Date().toISOString(),
    redaction_confirmed: false,
    redaction_stats: { secrets_masked: 0, pii_masked: 0 },
    nodes
  }
}

// ==================== 6. parseToUCAS 统一解析入口 ====================
export function parseToUCAS(raw: string, opts: ParseToUCASOptions = {}): UCASDocument {
  const input = (raw ?? '').trim()
  if (!input) {
    throw new Error(
      '输入内容为空：请粘贴标准 UCAS JSON、ChatGPT conversations.json 或 Markdown 对话。'
    )
  }

  const requestedPlatform = isSourcePlatform(opts.sourcePlatform) ? opts.sourcePlatform : undefined
  const requestedCategory = isCategory(opts.category) ? opts.category : undefined

  // 嗅探顺序：UCAS 标准包（有 schema_version/nodes 且无 mapping）→ mapping 树导出 → Markdown 对话；
  // 排除 mapping 键可防止携带多余字段的 JSON 被误判为 mapping 对话树。
  if (input.startsWith('{') || input.startsWith('[')) {
    let parsed: unknown
    try {
      parsed = JSON.parse(input)
    } catch {
      throw new Error(
        'JSON 解析失败：请检查内容是否为合法的 UCAS v1.0 或 ChatGPT conversations.json。'
      )
    }

    if (
      isRecord(parsed) &&
      !('mapping' in parsed) &&
      ('schema_version' in parsed || 'nodes' in parsed)
    ) {
      return normalizeUCASDocument(parsed, requestedPlatform, requestedCategory)
    }
    if (isChatGPTExport(parsed)) {
      return convertChatGPTExport(parsed, requestedPlatform, requestedCategory)
    }
    throw new Error(
      '无法识别的 JSON 格式：仅支持标准 UCAS v1.0 JSON 或 ChatGPT conversations.json。'
    )
  }

  return parseMarkdownDialogue(input, requestedPlatform, requestedCategory)
}

// ==================== 7. 导入分析：类型与平台推断规则 ====================
export type ImportDetectedFormat =
  | 'ucas_json'
  | 'chatgpt_json'
  | 'generic_json'
  | 'markdown_dialogue'
  | 'markdown_doc'
  | 'html_file'

export interface DetectedArtifactSummary {
  type: UCASArtifactType
  title: string
  nodeIndex: number
}

export interface ImportAnalysisResult {
  doc: UCASDocument
  detectedFormat: ImportDetectedFormat
  detectedFormatLabel: string
  detectedPlatform: UCASSourcePlatform | null
  platformConfidence: 'explicit' | 'inferred' | 'unknown'
  platformReason: string
  detectedCategory: UCASCategory
  categoryReason: string
  detectedArtifacts: DetectedArtifactSummary[]
  turnCount: number
}

export interface AnalyzeImportInput {
  content: string
  fileName?: string
  mimeType?: string
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
}

const FORMAT_LABELS: Record<ImportDetectedFormat, string> = {
  ucas_json: 'ForkCraft 标准对话包 (UCAS JSON)',
  chatgpt_json: 'ChatGPT 官方导出文件 (.json)',
  generic_json: '通用 AI 对话导出 (.json)',
  markdown_dialogue: 'Markdown 多轮对话记录',
  markdown_doc: 'Markdown 文稿 / 研报',
  html_file: '单文件 HTML 网页'
}

const IMAGE_GALLERY_MAX_TEXT_LENGTH = 2000

interface PlatformKeywordRule {
  platform: Exclude<UCASSourcePlatform, 'manual'>
  pattern: RegExp
}

// 规则顺序即匹配优先级（命中即返回）：辨识度高的品牌词在前，
// 宽泛的通用模型词放最后，避免通用词抢先命中而误判平台归属。
const PLATFORM_KEYWORD_RULES: PlatformKeywordRule[] = [
  { platform: 'qoder', pattern: /\bqoder\b|qoderwork/i },
  { platform: 'trae', pattern: /\btrae\b|trae\.cn|trae\.ai/i },
  { platform: 'workbuddy', pattern: /workbuddy|codebuddy/i },
  { platform: 'minimax', pattern: /minimax|hailuo|海螺/i },
  { platform: 'cursor', pattern: /\bcursor\b/i },
  { platform: 'deepseek', pattern: /deepseek|深度求索/i },
  { platform: 'doubao', pattern: /doubao|豆包/i },
  { platform: 'kimi', pattern: /kimi|moonshot|月之暗面/i },
  { platform: 'qwen', pattern: /qwen|tongyi|通义千问|通义/i },
  { platform: 'zhipu', pattern: /zhipu|chatglm|智谱|清言|\bglm\b/i },
  { platform: 'yuanbao', pattern: /yuanbao|hunyuan|元宝|混元/i },
  { platform: 'wenxin', pattern: /wenxin|ernie|文心|千帆/i },
  { platform: 'stepfun', pattern: /stepfun|yuewen|阶跃|跃问/i },
  { platform: 'claude', pattern: /claude|anthropic/i },
  { platform: 'chatgpt', pattern: /chatgpt|openai|\bgpt\b|\bgpt[-_ ]?\d/i }
]

type PlatformConfidence = 'explicit' | 'inferred' | 'unknown'

interface PlatformInference {
  platform: UCASSourcePlatform | null
  confidence: PlatformConfidence
  reason: string
}

function inferPlatformFromText(text: string): Exclude<UCASSourcePlatform, 'manual'> | null {
  if (!text) return null
  for (const rule of PLATFORM_KEYWORD_RULES) {
    if (rule.pattern.test(text)) return rule.platform
  }
  return null
}

// 兼容 Windows 反斜杠路径：取最后一段再拆扩展名，扩展名统一小写。
function splitFileName(fileName?: string): { extension: string; baseName: string } {
  const raw = (fileName ?? '').trim()
  if (!raw) return { extension: '', baseName: '' }
  const leaf = raw.split(/[\\/]/).pop() ?? ''
  const dot = leaf.lastIndexOf('.')
  if (dot > 0 && dot < leaf.length - 1) {
    return { extension: leaf.slice(dot + 1).toLowerCase(), baseName: leaf.slice(0, dot).trim() }
  }
  return { extension: '', baseName: leaf.trim() }
}

// ==================== 8. 文本提取、产物扫描与类别 / 平台推断 ====================
// 仅还原常见实体用于 <title> 纯文本展示，不是通用 HTML 解码器（不处理数字实体）。
function decodeBasicHtmlEntities(value: string): string {
  return value
    .replace(/&nbsp;/gi, ' ')
    .replace(/&amp;/gi, '&')
    .replace(/&lt;/gi, '<')
    .replace(/&gt;/gi, '>')
    .replace(/&quot;/gi, '"')
    .replace(/&#39;|&apos;/gi, "'")
}

function extractHtmlTitle(content: string): string {
  const match = /<title\b[^>]*>([\s\S]*?)<\/title>/i.exec(content)
  if (!match) return ''
  return decodeBasicHtmlEntities(match[1].replace(/\s+/g, ' ').trim()).trim()
}

// 有些平台导出的 .html 实为对话记录：user/assistant 角色头同时出现（或角色头 ≥2 个）时，
// 按对话处理而非单文件网页产物。
function hasDialogueMarkers(content: string): boolean {
  let userCount = 0
  let assistantCount = 0
  for (const line of content.replace(/\r\n?/g, '\n').split('\n')) {
    const header = matchRoleHeader(line)
    if (!header) continue
    if (header.role === 'user') userCount++
    else if (header.role === 'assistant') assistantCount++
  }
  return (userCount > 0 && assistantCount > 0) || userCount + assistantCount >= 2
}

function deriveCodeBlockTitle(type: UCASArtifactType, code: string, index: number): string {
  if (type === 'html') {
    const title = extractHtmlTitle(code)
    if (title) return truncateRunes(title, MAX_TITLE_RUNES)
    return `HTML 代码块 ${index}`
  }
  if (type === 'svg') return `SVG 图形 ${index}`
  if (type === 'mermaid') return `Mermaid 图表 ${index}`
  return `代码块 ${index}`
}

// 产物摘要扫描两处来源：节点自带 artifacts + 正文中的 html/svg/mermaid 代码围栏，供导入预览列表。
function scanDetectedArtifacts(nodes: UCASNode[]): DetectedArtifactSummary[] {
  const summaries: DetectedArtifactSummary[] = []
  nodes.forEach((node, nodeIndex) => {
    for (const artifact of node.artifacts) {
      summaries.push({
        type: artifact.artifact_type,
        title: artifact.title || `${artifact.artifact_type.toUpperCase()} 产物`,
        nodeIndex
      })
    }
    const fencePattern = /```(html|svg|mermaid)[ \t]*\r?\n([\s\S]*?)```/gi
    let match: RegExpExecArray | null
    let blockIndex = 0
    while ((match = fencePattern.exec(node.content)) !== null) {
      blockIndex++
      const type = match[1].toLowerCase() as UCASArtifactType
      const code = match[2] ?? ''
      summaries.push({
        type,
        title: deriveCodeBlockTitle(type, code, blockIndex),
        nodeIndex
      })
    }
  })
  return summaries
}

function countMarkdownImages(content: string): number {
  const matches = content.match(/!\[[^\]]*\]\([^)]+\)/g)
  return matches ? matches.length : 0
}

// 类别精判（分析路径，附带理由文案）：html_app 优先级最高；
// image_gallery 需图片产物，或 ≥2 张 Markdown 图片且正文总长 ≤2000 字（短文本多图 ≈ 画廊）。
function determineCategory(
  nodes: UCASNode[],
  artifacts: DetectedArtifactSummary[]
): { category: UCASCategory; reason: string } {
  const hasHtmlLikeArtifact = artifacts.some(
    (artifact) =>
      artifact.type === 'html' || artifact.type === 'svg' || artifact.type === 'mermaid'
  )
  const hasHtmlDocument = nodes.some((node) =>
    /<!doctype\s+html|<html[\s>]/i.test(node.content)
  )
  if (hasHtmlLikeArtifact || hasHtmlDocument) {
    return {
      category: 'html_app',
      reason: '检测到 HTML / SVG / Mermaid 产物或网页代码块，已自动归类为可运行 HTML 网页'
    }
  }

  const hasImageArtifact = artifacts.some((artifact) => artifact.type === 'image')
  const markdownImageCount = nodes.reduce(
    (sum, node) => sum + countMarkdownImages(node.content),
    0
  )
  const totalTextLength = nodes.reduce((sum, node) => sum + node.content.length, 0)
  if (
    hasImageArtifact ||
    (markdownImageCount >= 2 && totalTextLength <= IMAGE_GALLERY_MAX_TEXT_LENGTH)
  ) {
    return {
      category: 'image_gallery',
      reason: '检测到图片产物或多张 Markdown 图片且正文较短，已自动归类为图片画廊'
    }
  }

  return {
    category: 'doc_report',
    reason: '未检测到网页代码或画廊图片产物，已自动归类为商业研报与图文'
  }
}

// 单文件 HTML 的平台线索只取文件名 + HTML 注释（生成器水印的惯用位置），不扫正文避免误命中。
function inferPlatformForHtml(html: string, baseName: string): PlatformInference {
  const comments = html.match(/<!--[\s\S]*?-->/g) ?? []
  const platform = inferPlatformFromText(`${baseName}\n${comments.join('\n')}`)
  if (platform) {
    return {
      platform,
      confidence: 'inferred',
      reason: `在文件名或 HTML 注释中检测到 ${platform} 关键字，已推断生成平台`
    }
  }
  return {
    platform: null,
    confidence: 'unknown',
    reason: '单文件 HTML 未包含平台元数据，请手动选择生成平台'
  }
}

// Markdown 只看头部 1000 字 + 文件名：平台署名通常在文头，全文扫描会把正文提及的平台名误判为来源。
function inferPlatformForMarkdown(content: string, baseName: string): PlatformInference {
  const head = content.slice(0, 1000)
  const platform = inferPlatformFromText(`${baseName}\n${head}`)
  if (platform) {
    return {
      platform,
      confidence: 'inferred',
      reason: `文本头部或文件名中出现 ${platform} 平台特征，已推断生成平台`
    }
  }
  return {
    platform: null,
    confidence: 'unknown',
    reason: '未在正文头部或文件名中发现明确的平台特征，请手动选择生成平台'
  }
}

function inferPlatformFromModelNames(nodes: unknown): UCASSourcePlatform | null {
  if (!Array.isArray(nodes)) return null
  const names: string[] = []
  for (const node of nodes) {
    if (isRecord(node) && typeof node.model_name === 'string' && node.model_name.trim() !== '') {
      names.push(node.model_name)
    }
  }
  return inferPlatformFromText(names.join('\n'))
}

function extractMarkdownDocTitle(content: string, baseName: string): string {
  const firstLine =
    content
      .replace(/\r\n?/g, '\n')
      .split('\n')
      .map((line) => line.trim())
      .find((line) => line.length > 0) ?? ''
  const heading = /^#{1,6}\s+(.+?)\s*#*\s*$/.exec(firstLine)
  if (heading) {
    const title = heading[1].trim()
    if (title) return title
  }
  if (baseName.trim()) return baseName.trim()
  return '未命名文稿'
}

// ==================== 9. 单文件 HTML 导入分析 ====================
// 整个 HTML 打包为单个 assistant 节点的 html 产物（512KB 上限），渲染仅允许在跨域沙盒中进行。
function analyzeHtmlFile(trimmed: string, baseName: string): ImportAnalysisResult {
  const extractedTitle = extractHtmlTitle(trimmed)
  const title = truncateRunes(
    extractedTitle || baseName || '未命名网页作品',
    MAX_TITLE_RUNES
  )
  if (utf8ByteLength(trimmed) > MAX_ARTIFACT_BYTES) {
    throw new Error('HTML 文件超过 512KB 限制，请精简后再导入。')
  }

  const artifact: UCASArtifact = {
    artifact_type: 'html',
    title,
    source_code: trimmed
  }
  const node: UCASNode = {
    client_id: 'n1',
    parent_client_id: null,
    branch_label: 'main',
    role: 'assistant',
    content: `已导入单文件交互网页：${title}`,
    reasoning: null,
    model_name: null,
    artifacts: [artifact]
  }
  const platformInfo = inferPlatformForHtml(trimmed, baseName)
  const doc: UCASDocument = {
    schema_version: UCAS_SCHEMA_VERSION,
    source_platform: platformInfo.platform ?? 'manual',
    source_url: '',
    title,
    category: 'html_app',
    exported_at: new Date().toISOString(),
    redaction_confirmed: false,
    redaction_stats: { secrets_masked: 0, pii_masked: 0 },
    nodes: [node]
  }

  return {
    doc,
    detectedFormat: 'html_file',
    detectedFormatLabel: FORMAT_LABELS.html_file,
    detectedPlatform: platformInfo.platform,
    platformConfidence: platformInfo.confidence,
    platformReason: platformInfo.reason,
    detectedCategory: 'html_app',
    categoryReason: '检测到 HTML 网页文件结构，已自动提取可运行网页产物',
    detectedArtifacts: [{ type: 'html', title, nodeIndex: 0 }],
    turnCount: 1
  }
}

// ==================== 10. 通用 JSON 对话导出兼容层 ====================
// 通用消息的最小特征：角色字段（role/sender/author）+ 内容字段（content/text/message/parts）。
function isGenericMessageRecord(value: unknown): value is Record<string, unknown> {
  if (!isRecord(value)) return false
  const hasRoleKey = 'role' in value || 'sender' in value || 'author' in value
  const hasContentKey =
    'content' in value || 'text' in value || 'message' in value || 'parts' in value
  return hasRoleKey && hasContentKey
}

// 角色别名归一化：human/ai/bot/model 及中文「用户/助手/提问/回答」等映射到 UCAS 三角色。
function normalizeGenericRole(value: unknown): UCASRole | null {
  if (typeof value !== 'string') return null
  const key = value.trim().toLowerCase()
  if (key === 'user' || key === 'human' || key === '用户' || key === '提问') return 'user'
  if (
    key === 'assistant' ||
    key === 'ai' ||
    key === 'bot' ||
    key === 'model' ||
    key === '助手' ||
    key === '回答'
  ) {
    return 'assistant'
  }
  if (key === 'system' || key === '系统') return 'system'
  return null
}

function extractGenericRole(message: Record<string, unknown>): UCASRole | null {
  for (const key of ['role', 'sender'] as const) {
    const role = normalizeGenericRole(message[key])
    if (role) return role
  }
  if (typeof message.author === 'string') {
    return normalizeGenericRole(message.author)
  }
  if (isRecord(message.author)) {
    return normalizeGenericRole(message.author.role)
  }
  return null
}

function extractGenericContentValue(value: unknown): string {
  if (typeof value === 'string') return value
  if (Array.isArray(value)) {
    const parts: string[] = []
    for (const item of value) {
      if (typeof item === 'string') {
        parts.push(item)
      } else if (isRecord(item)) {
        if (typeof item.text === 'string') parts.push(item.text)
        else if (typeof item.content === 'string') parts.push(item.content)
        else if (isRecord(item.text) && typeof item.text.value === 'string') {
          parts.push(item.text.value)
        }
      }
    }
    return parts.join('')
  }
  if (isRecord(value)) {
    if (typeof value.text === 'string') return value.text
    if (typeof value.content === 'string') return value.content
  }
  return ''
}

function extractGenericContent(message: Record<string, unknown>): string {
  for (const key of ['content', 'text', 'parts', 'message'] as const) {
    if (message[key] !== undefined) {
      const content = extractGenericContentValue(message[key])
      if (content.trim() !== '') return content
    }
  }
  return ''
}

function extractGenericModelName(message: Record<string, unknown>): string | null {
  for (const key of ['model', 'model_name'] as const) {
    const value = message[key]
    if (typeof value === 'string' && value.trim() !== '') return value
  }
  return null
}

// 递归查找 messages / chat_messages 数组，深度上限 3 层，防止异常嵌套导致深递归；
// 优先取完整消息数组，找不到才退回会话包装层或单条消息。
function extractMessageArraysFromRecord(
  record: Record<string, unknown>,
  depth: number
): Record<string, unknown>[][] {
  const result: Record<string, unknown>[][] = []
  if (depth > 3) return result

  for (const key of ['chat_messages', 'messages'] as const) {
    const list = record[key]
    if (Array.isArray(list)) {
      const messages = list.filter(isGenericMessageRecord)
      if (messages.length > 0) result.push(messages)
    }
  }

  if (result.length === 0 && Array.isArray(record.conversations)) {
    for (const item of record.conversations) {
      if (isRecord(item)) {
        result.push(...extractMessageArraysFromRecord(item, depth + 1))
      }
    }
  }

  if (result.length === 0 && isGenericMessageRecord(record)) {
    result.push([record])
  }
  return result
}

function extractMessageArrays(value: unknown): Record<string, unknown>[][] {
  if (Array.isArray(value)) {
    if (value.length > 0 && value.every(isGenericMessageRecord)) {
      return [value as Record<string, unknown>[]]
    }
    if (value.length > 0 && value.some(isGenericMessageRecord)) {
      const messages = value.filter(isGenericMessageRecord)
      if (messages.length > 0) return [messages]
    }
    const result: Record<string, unknown>[][] = []
    for (const item of value) {
      if (isRecord(item)) {
        result.push(...extractMessageArraysFromRecord(item, 1))
      }
    }
    return result
  }
  if (isRecord(value)) {
    return extractMessageArraysFromRecord(value, 0)
  }
  return []
}

// 通用消息同样压平为线性 main 链；角色未识别或内容为空的消息直接跳过。
function convertGenericMessages(messages: Record<string, unknown>[]): UCASNode[] {
  const nodes: UCASNode[] = []
  for (const message of messages) {
    const role = extractGenericRole(message)
    if (!role) continue
    const content = extractGenericContent(message)
    if (content.trim() === '') continue
    const index = nodes.length
    nodes.push({
      client_id: `n${index + 1}`,
      parent_client_id: index === 0 ? null : `n${index}`,
      branch_label: 'main',
      role,
      content,
      reasoning: null,
      model_name: extractGenericModelName(message),
      artifacts: []
    })
  }
  return nodes
}

function extractGenericTitleCandidate(parsed: unknown): string {
  const pick = (record: Record<string, unknown>): string => {
    for (const key of ['title', 'name', 'chat_name'] as const) {
      const value = record[key]
      if (typeof value === 'string' && value.trim() !== '') return value.trim()
    }
    return ''
  }
  if (isRecord(parsed)) {
    const direct = pick(parsed)
    if (direct) return direct
    if (Array.isArray(parsed.conversations)) {
      for (const item of parsed.conversations) {
        if (isRecord(item)) {
          const nested = pick(item)
          if (nested) return nested
        }
      }
    }
  }
  if (Array.isArray(parsed)) {
    for (const item of parsed) {
      if (isRecord(item)) {
        const nested = pick(item)
        if (nested) return nested
      }
    }
  }
  return ''
}

// 收集 platform/model/provider 等元数据字段作为平台推断线索（不含正文，减少误命中噪声）。
function collectGenericPlatformHints(
  parsed: unknown,
  messages: Record<string, unknown>[]
): string[] {
  const texts: string[] = []
  const visitRecord = (record: Record<string, unknown>): void => {
    for (const key of ['platform', 'source', 'provider', 'model', 'model_name'] as const) {
      const value = record[key]
      if (typeof value === 'string' && value.trim() !== '') texts.push(value)
      else if (typeof value === 'number') texts.push(String(value))
    }
  }

  if (isRecord(parsed)) {
    visitRecord(parsed)
    if (Array.isArray(parsed.conversations)) {
      for (const item of parsed.conversations) {
        if (isRecord(item)) visitRecord(item)
      }
    }
  } else if (Array.isArray(parsed)) {
    for (const item of parsed) {
      if (isRecord(item)) visitRecord(item)
    }
  }

  for (const message of messages) {
    for (const key of ['model', 'model_name'] as const) {
      const value = message[key]
      if (typeof value === 'string' && value.trim() !== '') texts.push(value)
    }
  }
  return texts
}

// ==================== 11. 各格式分析器（UCAS / 通用 JSON） ====================
function analyzeUcasJson(parsed: Record<string, unknown>): ImportAnalysisResult {
  const rawPlatform = parsed.source_platform
  let detectedPlatform: UCASSourcePlatform | null = null
  let platformConfidence: PlatformConfidence = 'unknown'
  let platformReason = ''
  let platformForDoc: UCASSourcePlatform | undefined

  // 'manual' 不算显式声明：它是缺省兜底值，仍需尝试从 model_name 推断真实平台
  if (isSourcePlatform(rawPlatform) && rawPlatform !== 'manual') {
    detectedPlatform = rawPlatform
    platformConfidence = 'explicit'
    platformReason = `UCAS 文档显式声明来源平台为 ${rawPlatform}`
    platformForDoc = rawPlatform
  } else {
    const modelPlatform = inferPlatformFromModelNames(parsed.nodes)
    if (modelPlatform) {
      detectedPlatform = modelPlatform
      platformConfidence = 'inferred'
      platformReason = `根据节点 model_name 推断生成平台为 ${modelPlatform}`
      platformForDoc = modelPlatform
    } else {
      detectedPlatform = null
      platformConfidence = 'unknown'
      platformReason = 'UCAS 文档未显式声明来源平台且无法从模型名称推断，请手动选择生成平台'
    }
  }

  const doc = normalizeUCASDocument(parsed, platformForDoc)
  const detectedArtifacts = scanDetectedArtifacts(doc.nodes)
  const explicitCategory = isCategory(parsed.category) ? parsed.category : null
  let detectedCategory: UCASCategory
  let categoryReason: string

  if (explicitCategory) {
    detectedCategory = explicitCategory
    doc.category = explicitCategory
    categoryReason = `UCAS 文档显式指定作品类型为 ${explicitCategory}`
  } else {
    const determined = determineCategory(doc.nodes, detectedArtifacts)
    detectedCategory = determined.category
    doc.category = determined.category
    categoryReason = determined.reason
  }

  return {
    doc,
    detectedFormat: 'ucas_json',
    detectedFormatLabel: FORMAT_LABELS.ucas_json,
    detectedPlatform,
    platformConfidence,
    platformReason,
    detectedCategory,
    categoryReason,
    detectedArtifacts,
    turnCount: doc.nodes.length
  }
}

// 多个候选消息数组时取节点数最多且未超限的一个，策略与 mapping 树导出转换保持一致。
function analyzeGenericJson(parsed: unknown): ImportAnalysisResult {
  const candidates = extractMessageArrays(parsed)
  let best: { messages: Record<string, unknown>[]; nodes: UCASNode[] } | null = null
  let largestCount = 0

  for (const messages of candidates) {
    const nodes = convertGenericMessages(messages)
    if (nodes.length > largestCount) largestCount = nodes.length
    if (nodes.length === 0 || nodes.length > MAX_UCAS_NODES) continue
    if (!best || nodes.length > best.nodes.length) {
      best = { messages, nodes }
    }
  }

  if (!best) {
    if (largestCount > MAX_UCAS_NODES) {
      throw new Error(
        `对话节点数量必须在 1–${MAX_UCAS_NODES} 之间（当前 ${largestCount} 个），请先精简对话后再导入。`
      )
    }
    throw new Error('未在通用对话导出文件中找到有效的对话消息。')
  }

  const hints = collectGenericPlatformHints(parsed, best.messages)
  const inferredPlatform = inferPlatformFromText(hints.join('\n'))
  let detectedPlatform: UCASSourcePlatform | null = null
  let platformConfidence: PlatformConfidence = 'unknown'
  let platformReason: string
  if (inferredPlatform) {
    detectedPlatform = inferredPlatform
    platformConfidence = 'inferred'
    platformReason = `从导出文件字段或模型名称推断生成平台为 ${inferredPlatform}`
  } else {
    platformReason = '未在导出文件中发现平台或模型字段，无法推断生成平台，请手动选择'
  }

  const doc: UCASDocument = {
    schema_version: UCAS_SCHEMA_VERSION,
    source_platform: detectedPlatform ?? 'manual',
    source_url: '',
    title: truncateRunes(
      extractGenericTitleCandidate(parsed) || deriveTitle(best.nodes),
      MAX_TITLE_RUNES
    ),
    category: 'doc_report',
    exported_at: new Date().toISOString(),
    redaction_confirmed: false,
    redaction_stats: { secrets_masked: 0, pii_masked: 0 },
    nodes: best.nodes
  }

  const detectedArtifacts = scanDetectedArtifacts(doc.nodes)
  const determined = determineCategory(doc.nodes, detectedArtifacts)
  doc.category = determined.category

  return {
    doc,
    detectedFormat: 'generic_json',
    detectedFormatLabel: FORMAT_LABELS.generic_json,
    detectedPlatform,
    platformConfidence,
    platformReason,
    detectedCategory: determined.category,
    categoryReason: determined.reason,
    detectedArtifacts,
    turnCount: doc.nodes.length
  }
}

// ==================== 12. analyzeImportFile 综合入口与上下文覆写 ====================
function analyzeImportContent(input: AnalyzeImportInput): ImportAnalysisResult {
  const trimmed = (input.content ?? '').trim()
  if (!trimmed) {
    throw new Error('输入内容为空：请上传或粘贴有效的对话文件或网页内容。')
  }

  const { extension, baseName } = splitFileName(input.fileName)
  const mimeType = (input.mimeType ?? '').toLowerCase()

  if (trimmed.startsWith('{') || trimmed.startsWith('[')) {
    let parsed: unknown
    try {
      parsed = JSON.parse(trimmed)
    } catch {
      throw new Error(
        'JSON 解析失败：请检查内容是否为合法的 UCAS v1.0、ChatGPT conversations.json 或通用对话导出 JSON。'
      )
    }

    if (
      isRecord(parsed) &&
      !('mapping' in parsed) &&
      ('schema_version' in parsed || 'nodes' in parsed)
    ) {
      return analyzeUcasJson(parsed)
    }

    if (isChatGPTExport(parsed)) {
      const doc = convertChatGPTExport(parsed)
      const detectedArtifacts = scanDetectedArtifacts(doc.nodes)
      const determined = determineCategory(doc.nodes, detectedArtifacts)
      doc.category = determined.category
      return {
        doc,
        detectedFormat: 'chatgpt_json',
        detectedFormatLabel: FORMAT_LABELS.chatgpt_json,
        detectedPlatform: 'chatgpt',
        platformConfidence: 'explicit',
        platformReason: '检测到 ChatGPT mapping 对话树结构',
        detectedCategory: determined.category,
        categoryReason: determined.reason,
        detectedArtifacts,
        turnCount: doc.nodes.length
      }
    }

    const genericCandidates = extractMessageArrays(parsed)
    if (genericCandidates.length > 0) {
      return analyzeGenericJson(parsed)
    }

    throw new Error(
      '无法识别的 JSON 格式：仅支持 UCAS v1.0、ChatGPT conversations.json 或包含 messages / chat_messages 的通用对话导出文件。'
    )
  }

  if (extension === 'json' || mimeType.includes('json')) {
    throw new Error('JSON 解析失败：请检查内容是否为合法的 JSON 文件。')
  }

  // 非 JSON 路由：HTML 文件 → Markdown 多轮对话 → 单篇文稿兜底
  const isHtmlFile =
    extension === 'html' ||
    extension === 'htm' ||
    mimeType.includes('text/html') ||
    trimmed.toLowerCase().startsWith('<!doctype html') ||
    trimmed.toLowerCase().startsWith('<html')

  if (isHtmlFile && !hasDialogueMarkers(trimmed)) {
    return analyzeHtmlFile(trimmed, baseName)
  }

  let dialogueDoc: UCASDocument | null = null
  let dialogueError: unknown = null
  try {
    dialogueDoc = parseMarkdownDialogue(trimmed)
  } catch (err) {
    dialogueError = err
  }

  if (dialogueDoc) {
    const platformInfo = inferPlatformForMarkdown(trimmed, baseName)
    dialogueDoc.source_platform = platformInfo.platform ?? 'manual'
    const detectedArtifacts = scanDetectedArtifacts(dialogueDoc.nodes)
    const determined = determineCategory(dialogueDoc.nodes, detectedArtifacts)
    dialogueDoc.category = determined.category
    return {
      doc: dialogueDoc,
      detectedFormat: 'markdown_dialogue',
      detectedFormatLabel: FORMAT_LABELS.markdown_dialogue,
      detectedPlatform: platformInfo.platform,
      platformConfidence: platformInfo.confidence,
      platformReason: platformInfo.reason,
      detectedCategory: determined.category,
      categoryReason: determined.reason,
      detectedArtifacts,
      turnCount: dialogueDoc.nodes.length
    }
  }

  // 仅当失败原因是「未识别到对话轮次」才降级为单篇文稿；其余错误原样抛出。
  // 注意：此处按 parseMarkdownDialogue 的错误文案匹配，修改该文案必须同步这里。
  const dialogueErrorMessage = dialogueError instanceof Error ? dialogueError.message : ''
  if (!dialogueErrorMessage.includes('未识别到有效的对话轮次')) {
    if (dialogueError instanceof Error) throw dialogueError
    throw new Error('Markdown 对话解析失败。')
  }

  const title = truncateRunes(extractMarkdownDocTitle(trimmed, baseName), MAX_TITLE_RUNES)
  const nodes: UCASNode[] = [
    {
      client_id: 'n1',
      parent_client_id: null,
      branch_label: 'main',
      role: 'assistant',
      content: trimmed,
      reasoning: null,
      model_name: null,
      artifacts: []
    }
  ]
  const platformInfo = inferPlatformForMarkdown(trimmed, baseName)
  const detectedArtifacts = scanDetectedArtifacts(nodes)
  const doc: UCASDocument = {
    schema_version: UCAS_SCHEMA_VERSION,
    source_platform: platformInfo.platform ?? 'manual',
    source_url: '',
    title,
    category: 'doc_report',
    exported_at: new Date().toISOString(),
    redaction_confirmed: false,
    redaction_stats: { secrets_masked: 0, pii_masked: 0 },
    nodes
  }

  return {
    doc,
    detectedFormat: 'markdown_doc',
    detectedFormatLabel: FORMAT_LABELS.markdown_doc,
    detectedPlatform: platformInfo.platform,
    platformConfidence: platformInfo.confidence,
    platformReason: platformInfo.reason,
    detectedCategory: 'doc_report',
    categoryReason: '检测到 Markdown 文稿内容（未含多轮角色分隔），已自动归类为研报与图文',
    detectedArtifacts,
    turnCount: 1
  }
}

// 判断内容是否自带显式标题（HTML <title> / JSON title 字段），用于决定是否接受外部 titleHint。
function hasExplicitParsedTitle(input: AnalyzeImportInput, result: ImportAnalysisResult): boolean {
  const content = input.content ?? ''
  if (result.detectedFormat === 'html_file') {
    return extractHtmlTitle(content).trim() !== ''
  }
  if (result.detectedFormat.endsWith('_json')) {
    try {
      return extractGenericTitleCandidate(JSON.parse(content.trim())) !== ''
    } catch {
      return false
    }
  }
  return false
}

// 外部上下文覆写：分享链接域名 hint 视为 explicit，可覆盖内容推断结果，
// 但不覆盖内容自身显式声明且与之冲突的平台；titleHint 仅在内容无显式标题时启用。
function applyImportInputContext(
  result: ImportAnalysisResult,
  input: AnalyzeImportInput
): ImportAnalysisResult {
  const sourceUrl = (input.sourceUrl ?? '').trim()
  if (sourceUrl) result.doc.source_url = sourceUrl

  const titleHint = (input.titleHint ?? '').trim()
  if (titleHint && !hasExplicitParsedTitle(input, result)) {
    result.doc.title = truncateRunes(titleHint, MAX_TITLE_RUNES)
  }

  const hint = input.platformHint
  if (isSourcePlatform(hint) && hint !== 'manual') {
    const contentExplicitlyOther =
      result.platformConfidence === 'explicit' &&
      result.detectedPlatform !== null &&
      result.detectedPlatform !== hint
    if (!contentExplicitlyOther) {
      result.detectedPlatform = hint
      result.platformConfidence = 'explicit'
      result.platformReason = '已从分享链接域名自动识别来源平台'
      result.doc.source_platform = hint
    }
  }
  return result
}

export function analyzeImportFile(input: AnalyzeImportInput): ImportAnalysisResult {
  return applyImportInputContext(analyzeImportContent(input), input)
}
