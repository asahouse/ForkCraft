<script setup lang="ts">
const { authUser, openAuthModal } = useAuthModal()
</script>

<template>
  <div class="flex min-h-screen flex-col bg-[#F4F4F4] text-[#222222]">
    <!-- 顶部导航栏：50px 纯白简洁导航 -->
    <header class="sticky top-0 z-40 h-[50px] border-b border-[#E8E8E8] bg-white">
      <div class="mx-auto flex h-full max-w-7xl items-center justify-between gap-3 px-4 sm:px-6 lg:px-8">
        <div class="flex min-w-0 items-center gap-6">
          <NuxtLink to="/" class="flex shrink-0 items-center gap-2" aria-label="ForkCraft 复刻工坊 首页">
            <img src="/favicon.svg" alt="" class="h-6 w-6" width="24" height="24" />
            <span class="text-sm font-bold tracking-tight text-[#222222]">ForkCraft 复刻工坊</span>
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
          <div v-else class="flex items-center gap-1.5 text-xs">
            <span class="max-w-[120px] truncate text-[#606060]">{{ authUser.nickname }}</span>
            <span class="fc-badge fc-num bg-[#FDECEC] text-[#FA5C5C]">{{ authUser.credit_balance }} 积分</span>
          </div>

          <NuxtLink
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

    <main class="flex-1">
      <NuxtPage />
    </main>

    <footer class="mt-12 border-t border-[#E8E8E8] bg-white py-8">
      <div class="mx-auto flex max-w-7xl flex-col gap-4 px-4 text-xs text-[#858585] sm:flex-row sm:items-center sm:justify-between sm:px-6 lg:px-8">
        <div>
          <p class="font-medium text-[#606060]">ForkCraft 复刻工坊 · 让每一次 AI 创作都可运行、可溯源、可低成本复现</p>
          <p class="mt-1">作品默认私密保存，公开分享前会经过隐私与内容安全检查</p>
        </div>
        <div class="flex items-center gap-4">
          <NuxtLink to="/import" class="transition-colors hover:text-[#222222]">上传作品</NuxtLink>
          <NuxtLink to="/settings" class="transition-colors hover:text-[#222222]">账号与密钥</NuxtLink>
          <NuxtLink to="/p/solar-system-3d" class="transition-colors hover:text-[#222222]">示例作品</NuxtLink>
        </div>
      </div>
    </footer>

    <AuthModal />
  </div>
</template>
