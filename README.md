# ForkCraft（复刻工坊）

> **AI 对话过程复现、多模型并发对比与交互式作品展示平台**（在线作品展示与 Git 式对话分叉对比平台）

ForkCraft（复刻工坊）帮助创作者与开发者将多轮 AI 对话一键导入、自动脱敏，生成可在线安全运行的交互式作品展示页（支持真 SSR 与 SEO/OG 卡片），并在任意历史节点 **Fork 分叉**、裁剪冗余上下文、并发调用多个大模型同屏对比效果与成本，最终一键压缩为 One-Shot 提示词并导出战报长图。

---

## 当前已落地能力

- **MVP 8 张 SPEC 卡全部完成并闭环**（Issues `#1`–`#8` 均已关闭）
- **账号与作品管理**：注册/登录、`/api/v1/auth/me` 会话保活、`/api/v1/auth/logout` 安全登出、顶栏账号下拉菜单、`/my`「我的作品」筛选/编辑（标题+标签）/切换可见性/删除
- **发现广场与真 SQL 检索**：`GET /api/v1/public/explore` 支持数据库层真分页（`LIMIT/OFFSET` + `COUNT(*)`）、全库分类聚合计数（`category_counts`）、真实标签筛选（`?tag=` + GIN 索引）、按 `>=70%` / `30%~70%` / `<30%` 屏幕宽度比例自动切换的三段式侧边栏（含宽屏手动收起与窄屏竖排贴边拉手）
- **作品详情与安全隔离**：居中白纸舞台、独立 Go 沙箱域（强 CSP + `connect-src 'none'`）与无 `allow-same-origin` 隔离 `srcdoc` 演示兜底、全屏预览、`System Prompt` 与分支标签清晰标识、父子链拓扑排序、`主实测模型` 汇总总费用、默认最新展示保护
- **只读富文本查看器**：时间轴中检测到 HTML 或 Markdown 自动缩略为大标识卡片，点击弹出 **CodeMirror 6（HTML 只读）** 与 **`md-editor-v3`（Markdown 阅读模式）** 弹窗
- **多模型图标与对比实验室**：11 家国内 + OpenAI / Claude / BYOK 本地 SVG 官方/专属图标、3 列等宽对比网格、上下文锚定三档切换（承接全文 / 仅保留最近 2 轮 / 从零重放）、实时 Token 预览、BYOK 零存储代理与真实余额修复、One-Shot 提示词压缩与 5 维自动打分、3:4/16:9 战报卡片导出
- **计费、合规与采集扩展**：`FOR UPDATE` 原子积分账本、16 位卡密核销、Fail-Closed 内容机审、公开前 `40002` 高危密钥硬阻断、Chrome MV3 一键采集插件（`extension/`）

---

## 目录结构

```text
forkcraft/
├── backend/                     # Go 主 API、独立安全沙盒服务与数据库迁移
│   ├── cmd/
│   │   ├── api/main.go          # 主 API（:8080，REST + 多模型并发 SSE + 鉴权 + 计费）
│   │   ├── sandbox/main.go      # 独立沙盒域服务（:8090，强 CSP + connect-src 'none'）
│   │   └── genkeys/main.go      # 16 位测试/充值卡密批量生成工具
│   ├── internal/                # auth / handler / linkfetch / llm / optimizer / redactor / billing / repo / ucas / sandbox
│   ├── migrations/              # PostgreSQL 迁移（0001_init ~ 0005_project_source_meta.sql）
│   ├── Dockerfile.api
│   ├── Dockerfile.sandbox
│   └── go.mod
├── frontend/                    # Nuxt 3（Vue 3 <script setup> + Tailwind CSS）混合渲染前端
│   ├── pages/
│   │   ├── index.vue            # 精选广场首页（ssr: true，三段比例侧栏 + 真分页 + 标签筛选）
│   │   ├── p/[slug].vue         # 作品展示页与过程时间轴（ssr: true + OG Meta + 沙盒 + 源码下载 + 5 维评分）
│   │   ├── u/[id].vue           # 创作者公开主页（ssr: true，公开作品/浏览/被复刻汇总）
│   │   ├── my.vue               # 我的作品与收藏管理（筛选 / 编辑 / 一键脱敏恢复 / 可见性 / 删除）
│   │   ├── studio/[id].vue      # 分叉并发对比工作台（ssr: false 纯 SPA，含免登录 /studio/demo）
│   │   ├── import.vue           # 多源导入、外链抓取、空白提示词直达与脱敏预览（ssr: false 纯 SPA）
│   │   └── settings.vue         # BYOK 本地配置与离线校验、卡密核销与分页积分流水（ssr: false 纯 SPA）
│   ├── components/              # ProjectCard / ExploreFilterSidebar / ProjectStage / ProjectTimeline / ProjectSidebar / ProjectEvalScoresCard / SandboxFrame / SafeMarkdown / CompareGrid / ContextPruner / OptimizeDrawer / BattleCardExporter / AuthModal / Import*
│   ├── composables/             # useAuth / useByok / useRedactor / useReplayStream
│   ├── utils/                   # ucas / markdown / models / platforms / evalScores / studio / qrcode / battleCardCanvas / demo* / exploreFallback / importSample
│   ├── public/icons/models/     # 14 枚本地模型 SVG 图标
│   ├── assets/css/main.css
│   ├── app.vue
│   ├── nuxt.config.ts
│   ├── package.json
│   └── Dockerfile
├── renderer/                    # Playwright 无头渲染微服务（:8095，供非 SSR 分享页回退解析）
├── deploy/                      # 单机全栈编排与 Nginx 网关配置
│   ├── docker-compose.yml       # 7 容器：nginx / frontend / go-api / go-sandbox / link-renderer / postgres / redis
│   ├── nginx/default.conf       # 主站分流（/api/ 直连 go-api 关闭缓冲，21MB 上限）+ 独立沙盒域
│   └── .env.example
├── extension/                   # Chrome MV3 一键采集插件（最小权限）
├── docs/                        # 核心设计、商业、调研与评测报告
├── AGENTS.md                    # AI 编码协作总则与系统硬铁律
└── README.md
```

