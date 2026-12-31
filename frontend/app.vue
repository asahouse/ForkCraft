<template>
  <div class="min-h-screen flex flex-col bg-slate-950 text-slate-100">
    <!-- 顶部导航栏 -->
    <header class="sticky top-0 z-40 border-b border-slate-800/80 bg-slate-950/85 backdrop-blur-md">
      <div class="mx-auto flex h-16 max-w-7xl items-center justify-between px-4 sm:px-6 lg:px-8">
        <NuxtLink to="/" class="flex items-center gap-2.5 group">
          <div class="flex h-8 w-8 items-center justify-center rounded-lg bg-gradient-to-br from-cyan-400 to-indigo-500 text-slate-950 font-black text-sm shadow-lg shadow-cyan-500/20">
            FC
          </div>
          <div class="flex flex-col leading-tight">
            <span class="text-base font-bold tracking-tight text-white group-hover:text-cyan-300 transition-colors">
              ForkCraft
            </span>
            <span class="text-[10px] text-slate-400">AI 对话分叉对比实验室</span>
          </div>
        </NuxtLink>

        <nav class="hidden md:flex items-center gap-1 text-sm">
          <NuxtLink
            to="/"
            class="rounded-lg px-3 py-1.5 text-slate-300 hover:bg-slate-800/70 hover:text-white transition-colors"
            active-class="bg-slate-800 text-white"
          >
            精选广场
          </NuxtLink>
          <NuxtLink
            to="/import"
            class="rounded-lg px-3 py-1.5 text-slate-300 hover:bg-slate-800/70 hover:text-white transition-colors"
            active-class="bg-slate-800 text-white"
          >
            导入对话
          </NuxtLink>
          <NuxtLink
            to="/studio/demo"
            class="rounded-lg px-3 py-1.5 text-slate-300 hover:bg-slate-800/70 hover:text-white transition-colors"
            active-class="bg-slate-800 text-white"
          >
            对比工作台
          </NuxtLink>
          <NuxtLink
            to="/settings"
            class="rounded-lg px-3 py-1.5 text-slate-300 hover:bg-slate-800/70 hover:text-white transition-colors"
            active-class="bg-slate-800 text-white"
          >
            BYOK 设置
          </NuxtLink>
        </nav>

        <div class="flex items-center gap-2.5">
          <NuxtLink
            to="/import"
            class="rounded-lg bg-cyan-400 px-3.5 py-1.5 text-xs sm:text-sm font-semibold text-slate-950 hover:bg-cyan-300 transition-colors shadow-sm shadow-cyan-500/20"
          >
            + 导入 / 新建实验
          </NuxtLink>
        </div>
      </div>
    </header>

    <!-- 页面主内容 -->
    <main class="flex-1">
      <NuxtPage />
    </main>

    <!-- 统一页脚 -->
    <footer class="border-t border-slate-800/70 bg-slate-950/90 py-8 mt-16">
      <div class="mx-auto flex max-w-7xl flex-col gap-4 px-4 sm:flex-row sm:items-center sm:justify-between sm:px-6 lg:px-8 text-xs text-slate-400">
        <div>
          <p class="font-medium text-slate-300">ForkCraft · 让每一次 AI 生成都可运行、可溯源、可低成本复现</p>
          <p class="mt-1 text-slate-500">
            独立安全沙盒隔离渲染 · BYOK 密钥仅存于本地浏览器 localStorage · 公开内容经安全扫描与合规审核
          </p>
        </div>
        <div class="flex items-center gap-4">
          <NuxtLink to="/import" class="hover:text-cyan-300 transition-colors">导入脱敏</NuxtLink>
          <NuxtLink to="/settings" class="hover:text-cyan-300 transition-colors">隐私与密钥</NuxtLink>
          <NuxtLink to="/p/solar-system-3d" class="hover:text-cyan-300 transition-colors">示例作品</NuxtLink>
        </div>
      </div>
    </footer>
  </div>
</template>
