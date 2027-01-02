# ForkCraft（复刻工坊）架构与代码阅读导览

> 本文面向熟悉 **HTML / CSS / JS** 与 **Go / Java / DBMS** 的维护者编写，帮助你在 5 分钟内理清全仓目录结构、7 容器运行拓扑、Nuxt 3 隐式约定、6 条核心业务链路、数据库事务不变量以及常见需求的定位修改入口。

---

## 1. 运行时架构与 7 容器拓扑

线上通过 `deploy/docker-compose.yml` 编排 7 个服务，核心流量分层遵循三条硬边界：
1. **API 与 SSE 直通 Go**：Nginx 将 `/api/*` 直接反代到 `go-api:8080`（关闭缓冲、超时 300s、单次请求体上限 `21m` 对齐 20MB 导入限制），避免长连接 SSE 被 Node/Nitro 缓冲或截断。
2. **混合渲染（SSR + SPA）**：Nginx 将其余页面请求交给 Nuxt 3（`frontend:3000`），公开页（`/`、`/p/[slug]`、`/u/[id]`）走 SSR 保障 SEO 与首屏速度，工作台与个人管理页（`/studio/[id]`、`/import`、`/my`、`/settings`）走客户端 SPA。
3. **产物隔离沙盒独立域**：可运行 HTML/SVG 产物强制由 `sandbox.localhost` 经 `go-sandbox:8090` 渲染（已公开过审且 `safety_checked = TRUE` 的产物走无票据直链，私有/未审预览走 1 小时 HMAC 签名票据）；iframe 严禁授予 `allow-same-origin`，彻底隔离主站 Cookie 与 DOM。

```mermaid
flowchart LR
    Browser["用户浏览器"] -->|HTTP / SSE / HTML| Nginx["nginx :80"]
    Nginx -->|"/api/* (关闭缓冲)"| API["go-api :8080"]
    Nginx -->|"/* (SSR / SPA)"| Web["frontend (Nuxt 3) :3000"]
    Nginx -->|"Host: sandbox.localhost"| Sandbox["go-sandbox :8090"]
    Web -->|"SSR 内部直连 /api/*"| API
    API -->|pgx 事务 / FOR UPDATE| PG[("PostgreSQL 16")]
    API -->|分布式并发锁 / 探活| Redis[("Redis 7")]
    API -->|非 SSR 分享页渲染| Renderer["link-renderer :8095 (Playwright)"]
    API -->|BYOK 瞬态转发 / 平台密钥| LLM["外部大模型 API"]
    Sandbox -->|按 artifact_id / 签名读取| PG
```

---

## 2. 仓库目录与模块职责地图

### 2.1 Go 后端（`backend/`）