---

## 本地一键启动

前提：已安装 Docker 与 Docker Compose。

```bash
# 1. 复制环境变量模板并按需修改
cp deploy/.env.example deploy/.env

# 2. 启动全栈 7 个容器（Nginx + Nuxt 3 + Go API + Go Sandbox + Link Renderer + PostgreSQL 16 + Redis 7）
docker compose -f deploy/docker-compose.yml up -d --build

# 3. 检查服务状态与健康检查
docker compose -f deploy/docker-compose.yml ps
curl -s http://localhost/api/v1/health
```

常用访问入口（默认本地配置）：
- 主站首页（SSR）：`http://localhost/`
- 我的作品：`http://localhost/my`
- 上传作品：`http://localhost/import`
- 账号与密钥：`http://localhost/settings`
- 分叉工作台（纯 SPA）：`http://localhost/studio/demo`
- 示例作品：`http://localhost/p/solar-system-3d`
- 健康检查（直连 Go API）：`http://localhost/api/v1/health`
- 独立沙盒服务：`http://sandbox.localhost/health`

---

## 文档索引

- **[docs/CODE_WALKTHROUGH.md](docs/CODE_WALKTHROUGH.md)** — **人工维护者全景架构与代码阅读导览**（7 容器拓扑、Nuxt 3 隐式约定、6 大链路追踪、数据库不变量与 Cookbook 速查表）
- **[docs/pm/UX_PM_RUBRIC.md](docs/pm/UX_PM_RUBRIC.md)** — PM 与体验官级量化评核标准（硬门槛 + 9 层交互 + CXO 五维 + CRISP + 代码可读性达标线）
- [AGENTS.md](AGENTS.md) — AI 编码协作入口：RFC-2119 硬铁律与 LLM 上下文切片表
- [docs/ai_implementation_spec.md](docs/ai_implementation_spec.md) — AI 编码驱动级技术落实规范书（UCAS v1.0、REST/SSE 契约、`SPEC-01`~`SPEC-08`）
- [docs/mvp_prd_and_8week_plan.md](docs/mvp_prd_and_8week_plan.md) — MVP 详细技术 PRD、8 周单人排期表与 Go/Kill 决策红线
- [docs/investment_due_diligence_and_bp.md](docs/investment_due_diligence_and_bp.md) — 投资尽调分析与商业计划书（BP）
- [docs/competitor_feature_benchmark_and_gaps.md](docs/competitor_feature_benchmark_and_gaps.md) — 同类平台功能对标、递归 UI/UX 要求与 5 分钟微任务拆解
- [docs/creator_platform_1to1_blueprint_and_review.md](docs/creator_platform_1to1_blueprint_and_review.md) — 标杆独立创作者平台 1:1 映射蓝图、16 项微任务拆解（`B-01`~`B-16`）与自审报告
- [docs/e2e_seed_and_review_report.md](docs/e2e_seed_and_review_report.md) — 12 个真实测试账号、15 个真实项目灌入与 Qoder CLI 代理模型执行评审报告
- [docs/ui_ux/](docs/ui_ux/) — 浅色创作者风格设计规范与可点击交互原型

---

## 研发路线图与进度

| 阶段 | 状态 | 核心目标与关键产出 |
| :--- | :--- | :--- |
| **P0–P1** | ✅ 已完成 | 尽调 BP、PRD v2.0、UCAS v1.0 协议、UI 设计规范与原型 |
| **MVP (`SPEC-01`~`08`)** | ✅ 全部完成 | 全栈 6 容器、导入脱敏、安全沙盒、并发 SSE 对比、压缩/5 维评分、积分账本与卡密、机审、MV3 插件与战报导出（Issues `#1`–`#8` 已关闭） |
| **体验打磨 Round 1** | ✅ 已完成 | `/auth/me` & `/auth/logout`、`/my` 管理与标签、真 SQL 分页与全库分类计数、三段比例侧栏、HTML/MD 只读弹窗、14 枚模型图标、全站巡检修复 |
| **Phase 2 & 3（体验与 PM 闭环）** | ✅ 已完成 | 首页防抖搜索与 URL 双向同步、创作者主页 `/u/[id]`、收藏与登录续接、按节点分叉与默认展示切换、零 401 会话探针、真实可扫二维码战报、源码下载、空白提示词实验、一键脱敏恢复、全栈模块化拆分与结构化中文注释 |
