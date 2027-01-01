<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'

const config = useRuntimeConfig()
const route = useRoute()
const router = useRouter()
const { authUser, openAuthModal, fetchMe, logout } = useAuthModal()

const apiBase = computed(() => String(config.public.apiBase || '/api'))
const menuOpen = ref(false)
const menuRoot = ref<HTMLElement | null>(null)
const loggingOut = ref(false)

function toggleMenu() {
  menuOpen.value = !menuOpen.value
}

function closeMenu() {
  menuOpen.value = false
}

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
  }
}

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
  <div class="flex min-h-screen flex-col bg-[#F4F4F4] text-[#222222]">
    <!-- 顶部导航栏：50px 纯白简洁导航 -->
    <header class="sticky top-0 z-40 h-[50px] border-b border-[#E8E8E8] bg-white">
      <div class="mx-auto flex h-full max-w-7xl items-center justify-between gap-2 px-3 sm:gap-3 sm:px-6 lg:px-8">
        <div class="flex min-w-0 items-center gap-6">
          <NuxtLink to="/" class="flex shrink-0 items-center gap-2" aria-label="ForkCraft 复刻工坊 首页">
            <img src="/favicon.svg" alt="" class="h-6 w-6" width="24" height="24" />
            <span class="text-sm font-bold tracking-tight text-[#222222]">ForkCraft<span class="hidden sm:inline"> 复刻工坊</span></span>
          </NuxtLink>

          <nav class="hidden items-center gap-1 text-[13px] md:flex" aria-label="主导航">
            <NuxtLink
              to="/"
              class="rounded-[3px] px-2.5 py-1.5 text-[#606060] transition-colors hover:bg-[#F4F4F4] hover:text-[#222222]"
              active-class="!text-[#222222] font-semibold"
            >
              发现作品
            </NuxtLink>
            <NuxtLink
              v-if="authUser"
              to="/my"
              class="rounded-[3px] px-2.5 py-1.5 text-[#606060] transition-colors hover:bg-[#F4F4F4] hover:text-[#222222]"
              active-class="!text-[#222222] font-semibold"
            >
              我的作品
            </NuxtLink>
            <NuxtLink
              to="/studio/demo"
              class="rounded-[3px] px-2.5 py-1.5 text-[#606060] transition-colors hover:bg-[#F4F4F4] hover:text-[#222222]"
              active-class="!text-[#222222] font-semibold"
            >
              对比实验室
            </NuxtLink>
            <NuxtLink
              to="/import"
              class="rounded-[3px] px-2.5 py-1.5 text-[#606060] transition-colors hover:bg-[#F4F4F4] hover:text-[#222222]"
              active-class="!text-[#222222] font-semibold"
            >
              上传作品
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
            登录 / 注册
          </button>

          <div v-else ref="menuRoot" class="relative">
            <button
              type="button"
              class="flex items-center gap-1.5 rounded-[3px] border border-[#E0E0E0] bg-white px-2.5 py-1 text-xs transition-colors hover:bg-[#F4F4F4]"
              :aria-expanded="menuOpen"
              aria-haspopup="menu"
              @click="toggleMenu"
            >
              <span class="max-w-[72px] truncate font-medium text-[#222222] sm:max-w-[110px]">{{ authUser.nickname }}</span>
              <span class="fc-badge fc-num hidden bg-[#FDECEC] text-[#FA5C5C] sm:inline-flex">{{ authUser.credit_balance }} 积分</span>
              <svg class="h-3 w-3 text-[#858585]" viewBox="0 0 12 12" fill="none" aria-hidden="true">
                <path d="M3 4.5L6 7.5L9 4.5" stroke="currentColor" stroke-width="1.4" stroke-linecap="round" stroke-linejoin="round" />
              </svg>
            </button>

            <div
              v-if="menuOpen"
              role="menu"
              class="absolute right-0 mt-1.5 w-56 rounded-[3px] border border-[#DADADA] bg-white py-1.5 shadow-md"
            >
              <div class="border-b border-[#EFEFEF] px-3 pb-2 pt-1">
                <p class="truncate text-xs font-bold text-[#222222]">{{ authUser.nickname }}</p>
                <p class="mt-0.5 truncate text-[11px] text-[#858585]">{{ authUser.email }}</p>
                <p class="mt-1 text-[11px] text-[#606060]">
                  平台余额：<strong class="fc-num text-[#FA5C5C]">{{ authUser.credit_balance }}</strong> 积分
                </p>
              </div>
              <NuxtLink
                to="/my"
                role="menuitem"
                class="block px-3 py-2 text-xs text-[#222222] transition-colors hover:bg-[#F4F4F4]"
                @click="closeMenu"
              >
                我的作品
              </NuxtLink>
              <NuxtLink
                to="/settings"
                role="menuitem"
                class="block px-3 py-2 text-xs text-[#222222] transition-colors hover:bg-[#F4F4F4]"
                @click="closeMenu"
              >
                账号与密钥
              </NuxtLink>
              <div class="my-1 border-t border-[#EFEFEF]" />
              <button
                type="button"
                role="menuitem"
                class="w-full px-3 py-2 text-left text-xs text-[#DC2626] transition-colors hover:bg-[#FEF2F2] disabled:opacity-50"
                :disabled="loggingOut"
                @click="handleLogout"
              >
                {{ loggingOut ? '正在退出…' : '退出登录' }}
              </button>
            </div>
          </div>

          <NuxtLink
            v-if="!authUser"
            to="/settings"
            class="hidden rounded-[3px] px-2.5 py-1.5 text-[13px] text-[#606060] transition-colors hover:bg-[#F4F4F4] hover:text-[#222222] sm:inline-flex"
            active-class="!text-[#222222] font-semibold"
          >
            账号与密钥
          </NuxtLink>

          <NuxtLink to="/import" class="fc-btn fc-btn-primary px-3.5 py-1.5 text-xs">发布</NuxtLink>
        </div>
      </div>
    </header>

    <main class="flex flex-1 flex-col">
      <NuxtPage />
    </main>

    <footer class="border-t border-[#E8E8E8] bg-white py-8">
      <div class="mx-auto flex max-w-7xl flex-col gap-4 px-4 text-xs text-[#858585] sm:flex-row sm:items-center sm:justify-between sm:px-6 lg:px-8">
        <div>
          <p class="font-medium text-[#606060]">ForkCraft 复刻工坊 · 让每一次 AI 创作都可运行、可溯源、可低成本复现</p>
          <p class="mt-1">作品默认私密保存，公开分享前会经过隐私与内容安全检查</p>
        </div>
        <div class="flex items-center gap-4">
          <NuxtLink to="/import" class="transition-colors hover:text-[#222222]">上传作品</NuxtLink>
          <NuxtLink to="/my" class="transition-colors hover:text-[#222222]">我的作品</NuxtLink>
          <NuxtLink to="/settings" class="transition-colors hover:text-[#222222]">账号与密钥</NuxtLink>
          <NuxtLink to="/p/solar-system-3d" class="transition-colors hover:text-[#222222]">示例作品</NuxtLink>
        </div>
      </div>
    </footer>

    <AuthModal />
  </div>
</template>
