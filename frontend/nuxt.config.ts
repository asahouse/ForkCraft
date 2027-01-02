// frontend/nuxt.config.ts —— ForkCraft Nuxt 3 混合渲染（Hybrid Rendering）核心配置
// 架构铁律：Nuxt 3 仅作为 UI 与公开页 SSR 渲染壳，严禁在此处包含数据库连接、积分扣减、LLM 直连或服务端 BYOK 密钥存储。
// 模块职责：Nuxt 3 混合渲染（Hybrid Rendering）总配置 —— 按路由切分渲染策略、区分服务端/浏览器 API 地址、全局 head 元信息与 Tailwind 模块。
// 渲染模式：SSR/SPA 混合 —— `/`、`/explore/**`、`/p/**`（含 `/u/**`）ssr:true 服务 SEO 与分享抓取；`/studio/**`、`/import/**`、`/settings/**`（含 `/my/**`）ssr:false 退化为纯客户端 SPA。
// 关键数据流：SSR 阶段用 internalApiBase 走 Docker 内网直连 Go；浏览器阶段用 public.apiBase（同域 /api），由 Nginx 直接反代 Go 且关闭缓冲，保证 SSE 逐帧实时到达（不经 Node/Nitro）。
// 安全边界：public 配置会被打包进客户端代码，绝不能放任何秘密；sandboxOrigin 是与主站物理隔离的独立沙盒域，仅用于 iframe 加载用户产物。
export default defineNuxtConfig({
  compatibilityDate: '2025-01-01',
  devtools: { enabled: false },

  modules: ['@nuxtjs/tailwindcss'],

  // 关闭 payload 提取：导航数据直接内嵌在 SSR HTML 中，避免 Nitro 为客户端导航生成独立 /_payload.json 在纯静态部署下 404。
  experimental: {
    payloadExtraction: false
  },

  css: ['~/assets/css/main.css'],

  app: {
    head: {
      htmlAttrs: {
        lang: 'zh-CN'
      },
      title: 'ForkCraft 复刻工坊 — AI 对话产物展示与跨模型分叉对比平台',
      meta: [
        { charset: 'utf-8' },
        { name: 'viewport', content: 'width=device-width, initial-scale=1' },
        {
          name: 'description',
          content: '像在线作品托管平台一样在线运行 AI 生成的交互式网页与研报，像 Git 一样 Fork 任意对话节点、裁剪上下文并跨模型并发对比降本。'
        },
        { name: 'theme-color', content: '#FA5C5C' }
      ],
      link: [
        { rel: 'icon', type: 'image/svg+xml', href: '/favicon.svg' },
        { rel: 'apple-touch-icon', href: '/favicon.svg' }
      ]
    }
  },

  // NUXT_PUBLIC_* 环境变量可在运行时覆盖 public 值而无需重新构建；INTERNAL_API_BASE 只存在于服务端进程，不会泄漏到浏览器 bundle。
  runtimeConfig: {
    // 仅服务端可见：SSR 渲染时走 Docker 内网直连 Go API，不经过公网
    internalApiBase: process.env.INTERNAL_API_BASE || 'http://go-api:8080',
    public: {
      // 客户端可见：浏览器走同域 /api，由 Nginx 直转 Go API（不经 Node/Nitro）
      apiBase: process.env.NUXT_PUBLIC_API_BASE || '/api',
      // 独立沙盒域：与主站物理隔离，防止 Cookie 共享与同源读取 localStorage
      sandboxOrigin: process.env.NUXT_PUBLIC_SANDBOX_ORIGIN || 'http://sandbox.localhost'
    }
  },

  // 渲染隔离铁律（仓库级 AGENTS.md）：工作台组件不得编写依赖 SSR 环境的逻辑 —— 这些路由在服务端只输出空壳 HTML，全部逻辑在浏览器执行。
  routeRules: {
    // 1. 强 SEO 公开流量页：100% 真 SSR（禁用 swr 避免 Nitro 将 __NUXT_DATA__ 剥离为 404 的 /_payload.json）
    '/': { ssr: true },
    '/explore/**': { ssr: true },
    '/p/**': { ssr: true },
    '/u/**': { ssr: true },

    // 2. 强交互登录态工作台：关闭 SSR（退化为纯 Vue 3 SPA）
    '/studio/**': { ssr: false },
    '/import/**': { ssr: false },
    '/settings/**': { ssr: false },
    '/my/**': { ssr: false }
  },

  typescript: {
    strict: true
  }
})
