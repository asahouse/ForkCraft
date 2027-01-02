// 全局登录态、会话水合、登出与登录弹窗开关。支持传入触发原因与登录成功后的意图续接回调，消除登录后意图丢失。
// 模块职责：全局登录态存储（Nuxt useState 按 key 跨组件共享，类似轻量全局单例）+ 登录弹窗的“意图续接”机制。
// 渲染模式：通用。useState 在 SSR/SPA 下均可创建并随水合同步；fetchMe/logout 只应由客户端生命周期或交互触发。
// 关键状态机：游客(authUser=null) → openAuthModal(记录 reason 与 onSuccess 意图) → completeAuthLogin(写入用户、关弹窗、nextTick 重放被登录打断的动作) → logout 回到游客。
// 安全边界：会话凭证是 HttpOnly Cookie（credentials:'include' 携带），前端不接触任何令牌明文；积分余额仅展示，扣减一律在 Go 事务内完成。
export interface AuthUser {
  id: string
  email: string
  nickname: string
  credit_balance: number
}

export interface OpenAuthModalOptions {
  reason?: string
  onSuccess?: () => void
}

// 意图回调存模块级变量而非 useState：函数不可序列化、不能进 SSR payload；且同一时刻至多挂起一个待恢复意图。
let pendingOnSuccess: (() => void) | null = null

export function useAuthModal() {
  const modalOpen = useState<boolean>('fc-auth-modal-open', () => false)
  const authReason = useState<string>('fc-auth-reason', () => '')
  const authUser = useState<AuthUser | null>('fc-auth-user', () => null)
  const authLoaded = useState<boolean>('fc-auth-loaded', () => false)

  function openAuthModal(options?: string | OpenAuthModalOptions | Event) {
    // 兼容三种调用形态：reason 字符串 / 选项对象 / 模板事件对象（如 @click 直接绑定函数）。Event 分支必须清空意图，避免把事件误当回调。
    if (typeof options === 'string') {
      authReason.value = options
      pendingOnSuccess = null
    } else if (options && typeof options === 'object' && !('target' in options)) {
      authReason.value = (options.reason || '').trim()
      pendingOnSuccess = typeof options.onSuccess === 'function' ? options.onSuccess : null
    } else {
      authReason.value = ''
      pendingOnSuccess = null
    }
    modalOpen.value = true
  }

  function closeAuthModal() {
    modalOpen.value = false
    authReason.value = ''
    pendingOnSuccess = null
  }

  function setAuthUser(user: AuthUser | null) {
    authUser.value = user
    authLoaded.value = true
  }

  // 先摘出并清空回调再执行，防止回调内部再次触发登录流程时重复消费同一意图；nextTick 确保回调在弹窗关闭的 DOM 更新之后运行。
  function completeAuthLogin(user: AuthUser) {
    const callback = pendingOnSuccess
    pendingOnSuccess = null
    authUser.value = user
    authLoaded.value = true
    authReason.value = ''
    modalOpen.value = false
    if (callback) {
      void nextTick(() => {
        callback()
      })
    }
  }

  // 容错语义：网络异常时保留现有登录态（不误登出）；finally 必置 authLoaded，让 UI 能区分“尚未探询”与“确认是游客”。
  async function fetchMe(apiBase = '/api'): Promise<AuthUser | null> {
    try {
      // 会话探询端点对游客返回 HTTP 200 + authenticated:false，避免游客浏览时产生 401 网络噪音。
      const res = await fetch(`${apiBase}/v1/auth/session`, { credentials: 'include' })
      if (!res.ok) {
        authUser.value = null
        return null
      }
      const payload = await res.json().catch(() => null)
      if (payload?.code === 0 && payload?.data) {
        const data = payload.data as { authenticated?: boolean; user?: AuthUser | null; id?: string }
        if (data.authenticated === true && data.user?.id) {
          authUser.value = data.user
          return authUser.value
        }
        // 兼容旧端点信封：{ code: 0, data: { id, ... } }
        if (data.authenticated === undefined && typeof data.id === 'string' && data.id) {
          authUser.value = payload.data as AuthUser
          return authUser.value
        }
      }
      authUser.value = null
      return null
    } catch {
      return authUser.value
    } finally {
      authLoaded.value = true
    }
  }

  // 即使登出请求失败也清空本地登录态：宁可显示游客也不残留假登录；服务端 Cookie 的失效由 Go 负责。
  async function logout(apiBase = '/api'): Promise<boolean> {
    try {
      await fetch(`${apiBase}/v1/auth/logout`, {
        method: 'POST',
        credentials: 'include'
      })
      authUser.value = null
      authLoaded.value = true
      return true
    } catch {
      authUser.value = null
      authLoaded.value = true
      return false
    }
  }

  return {
    modalOpen,
    authReason,
    authUser,
    authLoaded,
    openAuthModal,
    closeAuthModal,
    setAuthUser,
    completeAuthLogin,
    fetchMe,
    logout
  }
}