| 路径 | 职责说明 |
| :--- | :--- |
| `backend/cmd/api/main.go` | 主 API 入口：加载配置、建 PG 连接池、按 Public / Optional-Auth / RequireAuth 三级注册路由、挂载 `recover -> requestID -> accessLog` 中间件、`WriteTimeout=0` 保障 SSE。 |
| `backend/cmd/sandbox/main.go` | 独立产物沙盒服务：校验公开 `safety_checked` 状态或 HMAC 签名票据，输出强 CSP + `nosniff` + `no-referrer` 响应头，渲染单文件 HTML/SVG 产物。 |
| `backend/internal/config/` | 环境变量解析与默认值加载（优先 `SANDBOX_SIGNING_SECRET`，向后兼容 `SANDBOX_SECRET`），报错绝不回显密钥原文。 |
| `backend/internal/auth/` | `handler.go`（注册、登录、登出、`GET /me` 严格 401、`GET /session` 游客 200 无红字探针）、`jwt.go`（HS256 签发与验签）、`middleware.go`（`RequireAuth` 守卫）。 |
| `backend/internal/handler/` | HTTP 路由处理器层：`import.go`（UCAS 导入）、`import_link.go`（外链抓取入口）、`projects.go`（列表/编辑/默认节点/删除/分叉/一键脱敏）、`visibility.go`（公开/私密切换与机审/二次脱敏门禁）、`public.go`（广场真分页、详情与 IP 去重浏览计数、创作者主页）、`replay.go`（多模型 SSE 并发回放与 ≥2 模型实测认证）、`optimize.go`（提示词压缩与 AI 5 维评分）、`billing.go`（卡密兑换与按页流水分页）、`favorites.go`（收藏翻转与清单）、`extension.go`（浏览器插件适配清单）。 |
| `backend/internal/repo/` | PostgreSQL 数据访问层：`import.go`（单事务写入项目 + `conversation_nodes` + `artifacts`）、`projects.go`（个人项目查询/更新/默认展示节点校验/删除，以及发布事务内将 `artifacts.safety_checked` 置 `TRUE`）、`fork.go`（按整棵树或指定 `from_node_id` 祖先链深度复刻）、`nodes.go`（回放节点与产物持久化）、`public.go`（公开广场真分页/筛选/详情/创作者统计与 `author_id` 输出）、`favorites.go`（收藏翻转、可见性校验与实时计数查询）、`optimize.go`（向 `conversation_nodes.eval_scores` 写入 5 维评分）、`redact.go`（一键脱敏回写节点与产物文本）、`slug.go`（短链接 slug 生成）。 |
| `backend/internal/billing/` | `ledger.go`（`FOR UPDATE` 行锁预扣 `HoldCredits`、按实际槽位结算 `SettleCredits` / `SettleCreditsWithReason`）、`lock.go`（按 `user_id` 的 Redis/内存并发防重入锁，冲突返回 `42901`）、`redeem.go`（卡密一次性核销事务）。 |
| `backend/internal/linkfetch/` | 外链抓取与多平台解析（已按职责拆为 4 个内聚文件）：`linkfetch.go`（入口调度、SSRF 防护、各平台域名规格表 `platformSpecs`、HTTP 抓取与通用回退）、`extractors.go`（通用 HTML / JSON / Hydration 脚本 / `mapping` / `messages` 结构化抽取器）、`workbuddy.go`（WorkBuddy 专属 API/页面解析与对话树重建）、`renderer.go`（非 SSR 页面回退到 `link-renderer` 渲染客户端）。 |
| `backend/internal/llm/` | `registry.go`（模型白名单、费率与平台映射）、`client.go`（OpenAI 兼容 SSE 流式客户端，支持平台密钥与 `X-BYOK-Config` 瞬态转发，内置 Mock 通道）。 |
| `backend/internal/optimizer/` | `compress.go`（上下文去噪与提示词精简）、`judge.go`（AI 5 维评分结构化生成）、`jsonutil.go`（LLM 输出 JSON 容错提取）。 |
| `backend/internal/redactor/` | `patterns.go` + `redactor.go`（API Key/手机号/邮箱/身份证等服务端脱敏扫描）、`moderation.go`（公开前内容安全机审接口与 Mock 实现）。 |
| `backend/internal/ucas/` | `schema.go` + `validate.go`（统一对话归档协议 UCAS v1.0 结构定义与父子拓扑校验）。 |
| `backend/internal/artifact/` | `extractor.go`（从模型回复 Markdown 中自动提取 HTML/SVG/Markdown 等可运行产物）。 |
| `backend/internal/sandbox/` | `token.go`（私有/未审预览沙盒访问令牌 HMAC-SHA256 签发与过期校验）。 |
| `backend/internal/httpx/` | `envelope.go`（统一 JSON 响应信封 `{ code, message, data, request_id }` 与业务错误码常量）。 |
| `backend/migrations/` | `0001_init.sql` 至 `0005_project_source_meta.sql` 顺序 DDL 迁移脚本（均已挂载到 Docker Postgres 初始化目录）。 |

### 2.2 Nuxt 3 前端（`frontend/`）

