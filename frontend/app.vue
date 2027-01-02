<script setup lang="ts">
// 模块职责：全站根布局 —— 固定顶栏（主导航 / 登录态 / 积分展示）、移动端抽屉导航、页脚，以及全局登录弹窗 <AuthModal> 的挂载点。
// 渲染模式：通用（公开页走 SSR、工作台走 SPA 时都会渲染本布局）。因此 setup 顶层不得直接访问 window/document，DOM 操作全部放进 onMounted。
// 关键数据流：onMounted 调 fetchMe 探询 Cookie 会话 → 写入 useAuthModal 的全局 useState → 模板按 authUser 有无切换登录按钮 / 用户菜单。
// 安全边界：积分余额只是 Go 返回的只读展示字段，前端不做任何积分计算或扣减；所有请求经同域 /api 由 Nginx 直转 Go。
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'

const config = useRuntimeConfig()
const route = useRoute()
const router = useRouter()
const { authUser, openAuthModal, fetchMe, logout } = useAuthModal()

const apiBase = computed(() => String(config.public.apiBase || '/api'))
const menuOpen = ref(false)
const mobileNavOpen = ref(false)
const menuRoot = ref<HTMLElement | null>(null)
const loggingOut = ref(false)

// 路由切换即收起两个浮层，避免跳转后菜单仍悬浮遮挡新页面内容。
watch(
  () => route.fullPath,
  () => {
    mobileNavOpen.value = false
    menuOpen.value = false
  }
)

function toggleMenu() {
  mobileNavOpen.value = false
  menuOpen.value = !menuOpen.value
}

function toggleMobileNav() {
  menuOpen.value = false
  mobileNavOpen.value = !mobileNavOpen.value
}

function closeMenu() {
  menuOpen.value = false
}

// 用 document 级点击 + contains 判断“点击菜单外部”关闭；菜单触发按钮本身在 menuRoot 内，不会被误判为外部点击。
function handleDocumentClick(event: MouseEvent) {
  if (!menuOpen.value) return
  const target = event.target as Node | null
  if (menuRoot.value && target && !menuRoot.value.contains(target)) {
    menuOpen.value = false
  }
}

function handleKeydown(event: KeyboardEvent) {
  if (event.key === 'Escape') {
    menuOpen.value = false
    mobileNavOpen.value = false
  }
}

// loggingOut 防重入避免重复登出请求；登出后若停留在私有页 /my 必须跳回首页，防止展示已失效的登录态内容。
async function handleLogout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await logout(apiBase.value)
    menuOpen.value = false
    if (route.path === '/my') {
      await router.push('/')
    }
  } finally {
    loggingOut.value = false
  }
}

// 会话探询放在 onMounted（仅客户端执行）：SSR 与水合阶段不发带凭证请求，保证服务端与浏览器首帧渲染一致，避免水合不匹配。
onMounted(() => {
  void fetchMe(apiBase.value)
  document.addEventListener('click', handleDocumentClick)
  document.addEventListener('keydown', handleKeydown)
})

onBeforeUnmount(() => {
  document.removeEventListener('click', handleDocumentClick)
  document.removeEventListener('keydown', handleKeydown)
})
</script>

