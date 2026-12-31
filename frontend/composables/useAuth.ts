// 全局登录态与登录弹窗开关。任何页面遇到 40101 时都可调用 openAuthModal 唤起登录弹窗。
export interface AuthUser {
  id: string
  email: string
  nickname: string
  credit_balance: number
}

export function useAuthModal() {
  const modalOpen = useState<boolean>('fc-auth-modal-open', () => false)
  const authUser = useState<AuthUser | null>('fc-auth-user', () => null)

  function openAuthModal() {
    modalOpen.value = true
  }

  function closeAuthModal() {
    modalOpen.value = false
  }

  function setAuthUser(user: AuthUser | null) {
    authUser.value = user
  }

  return { modalOpen, authUser, openAuthModal, closeAuthModal, setAuthUser }
}
