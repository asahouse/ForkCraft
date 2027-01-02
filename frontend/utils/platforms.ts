// 模块职责：导入来源平台元数据注册表（分组 / 图标 / 分享域名 / 导出指引）与分享链接识别。
// 渲染模式：SSR / SPA 通用（纯函数，链接解析使用标准 URL API）。
// 关键数据流：用户粘贴分享口令 / 链接 → recognizeShareUrl 提取 https URL → 域名匹配平台 → 导入向导预填。
// 安全边界：仅接受 https 链接；识别结果只用于前端预填，链接内容的抓取与脱敏由 Go 后端执行。
import type { UCASSourcePlatform } from './ucas'

export type PlatformGroup = 'coding_agent' | 'chat_agent'

export interface ImportPlatformMeta {
  id: UCASSourcePlatform
  label: string
  group: PlatformGroup
  iconUrl: string
  shareDomains: string[]
  shareExample: string
  exportGuide: string
}

// ==================== 1. 平台元数据注册表 ====================
// shareDomains 列出可注册域（含历史 / 别名域），子域名按后缀匹配；
// manual 为兜底入口：无分享域名，仅支持上传文件或粘贴文本。
export const IMPORT_PLATFORMS: ImportPlatformMeta[] = [
  {
    id: 'qoder',
    label: 'Qoder CN',
    group: 'coding_agent',
    iconUrl: '/icons/models/qoder.svg',
    shareDomains: ['qoder.com', 'qoder.cn'],
    shareExample: 'https://qoder.cn/share/abc123',
    exportGuide: '在 QoderWork 任务菜单选择「导出对话记录 (.md/.json)」，或在 Qoder CLI 输入 /export 导出后上传'
  },
  {
    id: 'trae',
    label: 'Trae CN',
    group: 'coding_agent',
    iconUrl: '/icons/models/trae.svg',
    shareDomains: ['trae.cn', 'trae.ai'],
    shareExample: 'https://www.trae.cn/share/abc123',
    exportGuide: '在 Trae 设置 → 账号 →「导出用户数据」，或用开源导出脚本导出 .md 后上传'
  },
  {
    id: 'minimax',
    label: 'MiniMax / Code',
    group: 'coding_agent',
    iconUrl: '/icons/models/minimax.svg',
    shareDomains: ['minimaxi.com', 'minimax.chat', 'hailuoai.com'],
    shareExample: 'https://www.minimaxi.com/chat/share/abc123',
    exportGuide: '支持粘贴 minimaxi.com 分享链接分析，或导出对话 Markdown / 单文件网页上传'
  },
  {
    id: 'workbuddy',
    label: 'WorkBuddy',
    group: 'coding_agent',
    iconUrl: '/icons/models/workbuddy.svg',
    shareDomains: ['workbuddy.link', 'workbuddy.cn', 'workbuddy.qq.com', 'codebuddy.cn', 'codebuddy.ai'],
    shareExample: 'https://workbuddy.link/p/abc123',
    exportGuide: '支持直接粘贴 WorkBuddy 完整分享口令（含【WorkBuddy】标题与 workbuddy.link 链接），或在 WorkBuddy 导出成品 HTML / Markdown 文件上传'
  },
  {
    id: 'claude',
    label: 'Claude / Code',
    group: 'coding_agent',
    iconUrl: '/icons/models/claude.svg',
    shareDomains: ['claude.ai'],
    shareExample: 'https://claude.ai/share/abc123',
    exportGuide: '支持 claude.ai/share 链接、官方导出 JSON（chat_messages）或 Claude Code /export'
  },
  {
    id: 'chatgpt',
    label: 'ChatGPT / Codex',
    group: 'coding_agent',
    iconUrl: '/icons/models/openai.svg',
    shareDomains: ['chatgpt.com', 'chat.openai.com'],
    shareExample: 'https://chatgpt.com/share/abc123',
    exportGuide: '支持 chatgpt.com/share 链接或设置中导出的 conversations.json'
  },
  {
    id: 'cursor',
    label: 'Cursor / IDE',
    group: 'coding_agent',
    iconUrl: '/icons/models/cursor.svg',
    shareDomains: ['cursor.com', 'cursor.sh'],
    shareExample: 'https://cursor.com/share/abc123',
    exportGuide: '在 Cursor 对话右上角选择 Export as Markdown，直接拖入导出的 .md 文件'
  },
  {
    id: 'deepseek',
    label: 'DeepSeek',
    group: 'chat_agent',
    iconUrl: '/icons/models/deepseek.svg',
    shareDomains: ['deepseek.com'],
    shareExample: 'https://chat.deepseek.com/share/abc123',
    exportGuide: '支持 chat.deepseek.com 分享链接，或从设置导出对话 JSON / Markdown'
  },
  {
    id: 'doubao',
    label: '豆包',
    group: 'chat_agent',
    iconUrl: '/icons/models/doubao.svg',
    shareDomains: ['doubao.com'],
    shareExample: 'https://www.doubao.com/thread/abc123',
    exportGuide: '支持粘贴 doubao.com/thread 或 /chat 分享链接，或复制对话文本导入'
  },
  {
    id: 'kimi',
    label: 'Kimi',
    group: 'chat_agent',
    iconUrl: '/icons/models/kimi.svg',
    shareDomains: ['kimi.moonshot.cn', 'moonshot.cn', 'kimi.ai', 'kimi.com'],
    shareExample: 'https://kimi.moonshot.cn/share/abc123',
    exportGuide: '支持粘贴 kimi.moonshot.cn / kimi.com 分享链接或复制长文对话导入'
  },
  {
    id: 'qwen',
    label: '通义千问',
    group: 'chat_agent',
    iconUrl: '/icons/models/qwen.svg',
    shareDomains: ['qwen.aliyun.com', 'tongyi.aliyun.com', 'qianwen.aliyun.com', 'chat.qwen.ai', 'qwen.ai'],
    shareExample: 'https://qwen.aliyun.com/share/abc123',
    exportGuide: '支持粘贴 qwen.aliyun.com/share 永久链接，或导出 Markdown / HTML 上传'
  },
  {
    id: 'zhipu',
    label: '智谱清言',
    group: 'chat_agent',
    iconUrl: '/icons/models/zhipu.svg',
    shareDomains: ['chatglm.cn', 'chat.z.ai', 'zhipuai.cn'],
    shareExample: 'https://chatglm.cn/share/abc123',
    exportGuide: '支持粘贴 chatglm.cn / chat.z.ai 分享链接或导出对话文本'
  },
  {
    id: 'yuanbao',
    label: '腾讯元宝',
    group: 'chat_agent',
    iconUrl: '/icons/models/hunyuan.svg',
    shareDomains: ['yb.tencent.com', 'yuanbao.tencent.com', 'meeting.tencent.com'],
    shareExample: 'https://yb.tencent.com/s/abc123',
    exportGuide: '支持粘贴 yb.tencent.com/s 或元宝笔记分享链接，或复制内容导入'
  },
  {
    id: 'wenxin',
    label: '文心一言',
    group: 'chat_agent',
    iconUrl: '/icons/models/wenxin.svg',
    shareDomains: ['yiyan.baidu.com'],
    shareExample: 'https://yiyan.baidu.com/share/abc123',
    exportGuide: '支持粘贴 yiyan.baidu.com 分享链接或导出对话文本'
  },
  {
    id: 'stepfun',
    label: '阶跃星辰',
    group: 'chat_agent',
    iconUrl: '/icons/models/stepfun.svg',
    shareDomains: ['yuewen.cn', 'stepfun.com'],
    shareExample: 'https://yuewen.cn/share/abc123',
    exportGuide: '支持粘贴 yuewen.cn / stepfun.com 分享链接或导出对话文本'
  },
  {
    id: 'manual',
    label: '手动 / 其他',
    group: 'chat_agent',
    iconUrl: '/icons/models/custom.svg',
    shareDomains: [],
    shareExample: '',
    exportGuide: '支持任意其他 AI 平台导出的 .json / .md / .html 文件或直接粘贴对话'
  }
]

