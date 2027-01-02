# AGENTS.md — ForkCraft AI 编码协作总则

本文件是面向所有 AI 编码代理（LLM Agents）与人类开发者的仓库级硬约束入口。人工维护者全景代码导览见 [docs/CODE_WALKTHROUGH.md](docs/CODE_WALKTHROUGH.md)，PM 与体验评核标准见 [docs/pm/UX_PM_RUBRIC.md](docs/pm/UX_PM_RUBRIC.md)，完整契约见 [docs/ai_implementation_spec.md](docs/ai_implementation_spec.md)（特别是第 0 章与第 1–5 章），架构与排期背景见 [docs/mvp_prd_and_8week_plan.md](docs/mvp_prd_and_8week_plan.md)。

---

## 1. 全局不可违背红线（RFC-2119 `MUST` / `MUST NOT`）

### 架构边界铁律
1. **职责严禁越界**：`frontend/`（Nuxt 3）**MUST NOT** 包含任何数据库连接、积分扣减、大模型 API Key 存储或上游 LLM 直连逻辑；所有核心业务逻辑 **MUST** 位于 `backend/`（Go）。
2. **SSE 流直通 Go**：Nginx **MUST** 将 `/api/*` 直接反向代理至 `go-api:8080` 并显式关闭缓冲（`proxy_http_version 1.1; proxy_set_header Connection ''; proxy_buffering off; proxy_cache off; proxy_read_timeout 300s;`），**MUST NOT** 让流式 SSE 请求经过 Nuxt 3 Node/Nitro 进程。
3. **混合渲染强制隔离**：Nuxt 3 **MUST** 通过 `routeRules` 对公开流量页（`/`, `/explore/**`, `/p/**`）启用 `ssr: true`，对交互工作台（`/studio/**`, `/import/**`, `/settings/**`）启用 `ssr: false`；工作台组件 **MUST NOT** 编写依赖 SSR 环境的逻辑。

### 安全与隐私铁律
4. **BYOK 零存储零日志**：用户通过 BYOK 传入的 API Key **MUST** 仅保存在前端浏览器 `localStorage` 中，通过请求头（如 `X-BYOK-Config` / `X-BYOK-Api-Key`）瞬态发送给 Go 后端；Go 后端 **MUST NOT** 将其写入数据库、Redis、磁盘文件或任何级别的日志（含错误堆栈与 HTTP Access Log）。
5. **沙盒物理域名隔离**：用户生成或上传的 HTML/JS 产物 **MUST** 通过独立沙盒服务（`backend/cmd/sandbox`，绑定与主站完全不同的根域名）渲染；主站嵌入 iframe 时 **MUST** 设置 `sandbox="allow-scripts allow-forms allow-popups"`，**MUST NOT** 同时包含 `allow-same-origin`！
6. **沙盒阻断外联**：`cmd/sandbox` 输出的 HTML 响应头 **MUST** 强制携带 `X-Content-Type-Options: nosniff`、`Referrer-Policy: no-referrer` 及 `Content-Security-Policy`（明确包含 `default-src 'none'`、`connect-src 'none'`、`form-action 'none'`），阻止恶意脚本向外盗传数据。
7. **默认私有原则**：任何新导入或新建的 Project，其 `visibility` 初始值 **MUST** 为 `'private'`；切换为 `'public'` 前 **MUST** 通过 Go 服务端二次 PII 扫描及阿里云内容安全机审。

### 资金与并发铁律
8. **积分绝对原子性**：所有涉及 `users.credit_balance` 变动的写入，**MUST** 在 PostgreSQL 事务内使用 `SELECT credit_balance FROM users WHERE id = $1 FOR UPDATE` 锁定行，严禁在内存中“先读后写”；积分字段 **MUST** 使用整数（`100 积分 = ¥1.00`），**MUST NOT** 使用浮点数计算余额。
9. **单路失败不传染 & 断连即停**：多模型并发回放时，某一个模型超时或报错 **MUST NOT** 中断其他正在流式输出的模型；当客户端断开连接或触发取消时，Go **MUST** 通过 `context.Cancel` 在 200ms 内中止所有仍在运行的上游 HTTP 请求，避免 Token 持续空烧。

---

## 2. 不同梯队 LLM 上下文切片指南（Context Slicing Guide）

为避免上下文过载或注意力稀释，派发编码任务时按任务精确投喂 `docs/ai_implementation_spec.md` 的最小章节集：

| 任务目标 | 推荐投喂章节（精确最小集） | 适用模型级别 |
| :--- | :--- | :--- |
| **搭建基础设施 / Nginx / Docker** | 第 0 章 + `SPEC-01` | 轻量/中型模型即可胜任 |
| **写 Go UCAS 解析、SQL 与脱敏** | 第 0 章 + 第 1 章 + 第 3.1 节 + 第 4.1 节 + `SPEC-02` | 轻量/中型模型即可胜任 |
| **写 Go 多模型并发 SSE 网关与计费** | 第 0 章 + 第 2.3 节 + 第 3.2/3.3 节 + `SPEC-04` / `SPEC-07` | 建议中高级/推理模型 |
| **写 Go 安全沙盒 + Nuxt 3 SSR 展示页** | 第 0 章 + 第 2.2 节 + 第 3.4 节 + `SPEC-03` | 中型编码模型即可胜任 |
| **写 Nuxt 3 并排对比工作台（SPA）** | 第 0 章 + 第 1 章 + 第 2.3 节 + `SPEC-05` | 中高级编码模型 |
| **写提示词压缩与裁判优化引擎** | 第 0 章 + 第 4.2 节 + `SPEC-06` | 建议高级/推理模型 |
| **写 Chrome 插件与战报长图** | 第 0 章 + 第 1 章 + `SPEC-08` | 轻量/中型模型即可胜任 |
| **全局代码审查（Architecture Review）** | 完整 `docs/mvp_prd_and_8week_plan.md` + `docs/ai_implementation_spec.md` 全文 | 旗舰推理模型 |

---

## 3. 工程关键约定速查

- **数据契约**：三端（Chrome 插件 / Nuxt 3 / Go）统一使用 `UCAS v1.0`，JSON 字段统一 `snake_case`。
- **统一响应信封**：所有非流式 REST 接口返回 `{"code":0,"message":"ok","request_id":"...","data":{...}}`。
- **SSE 并发写安全**：严禁在子 goroutine 中直接写 `http.ResponseWriter`；必须使用“N Worker → 缓冲 Channel → 主 goroutine 顺序写帧并 Flush”扇入模式。
- **积分退款兜底**：流式结算的退款事务必须在 `defer` 块中使用 `context.Background()`（附 5s 超时），防止客户端断连导致退款失败。
- **验收驱动**：每张 `SPEC-01` ~ `SPEC-08` 以其末尾 **Acceptance Criteria** 全部通过为完成标准。
