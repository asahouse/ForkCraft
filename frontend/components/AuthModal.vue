<script setup lang="ts">
// 模块职责：全站登录/注册弹窗（原生 <dialog> 实现），承接所有需要登录的动作的统一入口。
// 渲染模式：挂在全局布局中，SSR 页面与 SPA 工作台共用；DOM 操作全部收敛在 onMounted/watch 之后，
//   服务端渲染阶段不触碰 window/document，SSR 安全。
// 关键数据流：无 props/emits；从 useAuthModal() 读取全局状态 modalOpen/authReason，
//   登录成功后调用 completeAuthLogin(user) 写回全局用户并触发意图恢复（见第 4 节）。
// 安全边界：密码仅经 POST 请求体瞬态发往 Go 后端；credentials:'include' 让后端种 HttpOnly 会话 Cookie，
//   前端不以任何形式持久化凭据（BYOK Key 与本弹窗无关，走 localStorage + 请求头的独立通道）。
import type { AuthUser } from '~/composables/useAuth'

type AuthTab = 'login' | 'register'

// ==================== 1. 状态与错误文案映射 ====================
const config = useRuntimeConfig()
const route = useRoute()
const { modalOpen, authReason, closeAuthModal, completeAuthLogin } = useAuthModal()

const dialogRef = ref<HTMLDialogElement | null>(null)
const activeTab = ref<AuthTab>('login')
const email = ref('')
const nickname = ref('')
const password = ref('')
const inviteCode = ref('')
const submitting = ref(false)
const errorMessage = ref('')
// 非响应式普通变量即可：只用于「按下与抬起都发生在遮罩上」的一次性判定，不需要驱动视图。
let pointerDownOnBackdrop = false

// 去掉 apiBase 尾部斜杠，保证与 endpoint 拼接时不出现双斜杠。
const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

// 后端英文错误 → 中文文案的白名单映射：只翻译已知错误，未知错误走兜底话术，
// 避免把后端内部细节原样透给用户；401/5xx 再按状态码兜底一层。
const fixedAuthMessages: Record<string, string> = {
  'invalid email format': '请输入正确的邮箱地址',
  'password must be at least 8 characters': '密码至少需要 8 位字符',
  'password is too long': '密码长度超出限制，请缩短后重试',
  'invalid invite code': '邀请码无效，请检查后重试',
  'email already registered': '该邮箱已注册，请直接登录',
  'invalid email or password': '邮箱或密码错误，请重新输入',
  'email and password are required': '请输入邮箱和密码',
  'invalid JSON body': '提交内容格式有误，请刷新页面后重试'
}

function mapAuthError(message: string | undefined, status: number, fallback: string): string {
  const key = (message || '').trim()
  if (key && fixedAuthMessages[key]) return fixedAuthMessages[key]
  if (status === 401) return '邮箱或密码错误，请重新输入'
  if (status >= 500) return '服务暂时不可用，请稍后重试'
  return fallback
}

// ==================== 2. dialog 开关与遮罩/ESC 关闭 ====================
// 开关统一走 showModal()/close()：原生 <dialog> 自带焦点圈禁与顶层渲染，无需手写 z-index/焦点陷阱。
function openDialog() {
  const el = dialogRef.value
  if (el && !el.open) {
    el.showModal()
  }
}

function closeDialog() {
  const el = dialogRef.value
  if (el && el.open) {
    el.close()
  }
  closeAuthModal()
}

// 原生 close 事件（如 form method=dialog 或浏览器自行关闭）也要同步全局状态，防止 modalOpen 与 DOM 脱节。
function handleNativeClose() {
  if (modalOpen.value) closeAuthModal()
}

// 拦截原生 cancel（ESC 触发）：阻止默认关闭行为，统一经 closeDialog 走一遍状态清理。
function handleNativeCancel(event: Event) {
  event.preventDefault()
  closeDialog()
}

// window 级 ESC 兜底：个别浏览器/场景下 dialog 的 cancel 不触发时仍能关闭；监听器在卸载时成对移除。
function onWindowKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && modalOpen.value) {
    event.preventDefault()
    closeDialog()
  }
}

// 点击遮罩关闭：<dialog> 元素本体即遮罩命中区（面板是其子 div）。
// 要求「按下」与「抬起」都落在遮罩上才关闭，避免用户在输入框内选中文字拖拽到面板外松手时误关弹窗。
function handlePointerDown(event: PointerEvent) {
  pointerDownOnBackdrop = event.target === dialogRef.value
}

function handlePointerUp(event: PointerEvent) {
  if (pointerDownOnBackdrop && event.target === dialogRef.value) {
    closeDialog()
  }
  pointerDownOnBackdrop = false
}

