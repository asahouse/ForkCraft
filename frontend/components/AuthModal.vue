<script setup lang="ts">
import type { AuthUser } from '~/composables/useAuth'

type AuthTab = 'login' | 'register'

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
let pointerDownOnBackdrop = false

const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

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

function handleNativeClose() {
  if (modalOpen.value) closeAuthModal()
}

function handleNativeCancel(event: Event) {
  event.preventDefault()
  closeDialog()
}

function onWindowKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape' && modalOpen.value) {
    event.preventDefault()
    closeDialog()
  }
}

function handlePointerDown(event: PointerEvent) {
  pointerDownOnBackdrop = event.target === dialogRef.value
}

function handlePointerUp(event: PointerEvent) {
  if (pointerDownOnBackdrop && event.target === dialogRef.value) {
    closeDialog()
  }
  pointerDownOnBackdrop = false
}

function switchTab(tab: AuthTab) {
  activeTab.value = tab
  errorMessage.value = ''
  password.value = ''
}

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

    email.value = ''
    nickname.value = ''
    password.value = ''
    inviteCode.value = ''
    completeAuthLogin(body.data)
    const el = dialogRef.value
    if (el && el.open) el.close()
  } catch {
    errorMessage.value = '网络异常，请检查连接后重试'
  } finally {
    submitting.value = false
  }
}

watch(
  () => route.fullPath,
  () => {
    if (modalOpen.value) closeDialog()
  }
)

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
