# ForkCraft（复刻工坊）

> **AI 对话过程复现、多模型并发对比与交互式作品展示平台**（类 itch.io + Git Branch for AI Prompts）

ForkCraft（复刻工坊）帮助创作者与开发者将多轮 AI 对话一键导入、自动脱敏，生成可在线安全运行的交互式作品展示页（支持真 SSR 与 SEO/OG 卡片），并在任意历史节点 **Fork 分叉**、裁剪冗余上下文、并发调用多个大模型同屏对比效果与成本，最终一键压缩为 One-Shot 提示词并导出战报长图。

---

## 目录结构

```text
forkcraft/
├── backend/                     # Go 主 API、独立安全沙盒服务与数据库迁移
│   ├── cmd/
│   │   ├── api/main.go          # 主 API（:8080，REST + 多模型并发 SSE + 鉴权 + 计费）
│   │   └── sandbox/main.go      # 独立沙盒域服务（:8090，强 CSP + connect-src 'none'）
│   ├── internal/                # 业务逻辑（handler / llm / optimizer / redactor / billing / repo）
│   ├── migrations/              # PostgreSQL SQL 迁移文件（0001_init.sql）
│   ├── Dockerfile.api
│   ├── Dockerfile.sandbox
│   └── go.mod
├── frontend/                    # Nuxt 3（Vue 3 <script setup> + Tailwind CSS）混合渲染前端
│   ├── pages/
│   │   ├── index.vue            # 精选广场首页（ssr: true）
│   │   ├── p/[slug].vue         # 作品展示页与过程时间轴（ssr: true + OG Meta）
│   │   ├── studio/[id].vue      # 分叉并发对比工作台（ssr: false 纯 SPA）
│   │   ├── import.vue           # 多源导入与脱敏预览（ssr: false 纯 SPA）
│   │   └── settings.vue         # BYOK 本地配置与卡密核销（ssr: false 纯 SPA）
│   ├── assets/css/main.css
│   ├── app.vue
│   ├── nuxt.config.ts           # routeRules 混合渲染与 runtimeConfig
│   ├── package.json
│   └── Dockerfile
├── deploy/                      # 单机全栈编排与 Nginx 网关配置
│   ├── docker-compose.yml       # 6 容器：nginx / frontend / go-api / go-sandbox / postgres / redis
│   ├── nginx/default.conf       # 主站分流（/api/ 直连 go-api 关闭缓冲）+ 独立沙盒域
│   └── .env.example
├── extension/                   # （P3 规划）Chrome MV3 一键采集插件
├── docs/                        # 核心设计、商业与 AI 实施契约文档
├── AGENTS.md                    # AI 编码协作总则与系统硬铁律
└── README.md
```

---

## 本地一键启动

前提：已安装 Docker 与 Docker Compose。

```bash
# 1. 复制环境变量模板并按需修改
cp deploy/.env.example deploy/.env

# 2. 启动全栈 6 个容器（Nginx + Nuxt 3 + Go API + Go Sandbox + PostgreSQL 16 + Redis 7）
docker compose -f deploy/docker-compose.yml up -d --build

# 3. 检查服务状态与健康检查
docker compose -f deploy/docker-compose.yml ps
curl -s http://localhost/api/v1/health
```

常用访问入口（默认本地配置）：
- 主站首页（SSR）：`http://localhost/`
- 健康检查（直连 Go API）：`http://localhost/api/v1/health`
- 分叉工作台（纯 SPA）：`http://localhost/studio/demo`
- 独立沙盒服务：`http://sandbox.localhost/health`（或在 `/etc/hosts` 将 `sandbox.localhost` 指向 `127.0.0.1`）

---

## 文档索引

- [AGENTS.md](AGENTS.md) — AI 编码协作入口：RFC-2119 硬铁律与 LLM 上下文切片表
- [docs/ai_implementation_spec.md](docs/ai_implementation_spec.md) — AI 编码驱动级技术落实规范书（UCAS v1.0、REST/SSE 契约、`SPEC-01`~`SPEC-08`）
- [docs/mvp_prd_and_8week_plan.md](docs/mvp_prd_and_8week_plan.md) — MVP 详细技术 PRD、8 周单人排期表与 Go/Kill 决策红线
- [docs/investment_due_diligence_and_bp.md](docs/investment_due_diligence_and_bp.md) — 投资尽调分析与商业计划书（BP）
- `docs/p0_validation/` — P0 零代码需求测水素材目录（发帖文案、对比战报模板、种子问卷清单）

---

## P0–P4 路线图概览

| 阶段 | 时间周期 | 核心目标与关键产出 |
| :--- | :--- | :--- |
| **P0** | 第 0–1 周 | 双域名（主站 + 沙盒）ICP 备案启动 + 零代码需求测水（3 组硬核对比战报，收集 ≥ 30 名种子用户） |
| **P1** | 第 1 周封板 | 冻结 UCAS v1.0 协议、6 大网页端抓取配置规范、脱敏正则测试集与两套核心元提示词（One-Shot 压缩 / 5 维裁判） |
| **P2** | 第 1–4 周 | 落地 `Go + PG + Redis + Nuxt 3` 核心引擎：全栈骨架（`SPEC-01`）、导入脱敏（`SPEC-02`）、安全沙盒与 SSR 展示页（`SPEC-03`）、多模型并发 SSE 网关与并排工作台（`SPEC-04`/`05`）、压缩优化引擎（`SPEC-06`） |
| **P3** | 第 5–6 周 | 开源 Chrome MV3 采集插件、3:4/16:9 战报长图导出（`SPEC-08`）、`FOR UPDATE` 行锁积分账本与卡密核销、阿里云内容机审（`SPEC-07`） |
| **P4** | 第 7–8 周 | 200 人邀请码封闭内测，对照 Go/Kill 红线（核心激活率、裂变率、≥ 20 位陌生人真实付费、7 日留存）决策是否转正公测与接入直连支付 |