// ==================== 3. 表单校验与提交 ====================
// 切换登录/注册页签时清空错误与密码，防止上一个页签的敏感输入被带入另一模式提交。
function switchTab(tab: AuthTab) {
  activeTab.value = tab
  errorMessage.value = ''
  password.value = ''
}

// 前置客户端校验，减少无效请求；密码长度用 Array.from 按 Unicode 码点计数（而非 UTF-16 length），
// 与后端「至少 8 位字符」的口径一致，避免 emoji 等代理对字符被重复计数。
function clientValidate(): string {
  const trimmedEmail = email.value.trim()
  if (!trimmedEmail) return '请输入邮箱地址'
  if (!/^[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}$/.test(trimmedEmail)) {
    return '请输入正确的邮箱地址'
  }
  if (activeTab.value === 'login') {
    if (!password.value) return '请输入密码'
    return ''
  }
  if (Array.from(password.value).length < 8) return '密码至少需要 8 位字符'
  if (!inviteCode.value.trim()) return '请输入邀请码'
  return ''
}

async function submit() {
  // submitting 兼作防重入锁：请求进行中忽略重复提交（按钮 disabled 之外的第二道保险）。
  if (submitting.value) return
  errorMessage.value = ''
  const validationError = clientValidate()
  if (validationError) {
    errorMessage.value = validationError
    return
  }

  submitting.value = true
  try {
    const endpoint = activeTab.value === 'login' ? '/v1/auth/login' : '/v1/auth/register'
    const payload =
      activeTab.value === 'login'
        ? { email: email.value.trim(), password: password.value }
        : {
            email: email.value.trim(),
            nickname: nickname.value.trim(),
            password: password.value,
            invite_code: inviteCode.value.trim()
          }

    const response = await fetch(`${apiBase.value}${endpoint}`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    })

    // 统一响应信封判定：HTTP ok 且 code===0 且 data 存在才算成功；响应体解析失败按 null 走错误分支。
    let body: { code?: number; message?: string; data?: AuthUser } | null = null
    try {
      body = await response.json()
    } catch {
      body = null
    }

    const fallback = activeTab.value === 'login' ? '登录失败，请稍后重试' : '注册失败，请稍后重试'
    if (!response.ok || body?.code !== 0 || !body?.data) {
      errorMessage.value = mapAuthError(body?.message, response.status, fallback)
      return
    }

    // 成功后立即清空全部表单字段（尤其是密码），不让敏感值残留在组件状态里。
    email.value = ''
    nickname.value = ''
    password.value = ''
    inviteCode.value = ''
    // ==================== 4. 意图恢复（intent-resume） ====================
    // 业务侧通过 openAuthModal({ reason, onSuccess }) 打开本弹窗时会注册一个待执行回调；
    // completeAuthLogin 在 composable 内部写入用户、关闭弹窗，并在 nextTick 后执行该回调，
    // 实现「登录成功后自动继续刚才被拦截的动作」。若用户直接关闭弹窗（closeAuthModal），
    // 回调会被丢弃而非执行——取消登录即取消原意图。本组件只负责在成功分支调用它。
    completeAuthLogin(body.data)
    const el = dialogRef.value
    if (el && el.open) el.close()
  } catch {
    errorMessage.value = '网络异常，请检查连接后重试'
  } finally {
    submitting.value = false
  }
}

// ==================== 5. 侦听器与生命周期 ====================
// 路由跳转时强制关闭弹窗：登录意图属于旧页面，避免残留到新页面造成语境错乱。
watch(
  () => route.fullPath,
  () => {
    if (modalOpen.value) closeDialog()
  }
)

// 全局开关 → 原生 dialog 的单向同步：nextTick 确保 dialogRef 已挂载再 showModal；
// 打开时清空上次的错误提示，关闭时兜底收起原生 dialog。
watch(modalOpen, async (open) => {
  await nextTick()
  if (open) {
    errorMessage.value = ''
    openDialog()
  } else {
    const el = dialogRef.value
    if (el && el.open) el.close()
  }
})

// 挂载时若全局状态已是打开（如 hydration 前就触发了登录拦截），补开 dialog；
// keydown 监听器与 onBeforeUnmount 中的移除严格成对，组件销毁不残留全局监听。
onMounted(() => {
  if (modalOpen.value) openDialog()
  window.addEventListener('keydown', onWindowKeydown)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onWindowKeydown)
})
</script>

