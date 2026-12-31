# MVP 详细技术 PRD、8 周排期与行动优先项全景方案（v2.0 定稿）
## 适用场景：国内首发 · 单人独立开发（Go + DBMS 后端主场 / Nuxt 3 混合渲染前端）· 聚焦两大高传播品类

> [!IMPORTANT]
> **单人冷启动第一原则（Anti-Overengineering）**：
> 在尚未验证陌生人愿意掏出第一笔 ¥9.9 之前，**坚决不做微服务、坚决不自建视频转码与重型容器集群、坚决不先花数万元办齐重资产资质**。
> 本方案充分放大创始人的 **Go + 关系型数据库（DBMS）主场优势**，前端采用最贴近 HTML/CSS/JS 思维的 **Nuxt 3（Vue 3 混合渲染）**——既保证了**百度/Google 全文 SEO 收录与微信/即刻社媒卡片 100 分**，又把重交互工作台设为纯 SPA 彻底避开 SSR 水合坑，单机月成本控制在 **¥300–¥550** 内即可跑通商业验证闭环。
>
> 🤖 **给各级 LLM 编码模型的配套技术契约**：本文档面向人类与全局架构对齐；具体编码落地时，请务必配合读取配套的机器可执行契约文档 **[ai_implementation_spec.md](file:///C:/Users/Benjamin/.gemini/antigravity/brain/5ebe8c7f-1506-4184-b9d6-057507d54013/ai_implementation_spec.md)**（含 RFC-2119 系统铁律、UCAS v1.0 冻结 Schema、多路并发 SSE 复用协议、Go+PG 并发/事务模板及 `SPEC-01`~`SPEC-08` 目标驱动实施卡）。

---

## 一、 MVP 范围裁剪与国内合规/成本校准

### 1.1 严格的边界裁剪（In-Scope vs. Out-of-Scope）

| 模块 | ✅ MVP 必做（In-Scope，死磕极致体验） | ❌ 首期坚决砍掉（Out-of-Scope，防单人烂尾） |
| :--- | :--- | :--- |
| **支持产出品类** | ① **交互式单页网页/小游戏/可视化**（HTML/CSS/JS、SVG、Mermaid）<br>② **结构化图文/长文/商业研报**（Markdown + 高清图片对比画廊） | • 本地视频上传与转码（仅支持 B站/抖音/视频号 外链卡片）<br>• 多文件 Node/Python 云端容器编译（V2 再接微沙盒容器） |
| **对话导入方式** | ① **开源 Chrome 插件一键抓取**（DeepSeek、豆包、Kimi、通义千问、ChatGPT、Claude）<br>② 粘贴 Markdown / 导入标准 JSON<br>③ 手动新建对话实验 | • 实时监听本地 IDE（Cursor/Windsurf）文件系统<br>• 自动模拟执行外部 MCP/API 工具调用（MVP 先支持静态上下文回放） |
| **模型与计费** | • **BYOK 零存储模式**（兼容 OpenAI 协议，支持国内各大官方 API、硅基流动及任意中转站）<br>• **平台积分（Credits）**：Go 后端统一对接**硅基流动 + 阿里云百炼 + 火山方舟** | • 复杂企业 RBAC 权限管理与多席位团队账单<br>• 抽成制付费 Prompt 商城交易系统 |
| **社区与分发** | • 作品独立展示页（真 SSR 支持百度/Google 收录）+ 过程时间轴<br>• **一键生成「跨模型对比战报长图」**（专供小红书/即刻/微信群引流）<br>• 精选广场（人工+实测验证筛选，防 AI 垃圾） | • 复杂的关注/私信/评论盖楼社交系统<br>• 个性化推荐算法流（无算法推荐可规避额外算法备案要求） |

### 1.2 国内双轨合规与支付落地方案（关键避坑）

根据 2025–2026 年中国《生成式人工智能服务管理暂行办法》及属地网信办实操口径：**直接调用已备案基础大模型 API（阿里云百炼、火山方舟、硅基流动、DeepSeek、智谱、Kimi）无需做大模型“双备案”，但面向境内公众正式上线时，需以企业主体办理“属地生成式 AI 应用登记”并显著公示上游模型备案号，同时接入内容安全审核防线。**

为避免单人尚未验证需求就被资质流程拖死，采取 **“双轨推进策略”**：

1. **阶段 A（Week 1–8，内测验证期）**：
   * **形态**：纯 Web 网站（暂不上架小程序/App Store，避开应用商店前置审核），个人域名 ICP 备案即可上线技术原型。
   * **访问控制**：开启 **邀请码内测制（限量 200–500 名种子用户）**，用户导入作品默认**私有（Private）或凭加密链接访问（Unlisted）**，首页仅展示站长亲自审核精选的 30–50 个标杆案例，绝不开放无审核 UGC 广场。
   * **内容护栏**：所有公开申请及模型输入/输出强制经过 Go 后端中间件调用 **阿里云内容安全 API（文本+图片机审）**，并在页面底部显著标明调用模型的名称及官方备案号。
   * **支付验证**：开发极简 **「积分兑换码（卡密）核销系统」**。站长在面包多 / 爱发电 / 微店上架 ¥9.9、¥29.9 积分卡密，用户购买后回网站粘贴核销——**0 资质门槛、1 天上线、直接验证真实付费率！**
2. **阶段 B（Week 6–12，验证通过后转正公测）**：
   * 一旦内测达到 Go 标准（见第五章），立即以低成本（约 ¥1,500–¥2,500）注册**一人有限责任公司**，并行提交：① 企业 ICP 备案与公安网安备案；② 属地网信办“调用型生成式 AI 应用登记”；③ 微信支付商户号 & 支付宝直连支付，平滑替换卡密系统。

### 1.3 单人冷启动固定成本预算（月均 ≤ ¥550）

| 支出项 | 国内推荐选型 | 预估月成本（RMB） |
| :--- | :--- | :---: |
| **云服务器（单机全栈）** | 阿里云/腾讯云轻量应用服务器（**4核8G**，Docker Compose 跑 Nginx + Nuxt3 + Go API + Go Sandbox + PG + Redis，总内存占用约 1.2–1.5GB） | ¥120 – ¥180 / 月 |
| **双独立域名 + SSL** | 主站域名 + 独立沙盒域名（首年采购，免费 Let's Encrypt 泛域名证书） | 折合 ¥15 / 月 |
| **对象存储与 CDN** | 阿里云 OSS / 腾讯云 COS（图片自动转 WebP + 配置防盗链与带宽封顶告警） | ¥20 – ¥60 / 月 |
| **内容安全机审** | 阿里云内容安全（新客免费额度 + 按量极低，内测期几乎忽略不计） | ¥10 – ¥50 / 月 |
| **测试算力与种子补贴** | 硅基流动（含免费开源小模型层）+ 百炼新客免费千万 Token 池 + 火山方舟 | ¥100 – ¥200 / 月 |
| **合计月度烧钱速度** | **极度轻量化，单人无财务压力** | **¥265 – ¥505 / 月** |

---

## 二、 核心产品功能详细需求（Functional PRD）

### 2.1 核心用户流（End-to-End User Flow）

```mermaid
flowchart LR
    U1["1. 多源导入\n(浏览器插件一键抓取 / 粘贴MD / JSON)"] --> U2["2. 自动脱敏预览\n(标红Key与隐私信息 -> 一键打码)"]
    U2 --> U3["3. 生成作品展示页 (真SSR)\n(上方实时HTML/图文沙盒 + 下方对话过程树)"]
    U3 --> U4["4. 选定节点 Fork 分叉\n(裁剪冗余上下文 / 修改提示词)"]
    U4 --> U5["5. 多模型并发回放 (Go SSE)\n(BYOK零存储 或 扣除平台积分)"]
    U5 --> U6["6. 并排视觉/代码 Diff 对比\n(同屏渲染HTML + Token/耗时/成本核算)"]
    U6 --> U7["7. 闭环优化与传播\n(一键压缩为One-Shot提示词 + 生成小红书/即刻对比战报长图)"]
```

---

### 2.2 五大核心模块功能规格

#### 模块 A：多源对话导入与自动脱敏引擎（Ingestion & Auto-Redaction）
1. **开源 Chrome / Edge 插件（核心获客抓手）**：
   * **适配首期平台（国内优先）**：DeepSeek 网页版、豆包、Kimi、通义千问、ChatGPT、Claude（共 6 家，DOM Selector 规则做成云端可热更新 JSON 配置，官网改版无需重审插件）。
   * **一键提取能力**：点击插件图标后，解析当前页面完整对话轮次（User / Assistant），自动识别代码块中的 `html`/`svg`/`mermaid` 产物，打包为标准 **UCAS JSON**，唤起脱敏预览后一键推送至平台导入。
2. **网页端手动导入**：支持拖拽 ChatGPT 官方 `conversations.json`、粘贴带 `User:/Assistant:` 标记的 Markdown 对话，或直接点击“空白新建实验”。
3. **双端隐私脱敏（Privacy-First）**：
   * **客户端前置脱敏**：浏览器端在上传前先跑正则扫描 `sk-xxx` / API Keys、Bearer Token、中国大陆 11 位手机号、邮箱、身份证号、内网 IP（`192.168.x.x` / `10.x.x.x`），高亮提示并一键替换为 `[已脱敏]`。
   * **Go 服务端二次兜底扫描**：用户将项目从 `private` 切换为 `public` 时，Go 后端强制再过一道密钥与敏感信息扫描 + 阿里云机审，彻底杜绝泄露风险。

#### 模块 B：多模态沙盒展示页（itch.io-Style Showcase + 100% SEO）
1. **交互式 HTML / 可视化渲染器**：
   * 支持单文件 HTML（自动兼容 CDN 引入的 Tailwind、Three.js、ECharts、Chart.js、React/Vue UMD，沙盒 CSP 白名单放行主流静态 CDN 如 `cdn.jsdelivr.net` / `unpkg.com` / `cdnjs.cloudflare.com` / 国内 `cdn.staticfile.net`）。
   * 内置工具栏：**桌面端 / 移动端视口切换、刷新重置沙盒、全屏交互运行、查看与一键复制完整源码、下载 `.html` 文件**。
   * 支持 SVG 矢量渲染、Mermaid 流程图直接可视化。
2. **结构化图文与商业研报渲染器**：
   * 精排 Markdown（支持 GFM 表格、KaTeX 公式、代码高亮、目录大纲 TOC），**在 SSR 阶段即完整输出正文 HTML，供百度/Google 深度索引**。
   * 图片类产出支持 **左右滑块对比视图（Before / After Slider）** 或网格画廊（上传自动压缩至 WebP，单图限 ≤5MB）。
3. **可折叠过程时间轴（Process Timeline）**：
   * 展示页下半区清晰列出产出背后的完整对话树（由 Go 递归 CTE 一次查出）：展示**总轮次、使用模型、累计输入/输出 Token、折合人民币成本（如 `¥0.042`）**。
   * 点击任意历史节点可**时光倒流切换上方沙盒画面**。
   * **底部合规标识**：自动展示所涉及模型的名称与上游官方备案号，以及「内容举报」入口。

#### 模块 C：分支实验与跨模型并发对比工作台（Branch & Replay Lab）
1. **任意节点 Fork 分叉**：在自己或他人公开作品的任意 User 消息节点上，点击 **「从此处分叉验证（Fork）」**，创建新分支（原分支只读不破坏）。
2. **上下文裁剪器（Context Pruning）**：勾选/取消勾选上游历史轮次（删掉中间无意义的报错与寒暄），实时显示 **“裁剪后预计节省 Token 比例（如 `-48%`）”**。
3. **多模型并发执行（Go Goroutine 驱动 2–3 路同屏 SSE）**：
   * 勾选 2–3 个对比模型（如 `DeepSeek-V3` vs `Qwen-Max` vs `Doubao-1.5-Pro` 或用户 BYOK 的 `Claude/GPT`）。
   * Go 后端为每个模型启动独立 `goroutine` 并发请求上游 API，通过单条或多路 SSE 实时向 Nuxt 3 工作台流式吐字（独立折叠展示 DeepSeek-R1 等推理模型的思维链 `reasoning_content`）；用户点击「停止生成」时，Go 立刻触发 `context.Cancel()` 秒级掐断上游连接省钱。
   * 输出完成后自动提取 HTML/Markdown，在并排的 2–3 个独立安全沙盒中**同屏实时渲染运行效果**！
4. **量化对比仪（Benchmark Bar）**：每列顶部展示 **模型名称、首字耗时（TTFT）、总耗时、Token 用量、单次成本（¥）**，高亮标注“成本最低”与“速度最快”徽章，支持切换 **「效果并排看 / 代码 Diff / 文本 Diff」**。

#### 模块 D：闭环提示词诊断与战报生成器（Eval-Driven Optimizer）
1. **「多轮对话 → 一键压缩为单轮极简 Prompt」（核心付费爽点）**：
   * 调用高智商推理模型分析整棵对话树，过滤掉中途试错废话，抽取全部隐含约束与视觉/交互细节，生成一条结构化的 **One-Shot System + User Prompt**，并紧跟 **「立刻实跑验收（Test One-Shot）」** 按钮，当场验证 1 轮直出是否能复现同等网页！
2. **「提示词 5 维诊断 + 自动打分（LLM-as-a-Judge）」**：
   * 从 **角色清晰度、约束明确度、上下文信噪比、输出格式规范、边界容错** 5 维诊断原提示词并给出可“一键应用新建分支”的改写 Diff；对并排跑出的多模型结果进行客观打分与点评。
3. **「小红书 / 即刻爆款战报长图」一键导出（核心自然裂变引擎）**：
   * 前端一键生成 3:4 竖版或 16:9 横版对比战报图（含作品缩略图、成本降幅如 `¥0.38 → ¥0.015，降本 96%`、核心提示词摘要及扫码试玩二维码）。

#### 模块 E：BYOK 零信任管理与极简积分账本
1. **BYOK 配置（零落库信任架构）**：兼容 OpenAI 协议（预置硅基流动、阿里云百炼、火山方舟、DeepSeek、Kimi、智谱、自定义 Base URL）。**密钥仅加密存于浏览器 `localStorage`**，通过 HTTPS Header 瞬态传给 Go 无状态代理完成转发后立即释放内存，**绝不落库、绝不打日志**。
2. **平台积分（Credits）体系**：**100 积分 = ¥1.00**；新人送 **200 积分（¥2）**；按上游真实 Token 成本 × **1.30（30% 编排与对比溢价）** 精准结算；内测期用 16 位卡密核销充值（¥9.9 / ¥29.9 / ¥99）。

---

## 三、 最终定稿架构：Nuxt 3（混合渲染）+ Go + PostgreSQL + Redis

### 3.1 架构设计铁律（确保日后人工维护极其清爽）
1. **职责彻底边界化**：
   * **Nuxt 3（Vue 3）只当“纯前端 UI + 公开页 SSR 渲染壳”**：**严禁**在 Nuxt 里写数据库直连、积分账本、大模型流式转发或鉴权业务；所有数据全走 Go API。
   * **Go 掌控 100% 核心后端、并发流、安全沙盒与数据库事务**：发挥你最熟悉的工程与 DBMS 功底，任何核心 Bug 一眼定位。
2. **Nginx 智能分流（SSE 绝不绕道 Node.js！）**：
   * 浏览器发往 `/api/*`（含多模型长连接 SSE 流）的请求，由 **Nginx 直接反代给 Go API（`go-api:8080`）**，彻底绕开 Nuxt Node 进程，零中转开销、极致高并发！
   * 仅页面 HTML 路由（`/`, `/explore/**`, `/p/**`）走 Nuxt 3 Nitro 进程做真 SSR，渲染时通过 Docker 内网调用 `http://go-api:8080/api/v1/public/...`（延迟 < 1ms）。

### 3.2 系统与安全沙盒架构图

```mermaid
flowchart TD
    subgraph Client["客户端 (Browser + Chrome Extension)"]
        EXT["开源采集插件 (MV3)\n(DOM解析 + 前端脱敏)"]
        BRW["用户浏览器\n(访问页面 + LocalStorage 存 BYOK Key)"]
        EXT --> BRW
    end

    subgraph Edge["统一入口网关 (Nginx)"]
        NGX["Nginx 反向代理\n• 页面路由 -> Nuxt3\n• /api/* & SSE流 -> 直连 Go API\n• 独立沙盒域 -> Go Sandbox"]
        BRW --> NGX
    end

    subgraph Frontend["前端容器 (Nuxt 3 - 纯UI与SSR壳, 约150MB内存)"]
        SSR["公开流量页 (ssr: true + SWR缓存)\n/ , /explore , /p/:slug\n(百度/Google全文收录 + 微信OG卡片)"]
        SPA["交互工作台 (ssr: false 纯SPA)\n/studio , /import , /settings\n(无水合坑, 原生读LocalStorage BYOK)"]
        NGX -->|"页面请求"| SSR
        NGX -->|"工作台路由"| SPA
    end

    subgraph Backend["核心后端容器 (Go - 你的绝对主场, 约50MB内存)"]
        GOAPI["Go Main API (Gin/Echo)\n• Goroutine 多模型并发 SSE 网关\n• BYOK 零存储瞬态代理\n• 递归CTE分支树 + 行锁积分账本\n• 提示词压缩优化 + 阿里云内容机审"]
        GOSB["Go 独立沙盒服务 (~100行Go)\nsandbox.your-other-domain.cn\n(强制CSP connect-src none + 无主站Cookie)"]
        DB[("PostgreSQL 16\n(5张核心表 + 递归CTE)")]
        REDIS[("Redis\n(限流 / 并发锁 / SSR缓存)")]
        OSS[("阿里云 OSS / 腾讯云 COS\n(WebP图片 + HTML快照)")]

        NGX -->|"/api/* 直通 (不经Node)"| GOAPI
        SSR -.->|"Docker内网 <1ms 拉取数据"| GOAPI
        NGX -.->|"独立沙盒域 iframe"| GOSB
        GOAPI --> DB
        GOAPI --> REDIS
        GOAPI --> OSS
        GOSB --> OSS
    end
```

### 3.3 Nuxt 3 混合渲染（Hybrid Rendering）与 SEO 核心配置

```ts
// frontend/nuxt.config.ts —— 鱼与熊掌兼得的核心配置
export default defineNuxtConfig({
  modules: ['@nuxtjs/tailwindcss'], // 搭配 Naive UI 或 shadcn-vue
  runtimeConfig: {
    // 仅服务端可见：SSR 渲染时走 Docker 内网直连 Go API，速度极快
    internalApiBase: process.env.INTERNAL_API_BASE || 'http://go-api:8080',
    public: {
      // 客户端可见：浏览器走同域 /api 由 Nginx 直转 Go API
      apiBase: '/api',
      sandboxOrigin: process.env.NUXT_PUBLIC_SANDBOX_ORIGIN || 'https://sandbox.your-other-domain.cn',
    }
  },
  routeRules: {
    // 1. 强 SEO 公开流量页：开启 100% 真 SSR + 短期缓存
    // 👉 百度/Google 抓到完整提示词正文、研报、模型对比表；微信/即刻抓到完美 OG 卡片！
    '/':            { ssr: true, swr: 60 },
    '/explore/**':  { ssr: true, swr: 60 },
    '/p/**':        { ssr: true, swr: 30 },  // 作品展示页

    // 2. 强交互登录态工作台：关闭 SSR（退化为纯 Vue 3 SPA）
    // 👉 彻底免疫流式 SSE、BYOK localStorage、复杂 Diff 编辑器带来的 SSR 水合报错！
    '/studio/**':   { ssr: false },          // 分叉并发对比实验室
    '/import/**':   { ssr: false },          // 导入脱敏预览
    '/settings/**': { ssr: false },          // BYOK 密钥配置 & 卡密核销
  }
})
```

> [!TIP]
> **为什么这一页配置让百度/Google SEO 与社媒卡片直接拉满 100 分？**
> 在 `/p/[slug].vue` 中调用 Nuxt 内置 `useFetch`（SSR 阶段由 Nitro 请求内网 Go API）获取作品数据后，配合 `useSeoMeta({ title, description, ogTitle, ogDescription, ogImage })` 即可自动生成全部标准 Open Graph / Twitter Card / 百度 TDk 标签，并在 HTML 源码中直接吐出完整的对话提示词、模型评测指标与 Markdown 研报文本！同时配套自动生成 `/sitemap.xml` 与 `robots.txt`（屏蔽 `/studio/**`）。

### 3.4 清晰的仓库目录结构（人机维护都一目了然）

```text
forkcraft/
├── backend/                     # 【Go 主场：Gin/Echo + pgx/sqlc + Redis】
│   ├── cmd/
│   │   ├── api/main.go          # 主 API 入口（REST + 并发 SSE + 鉴权 + 计费）
│   │   └── sandbox/main.go      # 独立沙盒域入口（~100行：读快照 + 强CSP头）
│   ├── internal/
│   │   ├── handler/             # HTTP & SSE 控制器（薄胶水层）
│   │   ├── llm/                 # 统一 OpenAI 协议流式客户端（硅基流动/百炼/火山/BYOK）
│   │   ├── optimizer/           # 压缩 One-Shot & 5维打分引擎 + 元提示词模板
│   │   ├── redactor/            # 服务端正则二次脱敏 & 阿里云内容机审客户端
│   │   ├── billing/             # 积分预扣/结算事务（SELECT ... FOR UPDATE）与卡密核销
│   │   └── repo/                # PostgreSQL 数据访问层（含 WITH RECURSIVE 分支树查询）
│   └── migrations/              # 标准 SQL 迁移文件（golang-migrate / goose）
├── frontend/                    # 【Nuxt 3 + Vue 3 (<script setup>) + Tailwind】
│   ├── pages/
│   │   ├── index.vue            # 精选广场首页 (SSR)
│   │   ├── p/[slug].vue         # 作品展示页 + 过程时间轴 + SEO Meta (SSR)
│   │   ├── studio/[id].vue      # 分叉并发对比实验室 (纯 SPA, ssr: false)
│   │   ├── import.vue           # 多源导入与脱敏预览页 (纯 SPA)
│   │   └── settings.vue         # BYOK LocalStorage 配置与卡密核销 (纯 SPA)
│   ├── components/              # 沙盒 iframe 包装器、Diff 对比器、战报长图导出器
│   └── composables/             # SSE 流式消费封装、本地脱敏器、BYOK 加密存取
├── extension/                   # 【Chrome Manifest V3 插件 (TypeScript + Vite/WXT)】
│   └── src/adapters/            # DeepSeek / 豆包 / Kimi / 千问 / ChatGPT / Claude 抓取器
└── deploy/
    ├── docker-compose.yml       # 单机一键编排（Nginx + Nuxt3 + Go API + Sandbox + PG + Redis）
    └── nginx/                   # 主站域 & 独立沙盒域反代与 CSP 安全头配置
```

### 3.5 HTML 沙盒防攻击硬性规范（Go Sandbox 服务必做清单）
1. **双独立主域名物理隔离**：主站 `yourdomain.cn`，沙盒 `your-sandbox.cn`（完全杜绝 Cookie 共享与同源读取主站 `localStorage` 里的 BYOK 密钥）。
2. **Iframe 严格属性**：`<iframe sandbox="allow-scripts allow-forms allow-popups" referrerpolicy="no-referrer" src="https://your-sandbox.cn/render/{artifact_id}"></iframe>`（**严禁同时开启 `allow-scripts` 与 `allow-same-origin`**）。
3. **Go 沙盒强制 CSP 响应头**：
   `Content-Security-Policy: default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' https://cdn.jsdelivr.net https://unpkg.com https://cdn.staticfile.net; style-src 'unsafe-inline' https://cdn.staticfile.net; img-src data: blob: https:; font-src data: https:; connect-src 'none';`
   （`connect-src 'none'` 彻底封死恶意 HTML 向外部偷传数据或发起钓鱼提交！）

### 3.6 核心数据库 Schema（PostgreSQL 5 张表，充分发挥 DBMS 威力）

```sql
-- 1. 用户与余额表
CREATE TABLE users (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  email            VARCHAR(255) UNIQUE,
  phone            VARCHAR(32) UNIQUE,
  nickname         VARCHAR(64) NOT NULL,
  avatar_url       TEXT,
  credit_balance   INTEGER NOT NULL DEFAULT 200, -- 100积分 = ¥1.00, 注册送200积分
  invite_code_used VARCHAR(32),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 2. 作品项目表 (itch.io 页面 + Git Repo)
CREATE TABLE projects (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  owner_id         UUID NOT NULL REFERENCES users(id),
  forked_from_id   UUID REFERENCES projects(id), -- 社区 Fork 溯源图谱
  slug             VARCHAR(128) UNIQUE NOT NULL, -- SEO 友好短链
  title            VARCHAR(200) NOT NULL,
  summary          TEXT,                         -- SEO description & 社媒卡片摘要
  category         VARCHAR(32) NOT NULL,         -- 'html_app' | 'doc_report' | 'image_gallery'
  visibility       VARCHAR(16) NOT NULL DEFAULT 'private', -- 'private' | 'unlisted' | 'public'
  audit_status     VARCHAR(16) NOT NULL DEFAULT 'pending', -- 'pending' | 'approved' | 'rejected'
  is_verified      BOOLEAN NOT NULL DEFAULT FALSE, -- 是否含 >=2 模型实跑对比(推荐门槛)
  cover_image_url  TEXT,                         -- 社媒分享 OG Cover
  default_node_id  UUID,
  view_count       INTEGER NOT NULL DEFAULT 0,
  fork_count       INTEGER NOT NULL DEFAULT 0,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 3. 对话分叉树节点表 (UCAS DAG 核心表，Go 中直接用 WITH RECURSIVE 查询路径)
CREATE TABLE conversation_nodes (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  parent_id        UUID REFERENCES conversation_nodes(id),
  branch_label     VARCHAR(64) NOT NULL DEFAULT 'main',
  role             VARCHAR(16) NOT NULL, -- 'system' | 'user' | 'assistant'
  content          TEXT NOT NULL,
  reasoning        TEXT,                 -- 深度思考思维链 (如 DeepSeek-R1)
  model_provider   VARCHAR(64),          -- 'siliconflow' | 'aliyun_bailian' | 'volcengine' | 'byok'
  model_name       VARCHAR(128),
  model_filing_no  VARCHAR(128),         -- 上游已备案大模型官方备案号(前台公示)
  token_in         INTEGER DEFAULT 0,
  token_out        INTEGER DEFAULT 0,
  cost_credits     INTEGER DEFAULT 0,
  est_cost_cny     NUMERIC(10, 6) DEFAULT 0,
  ttft_ms          INTEGER,
  latency_ms       INTEGER,
  eval_scores      JSONB,                -- LLM-as-a-Judge 5维评分与评语
  artifact_id      UUID,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
CREATE INDEX idx_nodes_project ON conversation_nodes(project_id, parent_id);

-- 4. 多模态产物快照表
CREATE TABLE artifacts (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  project_id       UUID NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
  artifact_type    VARCHAR(32) NOT NULL, -- 'html' | 'svg' | 'mermaid' | 'markdown' | 'image'
  title            VARCHAR(200),
  source_code      TEXT,                 -- 单文件 <= 512KB
  oss_url          TEXT,
  meta             JSONB,
  safety_checked   BOOLEAN NOT NULL DEFAULT FALSE,
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- 5. 原子化积分账本与卡密核销表 (Go 事务 SELECT ... FOR UPDATE 防并发透支)
CREATE TABLE credit_ledger (
  id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
  user_id          UUID NOT NULL REFERENCES users(id),
  delta            INTEGER NOT NULL,
  balance_after    INTEGER NOT NULL,
  reason           VARCHAR(64) NOT NULL, -- 'signup_bonus' | 'redeem_code' | 'replay_run' | 'opt_compress'
  ref_id           VARCHAR(128),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE TABLE redeem_codes (
  code_hash        VARCHAR(64) PRIMARY KEY,
  credits          INTEGER NOT NULL,
  batch_tag        VARCHAR(64),
  used_by          UUID REFERENCES users(id),
  used_at          TIMESTAMPTZ,
  expires_at       TIMESTAMPTZ
);
```

---

## 四、 8 周单人极速开发排期表（Go + Nuxt 3 专属节奏）

| 周次 | 核心里程碑 | 研发交付清单（Concrete Tasks） | 并行非开发任务（合规与增长） | 阶段验收标准（DoD） |
| :---: | :--- | :--- | :--- | :--- |
| **Week 1** | **地基、双域备案与骨架联调** | • 初始化 `backend/`（Go Gin + `pgx` + SQL 迁移）与 `frontend/`（Nuxt 3 + Tailwind + `routeRules` 混合渲染配置）<br>• 跑通单机 `docker-compose.yml`（Nginx + Nuxt3 + Go + PG + Redis）<br>• 完成邀请码注册、JWT/Cookie 鉴权基础接口 | • **立刻采购主站与沙盒双域名并提交个人 ICP 备案**（关键路径耗时 1–2 周！）<br>• 注册硅基流动、百炼、火山方舟 API<br>• **完成零代码需求测水（发布 3 篇手工对比战报）** | 本地/测试机一键拉起全栈容器；Nuxt 3 SSR 首页成功从内网 Go API 拉数据吐出完整 HTML |
| **Week 2** | **UCAS 导入、双端脱敏与 SSR 展示页** | • Go 实现 UCAS JSON / Markdown 导入解析与 `WITH RECURSIVE` 对话树查询接口<br>• 完成 Go 独立沙盒服务（`cmd/sandbox`，注入强 CSP）<br>• 完成 Nuxt 3 `/p/[slug].vue` **真 SSR 展示页**（HTML 沙盒 + Markdown 研报 + 图片滑块 + `useSeoMeta` OG 卡片 + 过程时间轴）<br>• 完成 `/import` 前端正则自动脱敏预览页 | • 用自己做好的 **10 个高质量标杆案例** 灌入测试库，检查微信转发卡片效果与页面源码 SEO 结构 | 粘贴一段含 HTML 的 AI 对话，10 秒生成独立沙盒可运行展示页；查看网页源代码能直接看到完整正文与 OG 标签 |
| **Week 3** | **核心壁垒：Go 并发 SSE 网关与分叉对比台** | • Go `internal/llm` 实现统一 OpenAI 协议流式并发网关（`goroutine + context.Cancel`）与 **BYOK Header 零存储瞬态代理**<br>• 完成分叉接口（指定 `parent_id` 创建新分支 + 上游裁剪列表）<br>• 完成 Nuxt 3 `/studio/[id].vue`（`ssr: false`）**2–3 模型同屏 SSE 流式输出 + 并排实时沙盒渲染** + Token/TTFT/成本核算条 | • 跟进 ICP 备案进度；开通阿里云 OSS（配防盗链与带宽告警）及内容安全机审 API | 任意历史节点点 Fork，同屏并发调用 3 个模型流式生成网页，点停止能秒断上游，并排渲染 3 个网页对比 |
| **Week 4** | **代码 Diff 与闭环提示词优化引擎** | • 工作台补齐「效果预览 / HTML源码 Diff / 文本 Diff」切换视图<br>• Go `internal/optimizer` 落地杀手功能①：**多轮对话一键压缩为 One-Shot Prompt** + 一键实跑验证<br>• 落地杀手功能②：**5 维提示词诊断 + LLM-as-a-Judge 裁判打分** | • 整理国内主流模型最新官方备案号清单配置进 Go 后端<br>• 基于第 1 周测水帖子组建 20–30 人种子微信群 | 完整跑通“10轮纠错网页对话 → 压缩成 1 轮 Prompt → 开源模型 1 轮复现 → 量化降本百分比”全流程 |
| **Week 5** | **开源 Chrome 采集插件 & 裂变战报长图** | • 开发轻量 Chrome MV3 插件（适配 DeepSeek、豆包、Kimi、千问、ChatGPT、Claude 网页版一键抓取 + 脱敏推送至 Go API）<br>• Nuxt 前端实现 **「小红书/即刻 3:4 对比战报长图」一键导出**（含缩略图、降本标签、体验二维码） | • 将 Chrome 插件在 GitHub 开源，写好 README 准备技术社区引流<br>• 制作首批 30 个精选对比作品铺满首页 | DeepSeek 网页聊完点一下插件，30 秒内完成导入、跨模型对比并导出一张可直接发小红书的高清战报图 |
| **Week 6** | **Go 行锁计费、卡密核销与安全压测** | • Go `internal/billing` 用 PostgreSQL `SELECT ... FOR UPDATE` 实现原子化积分预扣/多退少补结算与 16 位卡密核销<br>• 接入 Go 中间件调用阿里云内容安全机审（公开前强制拦截）<br>• 沙盒安全自测：构造恶意 XSS/窃取 Cookie/外联偷数据 HTML 验证完全拦截 | • 在面包多/爱发电上架 ¥9.9 / ¥29.9 内测体验卡密<br>• 备好 3 篇首发干货长文（小红书、即刻/V2EX、掘金/B站） | 完整跑通“注册送 ¥2 → 用完积分 → 购 ¥9.9 卡密核销 → 继续对比优化”的零故障资金闭环 |
| **Week 7** | **首批 200 人封闭内测（Alpha Launch）** | • 极速修复种子用户反馈的各平台 DOM 抓取异常、HTML 依赖库白名单缺失、流式断连 Bug<br>• Go 后端轻量落盘核心转化漏斗统计 SQL 视图 | • 在 V2EX、即刻、Linux.do、WaytoAGI 及小红书发首发帖，限量发放 200 个邀请码进群深度访谈 | 达成 ≥200 名种子用户注册，沉淀 ≥50 个含多模型实跑对比的优质交互作品 |
| **Week 8** | **数据复盘与 Go / Kill 战略决策** | • 针对内测留存最高的高频场景做体验精修与移动端展示适配<br>• 导出《8 周内测漏斗与付费复盘报告》 | • **对照第五章 Go/Kill 红线决策**：达标则立刻注册一人有限公司，启动企业备案、生成式 AI 应用登记与微信/支付宝直连 | 理性决定全面推进商业化或低成本调整止损 |

---

## 五、 第 8 周末 Go / Kill 客观决策红线

| 评估维度 | 🟢 强信号（GO：立刻注册公司全面推进） | 🟡 中性信号（PIVOT：微调方向再测 4 周） | 🔴 危险信号（KILL/停损） |
| :--- | :--- | :--- | :--- |
| **1. 核心激活率** | 导入对话并跑完首次跨模型对比的用户占比 **≥ 40%** | 20% – 39%（排查导入插件或配置门槛摩擦） | < 15% |
| **2. 自传播裂变** | **≥ 15%** 体验用户主动导出对比战报图或对外分享作品链接 | 5% – 14%（需强化视觉展示与战报冲击力） | < 5% |
| **3. 陌生人真实付费** | 内测期至少有 **20 位以上非熟人** 主动购买 ¥9.9+ 卡密（付费率 ≥ 8%–10%） | 5 – 19 人付费（有需求但优化爽点/定价需调整） | 0 – 4 人付费（伪需求警报！） |
| **4. 7 日留存 / 复访** | 种子创作者 7 日留存 **≥ 25%**，愿意持续沉淀多份作品 | 10% – 24%（偏一次性工具，需加强作品集/私有库粘性） | < 10% |

---

## 六、 落地行动优先项全景清单（整合战略、设计、工程的实操执行顺序）

结合你保留的“零代码测水”、“核心协议与提示词细化”以及已锁定的 `Go + Nuxt 3` 架构，以下按 **“风险消除最大化 × 时间关键路径最优”** 排定 **P0 → P4 五大行动优先项**，每一项均明确了**缘由、量化目标与大概实现方式**：

---

### 🥇 优先项 P0（立刻启动 / 第 0–1 周）：双域名 ICP 备案 + 零代码需求测水（原推荐 #2）

* **为什么必须排第一（缘由）**：
  1. **规避最大的创业悲剧——“闷头写 8 周代码，上线没人理”**：在投入数百小时编码之前，先用 3 天时间低成本测试市场对“跨模型降本对比 + 可交互网页过程复现”的真实情绪反应，能立刻验证你的核心卖点有没有天然传播力。
  2. **抢跑不可压缩的审批时间**：国内两个独立域名（主站域 + 沙盒域）的个人 ICP 备案需 7–15 个工作日，必须第 1 天就提交，才能保证第 3–4 周代码成型时直接有合规域名可联调。
* **量化目标（Goal）**：
  1. 第 1 周内完成主站与沙盒双域名采购并提交 ICP 备案初审；
  2. 在小红书、即刻、V2EX 发布 **3 组手工制作的硬核对比战报**，力争达成 **单篇收藏/点赞 ≥ 100**，并通过评论区/表单沉淀 **≥ 30 名愿意等内测码的真实早期种子用户**。
* **大概实现方式（How）**：
  1. 精选 3 个视觉冲击力最强、最容易引发讨论的选题：
     * *选题 1（降本爽点）*：「我用贵价旗舰模型聊了 10 轮才调出的 3D 交互太阳系网页（花费 ¥0.45），提炼压缩成 1 轮提示词后，用国产开源模型 1 轮直出仅花 ¥0.015，附效果对比图与试玩体验」；
     * *选题 2（同题打擂）*：「同一份复杂商业研报/数据可视化大屏提示词，实测 DeepSeek vs 通义千问 vs 豆包谁的网页排版最像设计师」；
     * *选题 3（痛点共鸣）*：「别再发截屏教程了！我在做一个像 itch.io 一样可以直接在线运行 AI 网页、还能一键 Fork 别人对话换模型复现的小工具，大家最想先支持哪几个平台？」
  2. 用 HTML/CSS 或现成设计模板导出高颜值 3:4 竖版对比长图发帖，结尾放极简问卷（金数据/腾讯问卷）收集微信号与常用 AI 平台分布，直接反哺 P1 的插件适配优先级！

---

### 🥈 优先项 P1（第 1 周设计封板）：UCAS 通用对话协议、Chrome 插件采集规范 & 提示词优化元引擎设计（原推荐 #3）

* **为什么必须排在写业务代码前（缘由）**：
  1. **一纸协议定三端，杜绝后期返工**：Go 后端、Nuxt 3 前端和 Chrome 插件三端强依赖统一的数据结构（UCAS）。协议一旦在编码中期推翻重来，三端联调成本翻倍。
  2. **先离线跑通“付费核心价值”**：用户之所以愿意花 ¥9.9 买你的积分而不是直接去官网问免费模型，核心买单点是 **“多轮对话一键压缩为 One-Shot Prompt 并且实测能复现”** 以及 **“5 维客观诊断打分”**。必须在写后端业务代码前，先离线把这套元提示词（Meta-Prompt）调到稳定好用、结构化 JSON 输出 100% 不崩。
* **量化目标（Goal）**：
  1. 输出一版冻结的 **`UCAS v1.0 JSON Schema`** 文档（覆盖对话节点树、思维链、产物代码块、模型元数据、脱敏标记）；
  2. 摸清国内 6 大目标网页端（DeepSeek、豆包、Kimi、通义千问、ChatGPT、Claude）的 DOM 结构与脱敏正则测试集（针对常见 Key/手机号/邮箱/内网 IP 脱敏准确率 ≥ 98%）；
  3. 离线调通 2 套核心元提示词（`Compress-to-OneShot` 与 `5-Dim Judge`），在 5 组真实多轮 HTML/研报对话上跑出稳定、惊艳、严格符合 JSON Schema 的优化结果。
* **大概实现方式（How）**：
  1. **UCAS 协议设计**：用 JSON Schema + Go Struct 同步定义，确保既支持线性对话导入，也支持带 `parent_id` 的多分支树结构。
  2. **插件抓取抗改版设计**：不把各家官网的 CSS Selector 写死在插件代码里，而是抽成一份极轻的 `adapters-config.json`（上线后托管在 Go 后端静态接口，插件每天缓存拉取一次；哪家网页改版，改 1 行配置全网生效，免去 Chrome 商店重新审核）。
  3. **元提示词离线打磨**：写一个几十行的 Go 测试脚本直连硅基流动/百炼，输入真实 10 轮纠错聊天记录，强制 Structured Outputs（JSON Mode）输出 `{ optimized_system_prompt, optimized_user_prompt, removed_noise_turns, rationale }`，随后自动把生成的 One-Shot 喂给便宜模型实跑，肉眼验收还原度达标后固化进 `backend/internal/optimizer/`。

---

### 🥉 优先项 P2（第 1–4 周工程主战场）：`Go + PostgreSQL + Redis + Nuxt 3 (混合渲染)` MVP 核心脚手架与引擎开发

* **为什么这样分步落地（缘由）**：
  * 按照 **“先打通垂直切片（Vertical Slice），再横向加功能”** 的单人工程法则，前 4 周集中火力攻克技术含金量最高、最体现产品差异化的三个闭环：**SSR 展示与安全沙盒 → Go 多模型并发 SSE 分叉对比 → 一键压缩优化验收**，确保第 4 周末你手里就有一个能震撼种子用户的真实在线 Demo。
* **量化目标（Goal）**：
  1. 单条 `docker compose up -d` 拉起全套 6 个容器，空载内存 < 1.5GB；
  2. 公开展示页 `/p/:slug` 使用 `curl` 抓取即可看到完整中文正文、提示词与 OG Meta 标签（百度/微信 100% 友好），独立沙盒域严格拦截恶意 XSS 与外联请求；
  3. `/studio` 工作台实现 3 模型并发流式吐字、任意时刻一键中断上游、并排实时渲染 3 个网页且精准显示 Token 与人民币成本。
* **大概实现方式（How）**：
  1. **Go 后端**：用 Gin/Echo 搭骨架，`pgx` + `sqlc`（或 GORM）操作 PostgreSQL；递归 CTE 查对话链；用标准 `net/http` + `bufio.Scanner` 封装 OpenAI-Compatible SSE 流式客户端（200 行无黑盒代码，同时兼容硅基流动/百炼/火山/BYOK），前端取消请求时透传 `r.Context()` 立刻断开上游；独立 `cmd/sandbox` 编译成轻量沙盒服务。
  2. **Nuxt 3 前端**：严格执行 `routeRules` 混合渲染（公开页 `ssr: true`，工作台 `ssr: false`）；UI 组件选用 Tailwind CSS + Naive UI / shadcn-vue，由 AI 生成初稿、你用熟悉的 HTML/CSS/JS 快速精修交互细节；Nginx 将 `/api/*` 直转 Go API（关闭 `proxy_buffering off` 保证 SSE 零延迟吐字）。

---

### 🏅 优先项 P3（第 5–6 周增长与商业化闭环）：开源采集插件、战报长图生成器、行锁计费与内容机审

* **为什么放在核心引擎跑通之后（缘由）**：
  * 等核心对比与展示已经足够惊艳后，迅速接上 **“入口（插件降门槛）+ 出口（战报长图造裂变）+ 钱袋子（卡密变现与防刷）+ 防火墙（阿里云机审）”**，让产品具备对外接客和收钱的完整能力。
* **量化目标（Goal）**：
  1. Chrome 插件实现从 DeepSeek/豆包/Kimi 等主流页面 **≤ 3 次点击、30 秒内完成脱敏导入**，并在 GitHub 开源收获首批开发者 Star；
  2. 对比结果页一键导出不失真、排版精致的 3:4 / 16:9 战报长图；
  3. 高并发压测下积分余额绝不出现负数（行锁零漏洞），卡密 1 秒核销到账，敏感违规文本/HTML 公开拦截率 100%。
* **大概实现方式（How）**：
  1. **Chrome 插件**：基于 WXT / Vite + TypeScript 编写 Manifest V3 插件，读取当前 Tab DOM → 按 `adapters-config.json` 组装 UCAS JSON → 弹窗展示脱敏高亮 → 通过已登录 Cookie 或一次性导入 Token POST 到 Go API 并打开预览页。
  2. **战报长图**：Nuxt 前端用 `html-to-image`（或 `modern-screenshot`）将专门设计的隐形高颜值海报 DOM 节点导出为高清 PNG（包含作品截图、降本数据徽章、平台水印与当前页二维码）。
  3. **计费与机审**：Go 在发起平台积分模型调用前，用 PG 事务 `SELECT credit_balance FROM users WHERE id=$1 FOR UPDATE` 预扣最大估算积分，流式结束后按真实 Usage 退还差额并写入 `credit_ledger`；在面包多/爱发电上架卡密，后端批量生成 SHA-256 哈希存入 `redeem_codes`；Go 公开接口与模型调用链路接入阿里云内容安全 SDK 同步拦截。

---

### 🎯 优先项 P4（第 7–8 周验证与放量决断）：200 人封闭内测与合规转正切换

* **为什么严格设卡（缘由）**：
  * 坚持“不见兔子不撒鹰”——把重资产动作（注册公司、对公账户、记账报税、属地网信办生成式 AI 应用登记、微信/支付宝直连商户接入）精准压在**看见真实付费信号之后**，最大程度保护单人创始人的现金与精力。
* **量化目标（Goal）**：
  * 完成 ≥ 200 名种子用户深度内测，检验第五章 Go/Kill 4 项硬指标（重点盯紧 **≥ 20 位陌生人真实购买 ¥9.9+ 卡密**）。
* **大概实现方式（How）**：
  * 用 P0 积累的种子意向名单 + V2EX/即刻/Linux.do/小红书限码发放内测邀请码；每日在 Go 后端跑一条 SQL 漏斗统计（注册 → 导入 → 首次对比 → 压缩优化 → 导战报 → 卡密付费）；一旦过线，立即启动一人有限公司注册与属地生成式 AI 应用登记，并将卡密模块无缝切换为微信/支付宝直连支付，开启全网公测！
