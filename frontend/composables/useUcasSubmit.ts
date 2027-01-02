// 模块职责：/v1/import/ucas 的统一提交通道——游客预检（零 401 网络噪音）、POST 创建、
//   统一响应信封与错误码（40101/40001/40002/40201/40301）到结构化结果的映射。
//   导入向导（submitImport）与空白提示词旁路（submitBlankStart）共用这一条链路。
// 渲染模式：SPA 交互专用（fetch / 登录弹窗只在客户端交互中触发），不参与 SSR 数据获取。
// 关键数据流：调用方构造 UCASDocument + 文案选项 → submitUcasDocument 先确认登录态
//   （未探询则 fetchMe，游客直接弹登录框并挂 onSuccess 意图续接）→ 已登录才发 POST →
//   返回 discriminated union，调用方据此更新自身错误态或跳转 /studio/:id。
// 安全边界：会话凭证是 HttpOnly Cookie（credentials:'include'），前端不接触令牌明文；
//   服务端仍会二次密钥扫描（40002）与内容审核（40301），前端脱敏不能替代服务端审查。
import type { UCASDocument } from '~/utils/ucas'
import { translateMessage, type FieldErrorItem } from '~/utils/ucasErrors'

// 后端统一响应信封 {code,message,request_id,data}：code=0 成功，40001 时 data.errors 携带字段级错误列表。
interface ImportEnvelope {
  code?: number
  message?: string
  request_id?: string
  data?: {
    project_id?: string
    slug?: string
    errors?: FieldErrorItem[]
  } | null
}

export interface UcasSubmitOptions {
  // 登录弹窗里展示的触发原因。
  authReason: string
  // 游客被拦截时调用方展示的错误文案（提示登录后会自动继续）。
  authPendingText: string
  // 40002（服务端兜底扫描发现未脱敏密钥）的场景化文案：导入向导提示“一键脱敏”，空白旁路提示“移除敏感信息”。
  secretBlockedText: string
  // 登录成功后的意图续接：调用方在此清空错误态并重放本次提交，用户已填写内容不丢失。
  onAuthSuccess: () => void
}

export type UcasSubmitResult =
  | { status: 'success'; projectId: string }
  | { status: 'auth-pending'; message: string }
  | { status: 'invalid'; message: string; fieldErrors: FieldErrorItem[] }
  | { status: 'error'; message: string }

export function useUcasSubmit() {
  const config = useRuntimeConfig()
  const { authUser, authLoaded, openAuthModal, fetchMe } = useAuthModal()
  // 去掉末尾斜杠避免拼接出双斜杠路径；浏览器统一走同域 /api，由 Nginx 直转 Go（不经 Nitro）。
  const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

  function requestAuth(options: UcasSubmitOptions): UcasSubmitResult {
    openAuthModal({ reason: options.authReason, onSuccess: options.onAuthSuccess })
    return { status: 'auth-pending', message: options.authPendingText }
  }

  async function submitUcasDocument(
    doc: UCASDocument,
    options: UcasSubmitOptions
  ): Promise<UcasSubmitResult> {
    // 游客预检：会话未探询先 fetchMe（会话端点对游客返回 200，无 401 噪音）；
    // 确认是游客就直接弹登录框，不发必 401 的 POST。
    if (!authLoaded.value) {
      await fetchMe(apiBase.value)
    }
    if (!authUser.value) {
      return requestAuth(options)
    }

    try {
      const response = await fetch(`${apiBase.value}/v1/import/ucas`, {
        method: 'POST',
        credentials: 'include',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify(doc)
      })

      let body: ImportEnvelope | null = null
      try {
        body = await response.json()
      } catch {
        body = null
      }

      // 会话过期兜底：与游客预检走同一登录意图续接，不清空已填写内容。
      if (response.status === 401 || body?.code === 40101) {
        return requestAuth(options)
      }

      if (body?.code === 40001) {
        const errors = body.data?.errors
        if (Array.isArray(errors) && errors.length > 0) {
          return {
            status: 'invalid',
            message: '提交内容存在格式问题，请根据下方提示修改后重试。',
            fieldErrors: errors
          }
        }
        return {
          status: 'invalid',
          message: `内容校验未通过：${translateMessage(body.message || '')}`,
          fieldErrors: []
        }
      }

      // 服务端兜底扫描：前端脱敏只是第一道防线，40002 说明仍有漏网密钥被后端拦截。
      if (body?.code === 40002) {
        return { status: 'error', message: options.secretBlockedText }
      }

      if (body?.code === 40201) {
        return { status: 'error', message: '积分余额不足，请先前往账号与密钥页面兑换积分或切换本地密钥模式。' }
      }

      if (body?.code === 40301) {
        return { status: 'error', message: '内容未通过安全审核，请修改后重试。' }
      }

      const projectID = body?.data?.project_id
      if (response.ok && body?.code === 0 && projectID) {
        return { status: 'success', projectId: projectID }
      }

      return {
        status: 'error',
        message: `创建失败：${translateMessage(body?.message || '服务暂时不可用，请稍后重试')}`
      }
    } catch {
      return { status: 'error', message: '网络异常，请检查网络连接后重试。' }
    }
  }

  return { submitUcasDocument }
}