<template>
  <dialog
    ref="dialogRef"
    class="fc-auth-dialog !bg-white"
    closedby="any"
    aria-labelledby="fc-auth-title"
    @cancel="handleNativeCancel"
    @close="handleNativeClose"
    @pointerdown="handlePointerDown"
    @pointerup="handlePointerUp"
  >
    <div class="fc-auth-panel bg-white">
      <div class="flex items-start justify-between gap-3 border-b border-black/[0.07] px-5 py-4">
        <div>
          <h2 id="fc-auth-title" class="text-base font-bold text-[#18181B]">
            {{ activeTab === 'login' ? '登录 ForkCraft' : '注册 ForkCraft' }}
          </h2>
        </div>
        <button
          type="button"
          class="flex h-7 w-7 shrink-0 items-center justify-center rounded-[6px] text-lg leading-none text-[#8A8A93] transition-colors hover:bg-[#F2F1ED] hover:text-[#18181B]"
          aria-label="关闭弹窗"
          @click="closeDialog"
        >
          ×
        </button>
      </div>

      <div class="px-5 py-4">
        <div
          v-if="authReason"
          class="mb-3.5 rounded-[6px] border border-black/[0.06] bg-[#FAF9F6] px-3 py-2 text-xs leading-relaxed text-[#52525B]"
        >
          {{ authReason }}
        </div>

        <div class="grid grid-cols-2 gap-1 rounded-[6px] bg-[#F2F1ED] p-1" role="tablist" aria-label="登录方式">
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'login'"
            class="rounded-[5px] px-3 py-2 text-xs font-semibold transition-colors"
            :class="
              activeTab === 'login'
                ? 'bg-white text-[#18181B] shadow-sm'
                : 'text-[#52525B] hover:text-[#18181B]'
            "
            @click="switchTab('login')"
          >
            登录
          </button>
          <button
            type="button"
            role="tab"
            :aria-selected="activeTab === 'register'"
            class="rounded-[5px] px-3 py-2 text-xs font-semibold transition-colors"
            :class="
              activeTab === 'register'
                ? 'bg-white text-[#18181B] shadow-sm'
                : 'text-[#52525B] hover:text-[#18181B]'
            "
            @click="switchTab('register')"
          >
            邀请码注册（送 200 积分）
          </button>
        </div>

        <form class="mt-4 space-y-3.5" @submit.prevent="submit">
          <div>
            <label for="fc-auth-email" class="mb-1.5 block text-xs font-medium text-[#222222]">邮箱</label>
            <input
              id="fc-auth-email"
              v-model="email"
              type="email"
              autocomplete="email"
              placeholder="name@example.com"
              class="fc-input"
              required
            />
          </div>

          <div>
            <label for="fc-auth-password" class="mb-1.5 block text-xs font-medium text-[#222222]">
              密码{{ activeTab === 'register' ? '（至少 8 位）' : '' }}
            </label>
            <input
              id="fc-auth-password"
              v-model="password"
              type="password"
              :autocomplete="activeTab === 'login' ? 'current-password' : 'new-password'"
              :placeholder="activeTab === 'login' ? '请输入密码' : '请设置至少 8 位密码'"
              class="fc-input"
              required
            />
          </div>

          <div v-if="activeTab === 'register'">
            <label for="fc-auth-nickname" class="mb-1.5 block text-xs font-medium text-[#222222]">昵称（可选）</label>
            <input
              id="fc-auth-nickname"
              v-model="nickname"
              type="text"
              autocomplete="nickname"
              placeholder="展示在作品卡片上的名称"
              class="fc-input"
            />
          </div>

          <div v-if="activeTab === 'register'">
            <label for="fc-auth-invite" class="mb-1.5 block text-xs font-medium text-[#222222]">邀请码</label>
            <input
              id="fc-auth-invite"
              v-model="inviteCode"
              type="text"
              autocomplete="off"
              placeholder="请输入内测邀请码"
              class="fc-input"
              required
            />
            <p class="mt-1.5 text-[11px] leading-relaxed text-[#71717A]">
              注册成功后自动赠送 200 积分，可用于发起多模型对比与提示词优化。暂未获取邀请码也可先前往
              <NuxtLink to="/studio/demo" class="font-medium text-[#E5484D] hover:underline" @click="closeDialog">对比实验室</NuxtLink>
              体验多模型示例对比。
            </p>
          </div>

          <div
            v-if="errorMessage"
            class="rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-3 py-2 text-xs leading-relaxed text-[#C62828]"
            role="alert"
          >
            {{ errorMessage }}
          </div>

          <button type="submit" class="fc-btn fc-btn-primary w-full" :disabled="submitting">
            {{
              submitting
                ? activeTab === 'login'
                  ? '登录中…'
                  : '注册中…'
                : activeTab === 'login'
                  ? '登录'
                  : '注册并领取 200 积分'
            }}
          </button>
        </form>
      </div>
    </div>
  </dialog>
</template>