| 路径 | 职责说明 |
| :--- | :--- |
| `frontend/nuxt.config.ts` | 混合渲染路由规则（公开页 SSR，工作台/管理页 SPA）与运行时配置。 |
| `frontend/app.vue` | 全局暖纸编辑风顶部导航栏（全站唯一 `banner` 地标）、`useAuthModal().fetchMe()` 初始化、全局 `AuthModal`（支持登录后自动续接原操作）与页脚。 |
| `frontend/pages/index.vue` | 发现广场（SSR）：集成 `ExploreFilterSidebar.vue` 响应式筛选栏、顶部搜索/排序、真分页卡片流，与 URL Query 双向同步（含 `syncingFromRoute` 守卫与离散筛选历史入栈）。 |
| `frontend/pages/p/[slug].vue` | 作品详情页（SSR）：编排 `ProjectStage.vue`（舞台/沙盒/375px 模拟/源码下载）、`ProjectTimeline.vue`（对话时间轴/分叉/设为默认展示）与 `ProjectSidebar.vue`（来源/指标/嵌入/5 维评分卡 `ProjectEvalScoresCard.vue`）。 |
| `frontend/pages/studio/[id].vue` | 对比实验室（SPA）：免登录 `/studio/demo` 即时体验与真实项目多模型并发流式对比、上下文剪枝与分叉起点联动、提示词优化抽屉、AI 5 维评分、设为默认展示与战报导出。 |
| `frontend/pages/import.vue` | 导入向导（SPA）：串联 `ImportStepSource.vue`、`ImportStepMeta.vue`、`ImportStepRedaction.vue` 与空白提示词直达实验，前置登录态拦截避免游客 401，本地脱敏预览后一键建私有作品。 |
| `frontend/pages/my.vue` | 我的作品（SPA）：作品管理、公开/私密切换、标签/简介编辑、`40002` 隐私拦截一键脱敏恢复、收藏夹列表与独立加载错误重试。 |
| `frontend/pages/settings.vue` | 积分与密钥（SPA）：卡密兑换 + 引导说明、按页拉取积分流水（`?page=N`）、本地 BYOK 密钥配置与纯前端离线格式校验（不发网络请求，永不入服务端库）。 |
| `frontend/pages/u/[id].vue` | 创作者公开主页（SSR）：展示公开作品数（`public_project_count`）、总浏览（`total_views`）、总被复刻（`total_forks`）与公开作品网格。 |
| `frontend/composables/` | `useAuth.ts`（导出 `useAuthModal()`：`/auth/session` 探针 + `openAuthModal(onSuccess)` 意图续接）、`useByok.ts`（浏览器端 BYOK 读写与 `X-BYOK-Config` 请求头组装）、`useRedactor.ts`（前端导入脱敏引擎）、`useReplayStream.ts`（7 事件 SSE 流式消费与并发槽位状态机）。 |
| `frontend/components/` | `ProjectCard.vue`（广场卡片、创作者 `/u/:id` 链接与无封面剪影）、`ExploreFilterSidebar.vue`（桌面/抽屉共用筛选栏）、`ProjectStage.vue` / `ProjectTimeline.vue` / `ProjectSidebar.vue` / `ProjectEvalScoresCard.vue`（作品详情三段拆解组件）、`SandboxFrame.vue`（无 `allow-same-origin` 隔离 iframe + 桌面/375px 切换）、`CompareGrid.vue`（多模型等高对齐对比卡）、`ContextPruner.vue`（上下文锚定与 Token 估算）、`OptimizeDrawer.vue`（压缩/评分抽屉）、`BattleCardExporter.vue`（战报弹窗，纯 Canvas 绘制在 `utils/battleCardCanvas.ts`）、`AuthModal.vue`（`Escape` 可关闭认证弹窗）、`ImportStepSource.vue` / `ImportStepMeta.vue` / `ImportStepRedaction.vue` / `ImportPlatformPicker.vue` / `ImportExtensionBanner.vue`（导入流程组件）、`SafeMarkdown.vue` + `InlineTokens.vue` + `ReadOnlyArtifactModal.vue`（安全 Markdown 与只读弹窗）。 |
| `frontend/utils/` | `models.ts`（模型图标/名称/单价字典）、`platforms.ts`（AI 平台识别字典）、`ucas.ts`（多格式对话解析到 UCAS）、`qrcode.ts`（零依赖 ISO/IEC 18004 二维码矩阵编码器）、`battleCardCanvas.ts`（3:4 / 16:9 战报 Canvas 2D 纯绘制）、`markdown.ts`（安全 Markdown 解析）、`evalScores.ts`（5 维评分归一化）、`studio.ts`（对比实验辅助）、`demoStudio.ts` / `demoProject.ts` / `exploreFallback.ts` / `importSample.ts`（抽离的演示样例与兜底配置数据）。 |

### 2.3 附属服务与浏览器扩展