<template>
  <div class="flex min-h-screen flex-col bg-[#F7F6F3] text-[#18181B]">
    <!-- 顶部导航栏：54px 温润白底，统一 1280px 版心 -->
    <header class="sticky top-0 z-40 h-[54px] border-b border-black/[0.07] bg-white/95 backdrop-blur-sm">
      <div class="mx-auto flex h-full max-w-7xl items-center justify-between gap-2 px-4 sm:gap-4 sm:px-6 lg:px-8">
        <div class="flex min-w-0 items-center gap-2.5 sm:gap-6">
          <button
            type="button"
            class="inline-flex h-8 w-8 shrink-0 items-center justify-center rounded-[6px] text-[#52525B] transition-colors hover:bg-[#F2F1ED] hover:text-[#18181B] md:hidden"
            :aria-expanded="mobileNavOpen"
            aria-controls="fc-mobile-nav"
            aria-label="展开主导航"
            @click="toggleMobileNav"
          >
            <svg v-if="!mobileNavOpen" class="h-[18px] w-[18px]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round">
              <path d="M4 7h16M4 12h16M4 17h16" />
            </svg>
            <svg v-else class="h-[18px] w-[18px]" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round">
              <path d="M6 6l12 12M18 6l-12 12" />
            </svg>
          </button>

          <NuxtLink to="/" class="flex shrink-0 items-center gap-2" aria-label="ForkCraft 复刻工坊 首页">
            <img src="/favicon.svg" alt="" class="h-6 w-6" width="24" height="24" />
            <span class="text-[15px] font-bold tracking-tight text-[#18181B]">ForkCraft<span class="hidden sm:inline"> 复刻工坊</span></span>
          </NuxtLink>

          <nav class="hidden items-center gap-1 text-[13.5px] md:flex" aria-label="主导航">
            <NuxtLink
              to="/"
              class="rounded-[6px] px-3 py-1.5 text-[#52525B] transition-colors hover:bg-[#F2F1ED] hover:text-[#18181B]"
              exact-active-class="bg-[#F2F1ED] !text-[#18181B] font-semibold"
            >
              发现作品
            </NuxtLink>
            <NuxtLink
              v-if="authUser"
              to="/my"
              class="rounded-[6px] px-3 py-1.5 text-[#52525B] transition-colors hover:bg-[#F2F1ED] hover:text-[#18181B]"
              active-class="bg-[#F2F1ED] !text-[#18181B] font-semibold"
            >
              我的作品
            </NuxtLink>
            <NuxtLink
              to="/studio/demo"
              class="rounded-[6px] px-3 py-1.5 text-[#52525B] transition-colors hover:bg-[#F2F1ED] hover:text-[#18181B]"
              :class="route.path.startsWith('/studio') ? 'bg-[#F2F1ED] !text-[#18181B] font-semibold' : ''"
            >
              对比实验室
            </NuxtLink>
            <NuxtLink
              v-if="!authUser"
              to="/settings"
              class="rounded-[6px] px-3 py-1.5 text-[#52525B] transition-colors hover:bg-[#F2F1ED] hover:text-[#18181B]"
              active-class="bg-[#F2F1ED] !text-[#18181B] font-semibold"
            >
              账号与密钥
            </NuxtLink>
          </nav>
        </div>

        <div class="flex shrink-0 items-center gap-2">
          <button
            v-if="!authUser"
            type="button"
            class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs"
            @click="openAuthModal"
          >
            登录
          </button>

          <div v-else ref="menuRoot" class="relative">
            <button
              type="button"
              class="flex items-center gap-2 rounded-[6px] border border-black/[0.09] bg-white px-2.5 py-1.5 text-xs transition-colors hover:bg-[#F7F6F3]"
              :aria-expanded="menuOpen"
              aria-haspopup="menu"
              @click="toggleMenu"
            >
              <span class="inline-flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-[#18181B] text-[10px] font-bold text-white" aria-hidden="true">
                {{ (authUser.nickname || 'U').slice(0, 1).toUpperCase() }}
              </span>
              <span class="max-w-[72px] truncate font-semibold text-[#18181B] sm:max-w-[110px]">{{ authUser.nickname }}</span>
              <span class="fc-badge fc-num hidden bg-[#FEF2F2] text-[#E5484D] sm:inline-flex">{{ authUser.credit_balance }} 积分</span>
              <svg class="h-3 w-3 text-[#8A8A93]" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path d="M3 4.5L6 7.5L9 4.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>

            <div
              v-if="menuOpen"
              role="menu"
              class="absolute right-0 mt-1.5 w-56 rounded-[8px] border border-black/[0.08] bg-white py-1.5 shadow-[0_10px_30px_rgba(24,24,27,0.12)]"
            >
              <div class="border-b border-black/[0.06] px-3.5 pb-2.5 pt-1.5">
                <p class="truncate text-xs font-bold text-[#18181B]">{{ authUser.nickname }}</p>
                <p class="mt-0.5 truncate text-[11px] text-[#8A8A93]">{{ authUser.email }}</p>
                <p class="mt-1.5 text-[11px] text-[#52525B]">
                  可用余额：<strong class="fc-num text-[#E5484D]">{{ authUser.credit_balance }}</strong> 积分
                </p>
              </div>
              <NuxtLink
                to="/my"
                role="menuitem"
                class="block px-3.5 py-2 text-xs text-[#18181B] transition-colors hover:bg-[#F7F6F3]"
                @click="closeMenu"
              >
                我的作品
              </NuxtLink>
              <NuxtLink
                :to="`/u/${encodeURIComponent(authUser.id)}`"
                role="menuitem"
                class="block px-3.5 py-2 text-xs text-[#18181B] transition-colors hover:bg-[#F7F6F3]"
                @click="closeMenu"
              >
                我的公开主页
              </NuxtLink>
              <NuxtLink
                to="/settings"
                role="menuitem"
                class="block px-3.5 py-2 text-xs text-[#18181B] transition-colors hover:bg-[#F7F6F3]"
                @click="closeMenu"
              >
                账号与密钥
              </NuxtLink>
              <div class="my-1 border-t border-black/[0.06]" />
              <button
                type="button"
                role="menuitem"
                class="w-full px-3.5 py-2 text-left text-xs text-[#DC2626] transition-colors hover:bg-[#FEF2F2] disabled:opacity-50"
                :disabled="loggingOut"
                @click="handleLogout"
              >
                {{ loggingOut ? '正在退出…' : '退出登录' }}
              </button>
            </div>
          </div>

          <NuxtLink
            v-if="route.path !== '/import'"
            to="/import"
            class="fc-btn fc-btn-primary px-3.5 py-1.5 text-xs"
          >
            发布作品
          </NuxtLink>
        </div>
      </div>

      <!-- 移动端抽屉式主导航 -->
      <nav
        v-if="mobileNavOpen"
        id="fc-mobile-nav"
        aria-label="移动端主导航"
        class="border-b border-black/[0.08] bg-white px-4 pb-3 pt-2 shadow-[0_8px_24px_rgba(24,24,27,0.08)] md:hidden"
      >
        <div class="flex flex-col gap-1 text-sm">
          <NuxtLink
            to="/"
            class="rounded-[6px] px-3 py-2 text-[#52525B] hover:bg-[#F2F1ED] hover:text-[#18181B]"
            exact-active-class="bg-[#F2F1ED] !text-[#18181B] font-semibold"
          >
            发现作品
          </NuxtLink>
          <NuxtLink
            v-if="authUser"
            to="/my"
            class="rounded-[6px] px-3 py-2 text-[#52525B] hover:bg-[#F2F1ED] hover:text-[#18181B]"
            active-class="bg-[#F2F1ED] !text-[#18181B] font-semibold"
          >
            我的作品
          </NuxtLink>
          <NuxtLink
            to="/studio/demo"
            class="rounded-[6px] px-3 py-2 text-[#52525B] hover:bg-[#F2F1ED] hover:text-[#18181B]"
            :class="route.path.startsWith('/studio') ? 'bg-[#F2F1ED] !text-[#18181B] font-semibold' : ''"
          >
            对比实验室
          </NuxtLink>
          <NuxtLink
            to="/settings"
            class="rounded-[6px] px-3 py-2 text-[#52525B] hover:bg-[#F2F1ED] hover:text-[#18181B]"
            active-class="bg-[#F2F1ED] !text-[#18181B] font-semibold"
          >
            账号与密钥
          </NuxtLink>
          <NuxtLink
            to="/import"
            class="rounded-[6px] px-3 py-2 text-[#E5484D] font-semibold hover:bg-[#FEF2F2]"
          >
            发布作品
          </NuxtLink>
        </div>
      </nav>
    </header>

    <main class="flex flex-1 flex-col">
      <NuxtPage />
    </main>

    <footer class="border-t border-black/[0.06] bg-white py-7">
      <div class="mx-auto flex max-w-7xl flex-col gap-3 px-4 text-xs text-[#8A8A93] sm:flex-row sm:items-center sm:justify-between sm:px-6 lg:px-8">
        <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1">
          <span class="font-semibold text-[#18181B]">© 2027 ForkCraft 复刻工坊</span>
          <span class="hidden text-[#D4D2CC] sm:inline" aria-hidden="true">/</span>
          <span class="text-[#71717A]">AI 对话产物展示与跨模型对比</span>
        </div>
        <div class="flex flex-wrap items-center gap-5">
          <NuxtLink to="/import" class="transition-colors hover:text-[#18181B]">发布作品</NuxtLink>
          <NuxtLink to="/my" class="transition-colors hover:text-[#18181B]">我的作品</NuxtLink>
          <NuxtLink to="/settings" class="transition-colors hover:text-[#18181B]">账号与密钥</NuxtLink>
          <NuxtLink to="/p/solar-system-3d" class="transition-colors hover:text-[#18181B]">3D 太阳系示例</NuxtLink>
        </div>
      </div>
    </footer>

    <AuthModal />
  </div>
</template>
