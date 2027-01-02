// 全局登录态、会话水合、登出与登录弹窗开关。支持传入触发原因与登录成功后的意图续接回调，消除登录后意图丢失。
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

let pendingOnSuccess: (() => void) | null = null

export function useAuthModal() {
  const modalOpen = useState<boolean>('fc-auth-modal-open', () => false)
  const authReason = useState<string>('fc-auth-reason', () => '')
  const authUser = useState<AuthUser | null>('fc-auth-user', () => null)
  const authLoaded = useState<boolean>('fc-auth-loaded', () => false)

  function openAuthModal(options?: string | OpenAuthModalOptions | Event) {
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

  async function fetchMe(apiBase = '/api'): Promise<AuthUser | null> {
    try {
      const res = await fetch(`${apiBase}/v1/auth/me`, { credentials: 'include' })
      if (!res.ok) {
        authUser.value = null
        return null
      }
      const payload = await res.json().catch(() => null)
      if (payload?.code === 0 && payload?.data?.id) {
        authUser.value = payload.data as AuthUser
        return authUser.value
      }
      authUser.value = null
      return null
    } catch {
      return authUser.value
    } finally {
      authLoaded.value = true
    }
  }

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