- `renderer/`：Node + Playwright 无头渲染微服务（`link-renderer:8095`），仅在普通 HTTP 无法抓到非 SSR 分享页正文时由 `go-api` 内部调用。
- `extension/`：Chrome Manifest V3 伴生采集插件，配合 `GET /api/v1/public/extension/adapters` 热更新平台选择器，一键采集并本地脱敏导入。

---

## 3. Nuxt 3 隐式约定速查（面向 Go / Java 维护者）

如果你习惯在 Go/Java 中显式 `import` 每个依赖，读 `frontend/` 时会发现部分 `.vue` 文件没有写 `import { ref, computed }` 或组件导入——这不是遗漏，而是 Nuxt 3 的构建期自动导入（Auto-import）：
- **Vue 响应式与生命周期**：`ref`、`computed`、`watch`、`onMounted`、`onBeforeUnmount`、`nextTick` 均自动注入。
- **Nuxt 路由与数据获取**：`useRoute`、`useRouter`、`navigateTo`、`useRuntimeConfig`、`useAsyncData`、`useHead`、`useState` 自动注入；SSR 页面必须用 `useAsyncData`（不要裸用 `useFetch` 拼接内部/外部不同 URL，否则水合哈希错配）。
- **自定义 Composable 与组件**：`frontend/composables/*.ts` 导出的函数（如 `useAuthModal`、`useByok`）与 `frontend/components/*.vue` 组件（如 `<ProjectCard>`、`<SandboxFrame>`）均可在模板和脚本中直接使用。
- **SSR 内部 API 地址**：在 Docker 内 Nuxt SSR 服务端直接连 `http://go-api:8080`（不经 Nginx），但仍须带 `/api` 前缀——因为 `go-api` 自身注册的路由就是 `/api/v1/...`。

---

## 4. 六大核心业务链路追踪

### 链路 A：登录鉴权与零 401 游客会话探测
1. 浏览器挂载 `frontend/app.vue` → 调用 `useAuthModal().fetchMe()`（定义于 `frontend/composables/useAuth.ts`）→ 请求 `GET /api/v1/auth/session`。
2. `backend/internal/auth/handler.go` 的 `Session()` 尝试解析 HttpOnly Cookie 中的 JWT：
   - 游客或 Cookie 失效：返回 **HTTP 200** `{ authenticated: false, user: null }`（并清理失效 Cookie，杜绝游客浏览时的红色 401 网络噪音）。
   - 已登录用户：查库返回最新 `credit_balance` 与用户信息。
3. 严苛鉴权接口 `GET /api/v1/auth/me` 与所有写接口仍被 `auth.RequireAuth` 包裹，未登录严格返回 HTTP `401`。
4. 游客在任意页触发受限动作（如收藏、分叉、保存、空白创建）时，前端优先检查登录态并直接调用 `openAuthModal({ onSuccess })`，认证成功后自动续接原动作且完整保留已填草稿（不发无效的 401 请求）。

### 链路 B：对话导入、外链抓取、双端脱敏与 `40002` 一键恢复
1. 用户在 `pages/import.vue` 选择上传文件 / 粘贴文本 / 分享链接 / **从空白提示词开始**。
2. 若输入分享链接（含复制整段带标题文案），前端调用 `POST /api/v1/import/fetch-link` → `handler/import_link.go` → `linkfetch/linkfetch.go`（先做 SSRF IP/域名安全校验，再按 `platformSpecs` 与通用抽取器 `extractors.go` / `workbuddy.go` 解析，非 SSR 页回退 `renderer.go` 调用 `link-renderer`）。
3. 前端 `useRedactor.ts` 在本地高亮可疑密钥/隐私并支持一键脱敏；确认后调用 `POST /api/v1/import/ucas`（`handler/import.go` 校验 UCAS v1.0 结构，经 `repo/import.go` 单事务写入 `projects`、`conversation_nodes`、`artifacts`，默认 `visibility = 'private'`）。
4. 用户切换公开（`PATCH /api/v1/projects/{id}/visibility`）时，`handler/visibility.go` 执行服务端二次 PII/密钥扫描与内容机审：
   - 若命中高危密钥返回 `40002`，前端在 `/my` 与 `/p/[slug]` 提供一键触发 `POST /api/v1/projects/{id}/redact`（`repo/redact.go` 脱敏回写节点与产物文本）后重新提交公开；
   - 审核通过后，`repo/projects.go` 的 `UpdateProjectVisibility` 在同一数据库事务内将 `visibility = 'public'`、`audit_status = 'approved'` 及关联 `artifacts.safety_checked = TRUE` 原子落库。