// ==================== 2. 分组视图与按 id 查找 ====================
export const CODING_AGENT_PLATFORMS: ImportPlatformMeta[] = IMPORT_PLATFORMS.filter(
  (item) => item.group === 'coding_agent'
)

export const CHAT_AGENT_PLATFORMS: ImportPlatformMeta[] = IMPORT_PLATFORMS.filter(
  (item) => item.group === 'chat_agent'
)

const platformById = new Map<string, ImportPlatformMeta>(
  IMPORT_PLATFORMS.map((item) => [item.id, item])
)

export function getImportPlatformMeta(id: string | null | undefined): ImportPlatformMeta | null {
  if (!id) return null
  return platformById.get(id) ?? null
}

// ==================== 3. 分享链接 / 口令识别 ====================
export interface ShareUrlRecognition {
  valid: boolean
  normalizedUrl?: string
  platform: ImportPlatformMeta | null
  extractedTitle?: string
  fromRichText?: boolean
  error?: string
}

// 精确域或子域后缀匹配：必须等于域或以 ".域" 结尾，防止形近域名伪造混入。
function hostMatchesDomain(hostname: string, domain: string): boolean {
  return hostname === domain || hostname.endsWith(`.${domain}`)
}

// 从任意富文本（分享口令）中提取第一个 https 链接；字符类排除空白、引号与中文闭合标点，
// 避免「点击查看：https://xxx，复制此链接」这类口令把尾部中文标点吞进 URL。
const SHARE_URL_PATTERN = /https:\/\/[^\s<>"'`）】》」』，。！？；：]+/i
// 再剥掉 URL 末尾的中英文标点（聊天软件复制链接时常自动附加句读 / 括号）。
const TRAILING_URL_PUNCTUATION = /[.,;:!?、)\]}>"'`）】》」』，。！？；：]+$/

