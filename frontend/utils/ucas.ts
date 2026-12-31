export const UCAS_SCHEMA_VERSION = '1.0' as const
export const MAX_UCAS_NODES = 100
export const MAX_ARTIFACT_BYTES = 524288
export const MAX_TITLE_RUNES = 200

export const VALID_SOURCE_PLATFORMS = [
  'deepseek',
  'doubao',
  'kimi',
  'qwen',
  'chatgpt',
  'claude',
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

const textEncoder = new TextEncoder()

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

function truncateRunes(value: string, max: number): string {
  const runes = Array.from(value)
  if (runes.length <= max) return value
  return runes.slice(0, max).join('')
}

function toNonNegativeInt(value: unknown): number {
  if (typeof value !== 'number' || !Number.isFinite(value) || value <= 0) return 0
  return Math.floor(value)
}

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
      'source_platform 非法：仅支持 deepseek / doubao / kimi / qwen / chatgpt / claude / manual。'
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

interface ChatGPTMappingNode {
  id?: unknown
  parent?: unknown
  children?: unknown
  message?: unknown
}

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

  for (const root of roots) traverse(root, null)
  for (const [id] of entries) {
    if (!visited.has(id)) traverse(id, null)
  }
  return nodes
}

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

export function parseToUCAS(raw: string, opts: ParseToUCASOptions = {}): UCASDocument {
  const input = (raw ?? '').trim()
  if (!input) {
    throw new Error(
      '输入内容为空：请粘贴标准 UCAS JSON、ChatGPT conversations.json 或 Markdown 对话。'
    )
  }

  const requestedPlatform = isSourcePlatform(opts.sourcePlatform) ? opts.sourcePlatform : undefined
  const requestedCategory = isCategory(opts.category) ? opts.category : undefined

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
