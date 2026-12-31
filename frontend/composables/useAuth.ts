// 全局登录态、会话水合、登出与登录弹窗开关。任何页面遇到 40101 时都可调用 openAuthModal 唤起登录弹窗。
export interface AuthUser {
  id: string
  email: string
  nickname: string
  credit_balance: number
}

export function useAuthModal() {
  const modalOpen = useState<boolean>('fc-auth-modal-open', () => false)
  const authUser = useState<AuthUser | null>('fc-auth-user', () => null)
  const authLoaded = useState<boolean>('fc-auth-loaded', () => false)

  function openAuthModal() {
    modalOpen.value = true
  }

  function closeAuthModal() {
    modalOpen.value = false
  }

  function setAuthUser(user: AuthUser | null) {
    authUser.value = user
    authLoaded.value = true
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

  return { modalOpen, authUser, authLoaded, openAuthModal, closeAuthModal, setAuthUser, fetchMe, logout }
}