function extractShareUrl(text: string): string {
  const match = SHARE_URL_PATTERN.exec(text)
  if (!match) return ''
  return match[0].replace(TRAILING_URL_PUNCTUATION, '')
}

// 迭代剥离行首的【标题】/[标题] 等括号前缀与「点击查看 / 分享给你」等引导语；
// 最多 8 轮且内容不再变化即停止：既防止病态输入导致死循环，也保留真实标题文本。
function stripPlatformPrefixes(text: string): string {
  let current = text.trim()
  const bracketPrefix = /^(?:【[^】]{1,60}】|\[[^\]]{1,60}\]|（[^）]{1,60}）|\([^)]{1,60}\))\s*/
  const filler = /^(?:点击查看|点击链接查看|点击链接|查看详情|分享给你|分享链接|分享口令)\s*[:：]?\s*/g
  for (let i = 0; i < 8; i++) {
    const next = current.replace(bracketPrefix, '').replace(filler, '').trim()
    if (next === current) break
    current = next
  }
  return current
}

// 标题启发式：优先取 URL 之前的非空文本（分享口令通常标题在前链接在后），其次取链接之后的文本。
function extractShareTitle(fullText: string, url: string): string {
  const urlIndex = fullText.indexOf(url)
  const before = urlIndex >= 0 ? fullText.slice(0, urlIndex) : ''
  const after = urlIndex >= 0 ? fullText.slice(urlIndex + url.length) : fullText
  const candidates = [before, after]
  for (const candidate of candidates) {
    const lines = candidate
      .replace(/\r\n?/g, '\n')
      .split('\n')
      .map((line) => line.replace(url, ' ').replace(/\s+/g, ' ').trim())
      .filter((line) => line.length > 0)
    for (const line of lines) {
      const cleaned = stripPlatformPrefixes(line)
      if (cleaned) return cleaned
    }
  }
  return ''
}

// 识别入口：提取 URL → 强制 https → 归一化 hostname → 按「最长匹配域名」选定平台。
export function recognizeShareUrl(rawInput: string): ShareUrlRecognition {
  const trimmed = (rawInput ?? '').trim()
  if (!trimmed) {
    return { valid: false, platform: null, error: '请输入分享链接' }
  }

  const extractedUrl = extractShareUrl(trimmed)
  if (!extractedUrl) {
    if (/http:\/\//i.test(trimmed)) {
      return { valid: false, platform: null, error: '仅支持 https:// 安全分享链接' }
    }
    return { valid: false, platform: null, error: '未在输入中识别到 https:// 分享链接' }
  }

  const fromRichText = trimmed !== extractedUrl
  const extractedTitle = fromRichText ? extractShareTitle(trimmed, extractedUrl) : ''
  const extra: Pick<ShareUrlRecognition, 'extractedTitle' | 'fromRichText'> = {
    fromRichText
  }
  if (extractedTitle) extra.extractedTitle = extractedTitle

  let parsed: URL
  try {
    parsed = new URL(extractedUrl)
  } catch {
    return { valid: false, platform: null, ...extra, error: '链接格式不正确，请检查后重试' }
  }
  if (parsed.protocol !== 'https:') {
    return { valid: false, platform: null, ...extra, error: '仅支持 https:// 安全分享链接' }
  }

  // 去掉 FQDN 末尾的点并统一小写，保证大小写 / 尾点变体也能命中域名表
  const hostname = parsed.hostname.toLowerCase().replace(/\.$/, '')
  // 多平台域名存在后缀包含关系时，取命中最长的域名，保证更具体的子域品牌胜出
  let matched: ImportPlatformMeta | null = null
  let matchedDomainLength = -1
  for (const platform of IMPORT_PLATFORMS) {
    for (const domain of platform.shareDomains) {
      if (hostMatchesDomain(hostname, domain) && domain.length > matchedDomainLength) {
        matched = platform
        matchedDomainLength = domain.length
      }
    }
  }

  if (!matched) {
    return {
      valid: false,
      platform: null,
      ...extra,
      error: '暂不支持该链接域名，请手动选择来源平台或上传导出文件'
    }
  }

  return {
    valid: true,
    normalizedUrl: parsed.toString(),
    platform: matched,
    ...extra
  }
}