### 链路 C：广场发现、作品详情、隔离沙盒与源码下载
1. 发现页 `pages/index.vue` 通过 `useAsyncData` 请求 `GET /api/v1/public/explore`（`handler/public.go` → `repo/public.go` 真实 SQL `LIMIT/OFFSET` 分页、全库分类统计与 `author_id` 透出），并与 URL Query 双向同步。
2. 详情页 `pages/p/[slug].vue` 请求 `GET /api/v1/public/projects/{slug}`：
   - `handler/public.go` 使用 5 分钟 IP 窗口去重（内存软清 + 8192 硬上限、IP 截断 64B）对已公开作品原子递增 `view_count`。
   - 对 HTML/SVG 产物：`public + approved + safety_checked` 直接返回独立沙盒域无票据直链，私有/未审预览由 `sandbox/token.go` 签发 1 小时 HMAC 票据；前端优先选中 `default_artifact_id`（对应作者设定的 `default_node_id`），无指定时回退到最后一版产物。
3. `SandboxFrame.vue` 将远程 `sandbox_url`（或演示 `srcdoc` 的 null-origin 沙盒）渲染在 `<iframe sandbox="allow-scripts allow-forms allow-popups">` 中（**绝不加 `allow-same-origin`**）。
4. 点击「下载源码」在浏览器侧通过纯 UTF-8 Blob（`.html` / `.svg` / `.md`）导出并立即回收 ObjectURL。

### 链路 D：按节点分叉、多模型 SSE 并发回放、原子计费与并发锁
1. 详情页点击「Fork 并对比」或任意节点「从此轮分叉」→ `POST /api/v1/projects/{id}/fork`（可选 `{ from_node_id }`）→ `handler/projects.go` → `repo/fork.go` 单事务复制目标祖先链及关联产物，返回新项目 ID 并跳转 `/studio/{newId}`。
2. 在 `/studio/[id]` 选择模型、上下文锚点与本轮提示词后发起 `POST /api/v1/projects/{id}/replay/stream`（`handler/replay.go`）：
   - **步骤 1**：`billing/lock.go` 按 `user_id` 申请分布式互斥锁（同一用户并发回放返回 `42901`）。
   - **步骤 2**：若走平台积分，`billing/ledger.go` 在 PG 事务内对 `users` 行执行 `SELECT credit_balance ... FOR UPDATE` 预扣 `HoldCredits`（每平台槽位 2 积分，余额不足返回 `40201`）；若走 BYOK，则从 `X-BYOK-Config` 瞬态透传，跳过计费且绝不记录日志。
   - **步骤 3**：并发向最多 3 个上游模型发起流式请求，通过有缓冲 Channel 扇入主 goroutine 顺序推送 7 类 SSE 事件（`run_start` / `reasoning_delta` / `content_delta` / `artifact_extracted` / `run_metrics` / `run_error` / `all_done`）并实时 `Flush`。
   - **步骤 4**：全部结束后调用 `SettleCredits` 按实际完成槽位数结算（每成功槽位 2 积分，失败全额退回），调用 `repo/nodes.go` 落库新节点与产物；当单次并发回放成功 ≥ 2 个不同模型时，`handler/replay.go` 调用 `MarkProjectVerified` 自动置 `is_verified = TRUE`。

### 链路 E：提示词压缩与 AI 5 维评分
1. `/studio/[id]` 触发 `POST /api/v1/projects/{id}/optimize/compress` 或 `POST /api/v1/projects/{id}/optimize/judge`（`handler/optimize.go`）。
2. 经过 `RunLocker` 与计费闭环（`HoldCredits` 预扣 2 积分，`SettleCreditsWithReason` 成功扣 1 / 失败退回 2），调用 `optimizer/compress.go` 或 `optimizer/judge.go`。
3. 5 维评分结果经 `repo/optimize.go` 持久化到对应回复节点的 `conversation_nodes.eval_scores` JSONB 列，在详情页侧栏由 `ProjectEvalScoresCard.vue` 汇总展示。

