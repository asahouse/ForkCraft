import type { UCASDocument, UCASNode } from '../utils/ucas'

// Mirrors backend/internal/redactor/patterns.go 1:1 (categories, severities, placeholders).

export type RedactionCategory =
  | 'api_key'
  | 'bearer_token'
  | 'cloud_key'
  | 'id_card'
  | 'phone'
  | 'email'
  | 'private_ip'

export type RedactionSeverity = 'high' | 'medium'

export interface RedactorRule {
  category: RedactionCategory
  severity: RedactionSeverity
  placeholder: string
  pattern: RegExp
  digitBoundary: boolean
  secret: boolean
}

export interface RedactionHit {
  category: RedactionCategory
  severity: RedactionSeverity
  placeholder: string
  start: number
  end: number
}

export interface RedactionStats {
  secrets_masked: number
  pii_masked: number
}

export interface MaskResult {
  text: string
  stats: RedactionStats
  hits: RedactionHit[]
}

export interface MaskUCASResult {
  document: UCASDocument
  stats: RedactionStats
}

export const REDACTION_PLACEHOLDERS = {
  api_key: '[已脱敏_API_KEY]',
  bearer_token: 'Bearer [已脱敏_TOKEN]',
  cloud_key: '[已脱敏_CLOUD_KEY]',
  id_card: '[已脱敏_身份证]',
  phone: '[已脱敏_手机号]',
  email: '[已脱敏_邮箱]',
  private_ip: '[已脱敏_内网IP]'
} as const

export const redactorRules: readonly RedactorRule[] = [
  {
    category: 'api_key',
    severity: 'high',
    placeholder: REDACTION_PLACEHOLDERS.api_key,
    pattern: /\bsk-[a-zA-Z0-9_-]{20,}\b/g,
    digitBoundary: false,
    secret: true
  },
  {
    category: 'bearer_token',
    severity: 'high',
    placeholder: REDACTION_PLACEHOLDERS.bearer_token,
    pattern: /Bearer\s+[A-Za-z0-9\-._~+/]+=*/g,
    digitBoundary: false,
    secret: true
  },
  {
    category: 'cloud_key',
    severity: 'high',
    placeholder: REDACTION_PLACEHOLDERS.cloud_key,
    pattern: /\b(?:LTAI[A-Za-z0-9]{12,24}|AKIA[0-9A-Z]{16}|AKID[A-Za-z0-9]{32})\b/g,
    digitBoundary: false,
    secret: true
  },
  {
    category: 'id_card',
    severity: 'high',
    placeholder: REDACTION_PLACEHOLDERS.id_card,
    pattern: /[1-9]\d{5}(?:19|20)\d{2}(?:0[1-9]|1[0-2])(?:0[1-9]|[12]\d|3[01])\d{3}[\dXx]/g,
    digitBoundary: true,
    secret: false
  },
  {
    category: 'phone',
    severity: 'medium',
    placeholder: REDACTION_PLACEHOLDERS.phone,
    pattern: /1[3-9]\d{9}/g,
    digitBoundary: true,
    secret: false
  },
  {
    category: 'email',
    severity: 'medium',
    placeholder: REDACTION_PLACEHOLDERS.email,
    pattern: /[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}/g,
    digitBoundary: false,
    secret: false
  },
  {
    category: 'private_ip',
    severity: 'medium',
    placeholder: REDACTION_PLACEHOLDERS.private_ip,
    pattern: /\b(?:10\.\d{1,3}\.\d{1,3}\.\d{1,3}|192\.168\.\d{1,3}\.\d{1,3}|172\.(?:1[6-9]|2\d|3[01])\.\d{1,3}\.\d{1,3})\b/g,
    digitBoundary: false,
    secret: false
  }
] as const

function isDigitCode(code: number): boolean {
  return code >= 48 && code <= 57
}

function isSecretCategory(category: RedactionCategory): boolean {
  return category === 'api_key' || category === 'bearer_token' || category === 'cloud_key'
}

export function scanText(text: string): RedactionHit[] {
  if (!text) return []

  const candidates: RedactionHit[] = []
  for (const rule of redactorRules) {
    const re = new RegExp(rule.pattern.source, 'g')
    let match: RegExpExecArray | null
    while ((match = re.exec(text)) !== null) {
      const start = match.index
      const end = start + match[0].length
      if (start >= end) continue
      if (rule.digitBoundary) {
        if (start > 0 && isDigitCode(text.charCodeAt(start - 1))) continue
        if (end < text.length && isDigitCode(text.charCodeAt(end))) continue
      }
      candidates.push({
        category: rule.category,
        severity: rule.severity,
        placeholder: rule.placeholder,
        start,
        end
      })
    }
  }
  if (candidates.length === 0) return []

  candidates.sort((a, b) => {
    if (a.start !== b.start) return a.start - b.start
    if (a.end !== b.end) return b.end - a.end
    if (a.severity !== b.severity) {
      if (a.severity === 'high') return -1
      if (b.severity === 'high') return 1
    }
    return 0
  })

  const selected: RedactionHit[] = []
  let lastEnd = -1
  for (const hit of candidates) {
    if (hit.start < lastEnd) continue
    selected.push(hit)
    lastEnd = hit.end
  }
  return selected
}

export function hasHighRisk(text: string): boolean {
  return scanText(text).some((hit) => hit.severity === 'high')
}

export function maskText(text: string): MaskResult {
  const stats: RedactionStats = { secrets_masked: 0, pii_masked: 0 }
  if (!text) return { text, stats, hits: [] }

  const hits = scanText(text)
  if (hits.length === 0) return { text, stats, hits }

  let masked = ''
  let last = 0
  for (const hit of hits) {
    masked += text.slice(last, hit.start)
    masked += hit.placeholder
    last = hit.end
    if (isSecretCategory(hit.category)) {
      stats.secrets_masked++
    } else {
      stats.pii_masked++
    }
  }
  masked += text.slice(last)
  return { text: masked, stats, hits }
}

function cloneMeta(meta: unknown): unknown {
  if (meta === undefined) return undefined
  if (typeof structuredClone === 'function') {
    return structuredClone(meta)
  }
  return JSON.parse(JSON.stringify(meta))
}

export function maskUCAS(doc: UCASDocument): MaskUCASResult {
  const total: RedactionStats = { secrets_masked: 0, pii_masked: 0 }

  const maskField = (value: string): string => {
    const result = maskText(value)
    total.secrets_masked += result.stats.secrets_masked
    total.pii_masked += result.stats.pii_masked
    return result.text
  }

  const nodes: UCASNode[] = doc.nodes.map((node) => ({
    client_id: node.client_id,
    parent_client_id: node.parent_client_id ?? null,
    branch_label: node.branch_label,
    role: node.role,
    content: maskField(node.content),
    reasoning: node.reasoning === null || node.reasoning === undefined ? null : maskField(node.reasoning),
    model_name: node.model_name ?? null,
    artifacts: (node.artifacts ?? []).map((artifact) => ({
      artifact_type: artifact.artifact_type,
      title: maskField(artifact.title ?? ''),
      source_code: maskField(artifact.source_code ?? ''),
      ...(artifact.meta !== undefined ? { meta: cloneMeta(artifact.meta) } : {})
    }))
  }))

  const out: UCASDocument = {
    ...doc,
    source_url: doc.source_url ?? '',
    redaction_stats: {
      secrets_masked: (doc.redaction_stats?.secrets_masked ?? 0) + total.secrets_masked,
      pii_masked: (doc.redaction_stats?.pii_masked ?? 0) + total.pii_masked
    },
    nodes
  }
  return { document: out, stats: total }
}