### 链路 F：收藏、个人设置、积分流水与 BYOK 边界
1. 收藏状态读接口 `GET /api/v1/projects/{id}/favorite` 为可选鉴权（校验公开或 owner 后返回 200，防止私有 UUID 探测），翻转 `POST /api/v1/projects/{id}/favorite` 与清单 `GET /api/v1/favorites` 需登录。
2. `/settings` 展示 `GET /api/v1/billing/ledger?page=N`（固定每页 20 条）分页流水、卡密兑换（`POST /api/v1/billing/redeem`）及前端 `useByok.ts` 本地密钥配置与纯前端格式校验（零网络请求）。

---

## 5. 数据库 Schema 与核心事务不变量

| 迁移文件 | 变更内容 |
| :--- | :--- |
| `0001_init.sql` | 核心表：`users`（含 `credit_balance`）、`projects`（含 `visibility` / `audit_status` / `default_node_id`）、`conversation_nodes`（含 `eval_scores`）、`artifacts`（含 `safety_checked`）、`credit_ledger`、`redeem_codes` 及基础索引。 |
| `0002_auth_password.sql` | 为 `users` 增加 `password_hash` 支持邮箱密码认证。 |
| `0003_project_tags.sql` | 为 `projects` 增加 `tags TEXT[]` + GIN 索引，支撑热门标签筛选与编辑。 |
| `0004_favorites.sql` | 新增 `project_favorites` 关联表（收藏数由 `repo/favorites.go` 实时 `SELECT COUNT(*)` 聚合）。 |
| `0005_project_source_meta.sql` | 为 `projects` 增加 `source_platform` 与 `source_url`，记录导入来源元数据。 |

**四条不可打破的数据不变量**：
1. **积分防超卖**：`users.credit_balance` 仅允许通过 `billing/ledger.go` 的事务内 `SELECT ... FOR UPDATE` 变更，且每笔变更必写一条 `credit_ledger` 流水记录。
2. **默认展示节点归属**：`PATCH /api/v1/projects/{id}` 修改 `default_node_id` 时，必须在事务内校验目标节点属于当前 `project_id`，禁止跨项目引用。
3. **沙盒安全门槛**：`go-sandbox` 仅渲染 `safety_checked = TRUE` 的公开产物或带有效签名票据的产物；前端 `SandboxFrame.vue` 严禁 `allow-same-origin`。
4. **隐私与 XSS 红线**：公开接口严禁返回作者邮箱与未公开草稿；前端全仓禁止 `v-html` 与 `innerHTML`，Markdown 一律经 `SafeMarkdown.vue` 纯文本 AST 渲染。

---

## 6. 常见修改定位速查表（Cookbook）

| 你想改什么？ | 直接看这里 |
| :--- | :--- |
| 新增一个支持的国产/海外大模型（图标、名称、单价） | 后端：`backend/internal/llm/registry.go`<br>前端：`frontend/utils/models.ts` |
| 新增一个 AI 聊天平台的导出格式或分享链接解析 | 前端解析：`frontend/utils/platforms.ts` + `frontend/utils/ucas.ts`<br>后端抓链：`backend/internal/linkfetch/linkfetch.go`（`platformSpecs`）+ `extractors.go` |
| 调整多模型回放计费单价、并发锁超时或预扣逻辑 | `backend/internal/billing/ledger.go`、`lock.go`、`handler/replay.go` |
| 修改公开审核拦截规则或隐私脱敏正则 | 后端：`backend/internal/redactor/patterns.go` + `moderation.go` + `handler/visibility.go`<br>前端：`frontend/composables/useRedactor.ts` |
| 调整发现广场的筛选维度、卡片样式或分页条数 | 前端：`frontend/pages/index.vue` + `components/ExploreFilterSidebar.vue` + `components/ProjectCard.vue` + `utils/exploreFallback.ts`<br>后端：`backend/internal/handler/public.go` + `repo/public.go` |
| 修改分享战报海报样式或二维码内容 | `frontend/components/BattleCardExporter.vue` + `frontend/utils/battleCardCanvas.ts` + `frontend/utils/qrcode.ts` |
| 修改免登录 `/studio/demo` 演示数据或默认体验提示词 | `frontend/utils/demoStudio.ts` + `frontend/utils/demoProject.ts` |
| 检查 PM 体验评分标准与发布硬门槛 | `docs/pm/UX_PM_RUBRIC.md` |
