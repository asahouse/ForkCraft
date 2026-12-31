# ForkCraft — AI 编码驱动级技术落实规范书（AI-Executable Engineering Spec v1.0）

> [!IMPORTANT]
> **本文档定位（Read This First — For Humans & All-Tier LLMs）**：
> 本文档是 [mvp_prd_and_8week_plan.md](file:///C:/Users/Benjamin/.gemini/antigravity/brain/5ebe8c7f-1506-4184-b9d6-057507d54013/mvp_prd_and_8week_plan.md) 的**机器可执行技术落地契约**。
> 任何参与本项目编码的 LLM Agent 或人类开发者，**必须严格遵守第 0 章的系统铁律与第 1–4 章的精确接口契约**，不得擅自更改字段命名、破坏前后端边界或放宽安全隔离策略。

---

## 0. LLM 协作总则与系统级铁律（System Invariants）

### 0.1 全局不可违背红线（RFC-2119 `MUST` / `MUST NOT`）

#### 架构边界铁律
1. **职责严禁越界**：`frontend/`（Nuxt 3）**MUST NOT** 包含任何数据库连接、积分扣减、大模型 API Key 存储或上游 LLM 直连逻辑；所有业务逻辑 **MUST** 位于 `backend/`（Go）。
2. **SSE 流直通 Go**：Nginx **MUST** 将 `/api/*` 直接反向代理至 `go-api:8080` 并显式关闭缓冲（`proxy_buffering off; proxy_cache off;`），**MUST NOT** 让流式 SSE 请求经过 Nuxt 3 Node/Nitro 进程。
3. **混合渲染强制隔离**：Nuxt 3 **MUST** 通过 `routeRules` 对公开流量页（`/`, `/explore/**`, `/p/**`）启用 `ssr: true`，对交互工作台（`/studio/**`, `/import/**`, `/settings/**`）启用 `ssr: false`；工作台组件 **MUST NOT** 编写依赖 SSR 环境的逻辑。

#### 安全与隐私铁律
4. **BYOK 零存储零日志**：用户通过 BYOK 传入的 API Key **MUST** 仅保存在前端 `localStorage` 中，通过请求头瞬态发送给 Go 后端；Go 后端 **MUST NOT** 将 `X-BYOK-Api-Key` 写入数据库、Redis、磁盘文件或任何级别的日志（含错误堆栈与 HTTP Access Log）。
5. **沙盒物理域名隔离**：用户生成或上传的 HTML/JS 产物 **MUST** 通过独立沙盒服务（`cmd/sandbox`，绑定与主站完全不同的根域名）渲染；主站嵌入 iframe 时 **MUST** 设置 `sandbox="allow-scripts allow-forms allow-popups"`，**MUST NOT** 同时包含 `allow-same-origin`！
6. **沙盒阻断外联**：`cmd/sandbox` 输出的 HTML 响应头 **MUST** 强制携带 `Content-Security-Policy` 且明确包含 `connect-src 'none'`，阻止恶意脚本向外盗传数据。
7. **默认私有原则**：任何新导入或新建的 Project，其 `visibility` 初始值 **MUST** 为 `'private'`；切换为 `'public'` 前 **MUST** 通过 Go 服务端二次 PII 扫描及阿里云内容安全机审。

#### 资金与并发铁律
8. **积分绝对原子性**：所有涉及 `users.credit_balance` 变动的写入，**MUST** 在 PostgreSQL 事务内使用 `SELECT credit_balance FROM users WHERE id = $1 FOR UPDATE` 锁定行，严禁在内存中“先读后写”，且积分字段 **MUST** 使用整数（`100 积分 = ¥1.00`），**MUST NOT** 使用浮点数计算余额。
9. **单路失败不传染 & 断连即停**：多模型并发回放时，某一个模型超时或报错 **MUST NOT** 中断其他正在流式输出的模型；当客户端断开连接或触发取消时，Go **MUST** 通过 `context.Cancel` 在 200ms 内中止所有仍在运行的上游 HTTP 请求，避免 Token 持续空烧。

---

### 0.2 不同梯队 LLM 上下文喂入指南（Context Slicing Guide）

为防止小/中型模型上下文过载或注意力稀释，按任务按需投喂本文档章节：

| 任务目标 | 推荐投喂章节（精确最小集） | 适用模型级别 |
| :--- | :--- | :--- |
| **搭建基础设施 / Nginx / Docker** | 第 0 章 + `SPEC-01` | 轻量/中型模型即可胜任 |
| **写 Go UCAS 解析、SQL 与脱敏** | 第 0 章 + 第 1 章 + 第 3.1 节 + 第 4.1 节 + `SPEC-02` | 轻量/中型模型即可胜任 |
| **写 Go 多模型并发 SSE 网关与计费** | 第 0 章 + 第 2.3 节 + 第 3.2/3.3 节 + `SPEC-04` / `SPEC-07` | 建议中高级/推理模型 |
| **写 Go 安全沙盒 + Nuxt 3 SSR 展示页** | 第 0 章 + 第 2.2 节 + 第 3.4 节 + `SPEC-03` | 中型编码模型即可胜任 |
| **写 Nuxt 3 并排对比工作台（SPA）** | 第 0 章 + 第 1 章 + 第 2.3 节 + `SPEC-05` | 中高级编码模型 |
| **写提示词压缩与裁判优化引擎** | 第 0 章 + 第 4.2 节 + `SPEC-06` | 建议高级/推理模型 |
| **写 Chrome 插件与战报长图** | 第 0 章 + 第 1 章 + `SPEC-08` | 轻量/中型模型即可胜任 |
| **全局代码审查（Architecture Review）** | 完整 `mvp_prd_and_8week_plan.md` + 本文档全文 | 旗舰推理模型 |

---

## 1. 冻结协议：UCAS v1.0（Universal Conversation & Artifact Schema）

**UCAS v1.0** 是 Chrome 插件、Nuxt 3 前端、Go 后端三端通信的**唯一数据契约**。三端字段名必须严格一致（统一 `snake_case` JSON）。

### 1.1 UCAS 导入载荷精确结构（JSON Contract）

```json
{
  "schema_version": "1.0",
  "source_platform": "deepseek | doubao | kimi | qwen | chatgpt | claude | manual",
  "source_url": "https://chat.deepseek.com/...",
  "title": "3D 交互太阳系网页生成过程",
  "category": "html_app | doc_report | image_gallery",
  "exported_at": "2026-12-30T14:00:00Z",
  "redaction_confirmed": true,
  "redaction_stats": {
    "secrets_masked": 1,
    "pii_masked": 2
  },
  "nodes": [
    {
      "client_id": "n1",
      "parent_client_id": null,
      "branch_label": "main",
      "role": "user",
      "content": "请用单文件 HTML + Three.js 写一个可拖拽缩放的 3D 太阳系...",
      "reasoning": null,
      "model_name": null,
      "artifacts": []
    },
    {
      "client_id": "n2",
      "parent_client_id": "n1",
      "branch_label": "main",
      "role": "assistant",
      "content": "好的，以下是完整的单文件代码：\n```html\n<!DOCTYPE html>...\n```",
      "reasoning": "先确定 Three.js CDN 引入路径，再构建轨道...",
      "model_name": "deepseek-r1",
      "artifacts": [
        {
          "artifact_type": "html",
          "title": "3D Solar System v1",
          "source_code": "<!DOCTYPE html>...",
          "meta": { "viewport": "desktop", "cdn_libs": ["three.js"] }
        }
      ]
    }
  ]
}
```

### 1.2 产物自动提取确定性规则（Artifact Extraction Rules）

当导入文本或流式模型输出结束时，Go 后端（及前端实时预览）**MUST** 按以下确定性优先级提取产物，防止把普通代码片段误判为完整网页：

1. **HTML 产物判定（`artifact_type = "html"`）**：
   * 扫描最后一个（或体积最大的） fenced code block（标记为 `` ```html `` 或 `` ```htm ``）。
   * 内容必须满足大小 `<= 524,288 bytes (512KB)`，且包含 `<!DOCTYPE html`、`<html`、`<body` 或同时包含 `<script` 与 `<div`/`<canvas`（大小写不敏感）。若仅为孤立的 `<button>示例</button>` 教学片段（< 200 字符且无完整结构），不自动提取为可运行沙盒，仅作 Markdown 代码块展示。
2. **SVG 产物判定（`artifact_type = "svg"`）**：
   * 代码块标记为 `` ```svg `` 或 `` ```xml ``，且根节点为 `<svg` 并在结尾闭合 `</svg>`。
3. **Mermaid 产物判定（`artifact_type = "mermaid"`）**：
   * 代码块标记为 `` ```mermaid ``，非空即可提取。
4. **结构化文稿判定（`artifact_type = "markdown"`）**：
   * 当 `project.category == "doc_report"` 且未提取到 HTML 时，直接将整条 `assistant.content` 存为 `markdown` 产物快照，供并排排版对比与 Diff 使用。

---

## 2. 全量接口契约：REST API & 多模型并发 SSE 协议

### 2.1 统一响应封装与标准业务错误码

所有非流式 REST 接口 **MUST** 返回以下信封结构：

```json
{
  "code": 0,
  "message": "ok",
  "request_id": "req_01JXYZ...",
  "data": {}
}
```

| 业务错误码 `code` | HTTP 状态码 | 含义 | 前端必须执行的行为 |
| :---: | :---: | :--- | :--- |
| `0` | `200` | 成功 | 正常渲染 `data` |
| `40001` | `400` | 参数校验失败 / UCAS Schema 非法 | 高亮展示具体字段错误 |
| `40002` | `400` | 检测到未脱敏的高危密钥（服务端二次拦截） | 阻止公开，弹窗提示用户返回脱敏 |
| `40101` | `401` | 未登录或 Token 过期 | 跳转登录页并保留当前回跳路径 |
| `40201` | `402` | 平台积分余额不足 | 弹出“兑换卡密 / 切换 BYOK 模式”引导 modal |
| `40301` | `403` | 阿里云内容安全机审未通过 | 展示合规拦截原因，拒绝公开或中止输出 |
| `40401` | `404` | 资源不存在或无权查看私有项目 | 展示标准 404/私有提示页 |
| `42901` | `429` | 触发并发限制（单用户同时仅允许 1 组并发比对任务） | Toast 提示“请等待当前对比完成或点击停止” |

### 2.2 核心 REST API 端点清单

| 模块 | Method & Path | 鉴权 | 核心目标与关键入参/出参 |
| :--- | :--- | :---: | :--- |
| **认证** | `POST /api/v1/auth/register` | 否 | `{ email, password, invite_code }` → 校验有效邀请码，创建用户并原子赠送 200 积分 |
| **认证** | `POST /api/v1/auth/login` | 否 | `{ email, password }` → 下发 `HttpOnly; SameSite=Lax; Secure` Cookie JWT |
| **导入** | `POST /api/v1/import/ucas` | 是 | Body 为完整 UCAS v1.0 JSON → 批量写入 `projects`, `conversation_nodes`, `artifacts` → 返回 `{ project_id, slug }` |
| **公开展示** | `GET /api/v1/public/projects/:slug` | 否 | Nuxt SSR 内网调用！返回公开/Unlisted 项目元数据、默认产物、完整对话树及脱敏后的模型备案号列表 |
| **精选广场** | `GET /api/v1/public/explore?category=&page=` | 否 | Nuxt SSR 首页调用，仅返回 `visibility='public' AND audit_status='approved'` 且优先展示 `is_verified=true` |
| **项目状态** | `PATCH /api/v1/projects/:id/visibility` | 是(Owner) | `{ visibility }` → 若切为 `public`，触发服务端二次脱敏扫描 + 阿里云机审，通过才改状态 |
| **分叉对比** | `POST /api/v1/projects/:id/replay/stream` | 是 | **多模型并发 SSE 流式接口**（详参 2.3 节） |
| **优化引擎** | `POST /api/v1/projects/:id/optimize/compress` | 是 | `{ target_node_id, mode: "credits" | "byok" }` → 调用元提示词压缩整条链路为 One-Shot JSON |
| **优化引擎** | `POST /api/v1/projects/:id/optimize/judge` | 是 | `{ candidate_node_ids: [id1, id2, ...] }` → 5 维自动打分并落库 `eval_scores` |
| **计费卡密** | `POST /api/v1/billing/redeem` | 是 | `{ code }` → SHA-256 查 `redeem_codes`，事务加积分写流水，返回最新 `credit_balance` |
| **计费流水** | `GET /api/v1/billing/ledger?page=` | 是 | 返回用户余额与收支明细 |
| **插件配置** | `GET /api/v1/public/extension/adapters` | 否 | 返回国内 6 大网页端热更新 CSS Selector 配置 JSON（供 Chrome 插件拉取） |
| **独立沙盒** | `GET https://sandbox.../render/:artifact_id?t=<signed_token>` | 签名Token | 由 `cmd/sandbox` 独立服务提供，校验短时效 HMAC 签名（公开作品可免签）后输出带强 CSP 的纯 HTML |

---

### 2.3 多模型并发 SSE 复用协议（CRITICAL — 防止前后端流式写乱）

**Endpoint**：`POST /api/v1/projects/:id/replay/stream`
**Content-Type**：Request 为 `application/json`，Response 强制 `text/event-stream; charset=utf-8`，`Cache-Control: no-cache`，`Connection: keep-alive`，`X-Accel-Buffering: no`。

#### 请求体（Request Body）
```json
{
  "parent_node_id": "uuid-of-fork-point",
  "pruned_node_ids": ["uuid-noise-turn-3", "uuid-noise-turn-4"],
  "branch_label": "compare-v2",
  "user_prompt": "修改后的当前轮提示词...",
  "billing_mode": "credits | byok",
  "targets": [
    {
      "slot_id": "slot_0",
      "provider": "siliconflow",
      "model_name": "deepseek-ai/DeepSeek-V3"
    },
    {
      "slot_id": "slot_1",
      "provider": "aliyun_bailian",
      "model_name": "qwen-max"
    },
    {
      "slot_id": "slot_2",
      "provider": "byok",
      "model_name": "claude-sonnet-4"
    }
  ]
}
```
> **BYOK 透传规范**：当 `targets` 中存在 `provider == "byok"` 时，前端 **MUST** 通过请求头 `X-BYOK-Config` 传入 Base64 编码的临时 JSON：`{"slot_2": {"base_url": "https://...", "api_key": "sk-..."}}`。Go 路由层解析到局部变量后，**严禁将该 Header 打印至任何日志或绑定到监控 Trace 中**。

#### 服务端 SSE 复用事件帧格式（Response Events）
所有并发模型复用**同一条 HTTP SSE 连接**，前端根据每个 JSON 载荷中的 `slot_id` 将增量文本精准分发到对应的并排卡片列中：

```text
event: run_start
data: {"user_node_id":"uuid-new-user-node","slots":["slot_0","slot_1","slot_2"]}

event: reasoning_delta
data: {"slot_id":"slot_0","delta":"用户要求保留轨道动画，但降低渲染开销..."}

event: content_delta
data: {"slot_id":"slot_0","delta":"```html\n<!DOCTYPE html>"}

event: content_delta
data: {"slot_id":"slot_1","delta":"以下是优化后的实现："}

event: artifact_extracted
data: {"slot_id":"slot_0","artifact_id":"uuid-art-0","artifact_type":"html","sandbox_url":"https://sandbox.../render/uuid-art-0?t=..."}

event: run_metrics
data: {"slot_id":"slot_0","assistant_node_id":"uuid-asst-0","token_in":1240,"token_out":2150,"ttft_ms":420,"latency_ms":6800,"cost_credits":4,"est_cost_cny":0.031,"model_filing_no":"XXX-2025-XXXX"}

event: run_error
data: {"slot_id":"slot_2","code":"UPSTREAM_TIMEOUT","message":"上游模型响应超时(60s)，已自动退还预扣积分"}

event: all_done
data: {"balance_after":192,"completed_slots":["slot_0","slot_1"],"failed_slots":["slot_2"]}
```

---

## 3. Go + PostgreSQL 关键实现范式（AI 必须遵循的落地模板）

### 3.1 范式 A：PostgreSQL 递归 CTE 查询分支上游链路（支持裁剪）

Go 的 `internal/repo/nodes.go` **MUST** 使用单条递归 CTE 查出从根节点到 `parent_node_id` 的有序历史消息，严禁在 Go 代码里写 `for` 循环 N+1 查询数据库：

```sql
-- 给定 project_id、分叉起点 parent_node_id 以及用户勾选剔除的 pruned_node_ids (UUID[])
-- 返回按对话时间从早到晚排列的精确上游上下文
WITH RECURSIVE ancestor_chain AS (
    SELECT id, parent_id, role, content, 0 AS depth
    FROM conversation_nodes
    WHERE id = $1 AND project_id = $2
    UNION ALL
    SELECT n.id, n.parent_id, n.role, n.content, ac.depth + 1
    FROM conversation_nodes n
    INNER JOIN ancestor_chain ac ON n.id = ac.parent_id
    WHERE ac.depth < 200 -- 防止脏数据成环导致死循环
)
SELECT id, role, content
FROM ancestor_chain
WHERE NOT (id = ANY($3::uuid[])) -- 剔除用户裁剪掉的冗余报错轮次
ORDER BY depth DESC;
```

### 3.2 范式 B：原子化积分预扣与多退少补状态机（零并发漏洞）

当 `billing_mode == "credits"` 时，Go `internal/billing/ledger.go` **MUST** 严格按以下 4 步执行：

1. **Step 1（预估冻结，执行模型调用前）**：
   * 按本次输入估算 Token + 预设单模型输出上限（如 4096 Token）× 并发路数 × 1.30 溢价，计算出 `max_hold_credits`（最小为 5 积分）。
   * 开启 PG 事务：`SELECT credit_balance FROM users WHERE id = $1 FOR UPDATE`。
   * 若 `credit_balance < max_hold_credits`，直接回滚并返回错误码 `40201`。
   * 否则扣除 `max_hold_credits` 并写入 `credit_ledger`（`delta = -max_hold_credits`, `reason = 'replay_hold'`），提交事务。
2. **Step 2（并发执行流式请求）**：运行各路模型并累计每路实际 `token_in`、`token_out`。
3. **Step 3（最终结算，必须在 `defer` 兜底块中执行，使用 `context.Background()` 避免因用户断开连接导致退款失败！）**：
   * 按真实 Usage 计算总实付 `actual_credits`（若某路失败或 0 输出则该路计 0 积分）。
   * 计算差额 `refund = max_hold_credits - actual_credits`。
   * 开启新 PG 事务（使用 `context.Background()` + 5s 超时！）：行锁更新 `users.credit_balance = credit_balance + refund`（若 `refund != 0`），并写入结算流水 `reason = 'replay_settle'`。
4. **Step 4（并发限流保护）**：在 Step 1 前先用 Redis `SETNX lock:replay:{user_id} 1 EX 120` 防止同一用户疯狂连点开启 10 组并发任务，在 `defer` 中释放锁。

### 3.3 范式 C：多模型并发 Goroutine 扇入架构（Thread-Safe SSE）

`http.ResponseWriter` **不是并发安全的**！Go 实现多路并发 SSE 时 **MUST** 采用 **“N 个 Worker Goroutine → 单个缓冲 Channel → 主 Goroutine 顺序写入并 Flush”** 的扇入模式：

```go
// 架构约束示意：严禁在子 goroutine 中直接调用 w.Write() 或 flusher.Flush()
ctx, cancel := context.WithTimeout(r.Context(), 120*time.Second)
defer cancel()

eventCh := make(chan SSEEvent, 128)
var wg sync.WaitGroup

for _, target := range req.Targets {
    wg.Add(1)
    go func(t TargetModel) {
        defer wg.Done()
        // 调用上游 OpenAI-Compatible 流式接口，不断把 delta/metrics/error 推入 eventCh
        // 若某路出错，只发 run_error 事件并 return，绝不 cancel 其他路！
        runSingleModelStream(ctx, t, upstreamMessages, eventCh)
    }(target)
}

// 监控所有 worker 结束后关闭 channel
go func() {
    wg.Wait()
    close(eventCh)
}()

// 主 goroutine 独占 http.ResponseWriter，严格顺序写帧并 Flush
for evt := range eventCh {
    writeSSEFrame(w, evt.Type, evt.Payload)
    flusher.Flush()
}
```

### 3.4 范式 D：Go 独立沙盒域（`cmd/sandbox`）安全响应守卫

`cmd/sandbox/main.go` 监听独立端口并由 Nginx 映射到独立主域名（如 `https://sandbox.your-other-domain.cn`），处理 `GET /render/:artifact_id` 时 **MUST** 依次执行：

1. 校验 `artifact_id` 合法性及访问权限（公开已审核项目直接放行；私有项目必须校验 Query 参数 `?t=<hmac_sha256_token>&exp=<unix_ts>` 未过期且签名有效）。
2. 检查 `artifact.safety_checked == true`（私有草稿允许仅本人带短时效签名预览，公开访问必须为 `true`）。
3. 设置以下不可省略的 HTTP 安全响应头后再写出 HTML 字节流：
   * `Content-Type: text/html; charset=utf-8`
   * `X-Content-Type-Options: nosniff`
   * `Referrer-Policy: no-referrer`
   * `Content-Security-Policy: default-src 'none'; script-src 'unsafe-inline' 'unsafe-eval' https://cdn.jsdelivr.net https://unpkg.com https://cdnjs.cloudflare.com https://cdn.staticfile.net; style-src 'unsafe-inline' https://cdn.jsdelivr.net https://cdn.staticfile.net; img-src data: blob: https:; font-src data: https:; connect-src 'none'; form-action 'none'; frame-ancestors https://yourdomain.cn http://localhost:3000;`

---

## 4. 核心算法与元提示词契约（脱敏引擎 + 闭环优化器）

### 4.1 双端统一 PII & Secret 脱敏正则规范

前端（`frontend/composables/useRedactor.ts` + Chrome 插件）与后端（`backend/internal/redactor/`）**MUST** 保持同一套最小脱敏规则集：

| 敏感类别 | 匹配正则（规范模式） | 脱敏替换占位符 | 严重级别 |
| :--- | :--- | :--- | :---: |
| **通用 API Key / OpenAI / DeepSeek** | `\bsk-[a-zA-Z0-9_-]{20,}\b` | `[已脱敏_API_KEY]` | 高危（阻断公开） |
| **Bearer Token / JWT** | `Bearer\s+[A-Za-z0-9\-._~+/]+=*` | `Bearer [已脱敏_TOKEN]` | 高危（阻断公开） |
| **云厂商 AK/SK（阿里/腾讯/AWS）** | `\b(LTAI[A-Za-z0-9]{12,24}|AKIA[0-9A-Z]{16}|AKID[A-Za-z0-9]{32})\b` | `[已脱敏_CLOUD_KEY]` | 高危（阻断公开） |
| **中国大陆手机号** | `(?<!\d)1[3-9]\d{9}(?!\d)` | `[已脱敏_手机号]` | 中危（标黄提醒） |
| **中国大陆 18 位身份证** | `(?<!\d)[1-9]\d{5}(19\|20)\d{2}(0[1-9]\|1[0-2])(0[1-9]\|[12]\d\|3[01])\d{3}[\dXx](?!\d)` | `[已脱敏_身份证]` | 高危（阻断公开） |
| **电子邮箱** | `[a-zA-Z0-9._%+-]+@[a-zA-Z0-9.-]+\.[a-zA-Z]{2,}` | `[已脱敏_邮箱]` | 中危（标黄提醒） |
| **私有内网 IPv4** | `\b(10\.\d{1,3}\.\d{1,3}\.\d{1,3}\|192\.168\.\d{1,3}\.\d{1,3}\|172\.(1[6-9]\|2\d\|3[01])\.\d{1,3}\.\d{1,3})\b` | `[已脱敏_内网IP]` | 中危（标黄提醒） |

### 4.2 闭环优化引擎元提示词与严格 JSON 输出契约

#### A. 对话一键压缩为 One-Shot Prompt（`POST /optimize/compress`）
* **系统指令核心意图**：你是资深上下文工程师（Context Engineer）。给定一段包含多轮试错、纠错、补充需求的 AI 对话历史（最终产出为一个交互式 HTML 或结构化研报），请**彻底剔除中间报错弯路、寒暄和已被推翻的旧需求**，将所有最终生效的视觉风格、交互逻辑、技术栈约束、边界容错提炼为**可直接 1 轮直出最终同等质量产物的 System Prompt + User Prompt**。
* **强制 JSON 输出 Schema（启用 `response_format: { type: "json_object" }`）**：
```json
{
  "optimized_system_prompt": "你是精通单文件交互网页开发的工程师...",
  "optimized_user_prompt": "请生成一个包含以下全部特性的单文件 HTML：1. ...",
  "removed_noise_summary": [
    "剔除了第 3–5 轮关于 CDN 404 的排查废话（约节省 1,850 Tokens）",
    "合并了第 2 轮与第 7 轮冲突的配色指令，统一保留最终深空蓝方案"
  ],
  "estimated_token_saving_pct": 68,
  "key_constraints_preserved": ["单文件自包含", "响应式移动端适配", "Three.js CDN 白名单"]
}
```

#### B. 5 维提示词诊断与多模型对比裁判（`POST /optimize/judge`）
* **打分防膨胀规则**：系统指令必须强制声明“**5 分为及格可用，7 分为优秀，9 分以上仅授予近乎完美无瑕疵的产物，禁止给所有模型都打 8–9 分**”，并要求针对并排对比的多个候选模型给出横向优劣排序。
* **强制 JSON 输出 Schema**：
```json
{
  "prompt_diagnosis": {
    "weaknesses": ["未指定移动端视口适配规则", "缺少空数据边界兜底要求"],
    "suggested_prompt_diff": "建议在末尾追加：请确保在 375px 窄屏下无横向滚动条..."
  },
  "model_rankings": [
    {
      "node_id": "uuid-asst-0",
      "model_name": "deepseek-ai/DeepSeek-V3",
      "overall_score": 8.4,
      "dimensions": {
        "instruction_following": 9,
        "visual_or_structure_quality": 8,
        "completeness_and_edge_cases": 8,
        "conciseness": 8,
        "cost_efficiency": 9
      },
      "verdict": "单文件直接可运行且交互流畅，成本仅为对照组 1/12，性价比断层领先。"
    }
  ],
  "winner_node_id": "uuid-asst-0",
  "battle_card_headline": "12轮对话压缩成1轮，DeepSeek-V3 成本直降 92% 完美复现！"
}
```

---

## 5. 目标驱动实施卡（Goal-Driven Feature Spec Cards：`SPEC-01` ~ `SPEC-08`）

以下 8 张卡可直接逐张投喂给 AI 编码工具实施。**每张卡完成的标准不是“写完了代码”，而是必须全部通过该卡末尾的自动化验收标准（Acceptance Criteria）。**

---

### `SPEC-01`：单机全栈骨架、Nginx 智能分流与 Nuxt 3 混合渲染底座
* **目标意图（Goal）**：在本地和单台 4核8G Linux 服务器上，通过一条 `docker compose up` 启动全套 6 个容器，实现页面走 Nuxt 3 混合渲染、`/api/*` 直连 Go API（不经 Node）、独立沙盒域直连 `cmd/sandbox`。
* **必须产出**：
  * `backend/cmd/api/main.go`（含 `/api/v1/health` 与基础中间件）
  * `backend/cmd/sandbox/main.go`（独立端口健康检查）
  * `backend/migrations/0001_init.sql`（PRD 第 3.6 节完整 5 张表）
  * `frontend/nuxt.config.ts`（含精确 `routeRules` 与 `runtimeConfig`）
  * `deploy/docker-compose.yml` 与 `deploy/nginx/default.conf`
* **边界与避坑**：Nginx 的 `/api/` location **MUST** 配置 `proxy_http_version 1.1; proxy_set_header Connection ''; proxy_buffering off; proxy_read_timeout 300s;`。
* **自动化验收标准（Acceptance Criteria）**：
  1. `curl -s http://localhost/api/v1/health` 返回 `{"code":0,"data":{"status":"ok","db":"connected","redis":"connected"}}`；
  2. `curl -s http://localhost/` 返回完整 SSR HTML（包含实际中文标题而非空 div）；
  3. `curl -s http://localhost/studio/test` 返回客户端 SPA 外壳（不触发服务端业务接口调用）；
  4. `docker stats --no-stream` 显示 6 个容器总内存占用 `< 1.5GB`。

---

### `SPEC-02`：UCAS 导入解析、双端脱敏引擎与对话树存储
* **目标意图（Goal）**：让用户通过粘贴 Markdown、上传 ChatGPT `conversations.json` 或提交标准 UCAS JSON，在浏览器端完成敏感信息高亮脱敏后，一键将完整对话树与自动提取的 HTML/Markdown 产物持久化到 PostgreSQL。
* **必须产出**：
  * `frontend/composables/useRedactor.ts` + `frontend/pages/import.vue`（脱敏标红预览与一键打码）
  * `backend/internal/redactor/`（与前端一致的正则集 + Go 单元测试）
  * `backend/internal/handler/import.go`（事务写入 `projects` + `conversation_nodes` + `artifacts` + 产物自动提取）
* **边界与避坑**：
  * 导入超长对话时限制单次节点数 `<= 100`、单产物源码 `<= 512KB`，超限返回 `40001` 清晰提示；
  * 同一事务内完成 `client_id` 到数据库真实 `UUID` 的 `parent_id` 映射，确保树结构零断链。
* **自动化验收标准（Acceptance Criteria）**：
  1. Go 单元测试覆盖 7 类脱敏正则（含 `sk-`、手机号、身份证、内网 IP），准确率 100%；
  2. 传入包含 3 轮对话和 1 段完整 HTML 代码块的 UCAS JSON，数据库正确落盘 1 条 `projects`（`visibility='private'`）、3 条 `conversation_nodes`（`parent_id` 链路完整）、1 条 `artifacts`（`artifact_type='html'`）；
  3. 尝试将含未脱敏 `sk-1234567890abcdef1234567890` 的项目切换为 `public`，接口返回 `40002` 并拦截公开。

---

### `SPEC-03`：独立 Go 安全沙盒域与 Nuxt 3 真 SSR 展示页（SEO 100 分）
* **目标意图（Goal）**：打造类 itch.io 的零门槛多模态作品展示页，既能让用户在线流畅运行交互式 HTML 网页、阅读精排研报与折叠过程时间轴，又能让百度/Google 抓到完整全文、让微信/即刻显示精美 OG 卡片，同时彻底封堵 XSS/钓鱼风险。
* **必须产出**：
  * `backend/cmd/sandbox/main.go`（HMAC 签名校验 + 强 CSP 响应头 + HTML 输出）
  * `backend/internal/handler/public.go`（`GET /api/v1/public/projects/:slug` 与 `GET /api/v1/public/explore`）
  * `frontend/pages/p/[slug].vue` + `frontend/components/SandboxFrame.vue` + `frontend/pages/index.vue`
  * 动态 `/sitemap.xml` 与 `/robots.txt`
* **边界与避坑**：
  * 展示页点击历史节点时，动态切换 `SandboxFrame` 的 `artifact_id` 即可“时光倒流”查看早期版本；
  * 页面底部必须自动渲染本作品涉及的所有模型名称及 `model_filing_no`（备案号）合规角标。
* **自动化验收标准（Acceptance Criteria）**：
  1. `curl -s http://localhost/p/{public_slug}` 返回的原始 HTML 文本中，直接包含 `<title>`、`<meta property="og:title">`、`<meta property="og:image">` 以及对话提示词正文（无需执行 JS 即可 grep 到）；
  2. 在沙盒中上传一段恶意 HTML（尝试 `fetch('https://evil.com')` 和读取 `window.parent.localStorage`），浏览器 Console 明确被 CSP `connect-src 'none'` 与 `iframe sandbox` 拦截，主站无任何数据泄露；
  3. 私有项目在无有效签名 token 访问沙盒 URL 时返回 `403`。

---

### `SPEC-04`：Go 多模型并发 SSE 网关与 BYOK 零存储代理
* **目标意图（Goal）**：实现整个平台最核心的技术引擎——在任意历史节点分叉、按勾选裁剪上游上下文，并同时向 2–3 个模型（平台聚合渠道或用户 BYOK）发起并发流式调用，实时复用推送至前端，支持秒级取消与产物自动提取。
* **必须产出**：
  * `backend/internal/llm/client.go`（标准 OpenAI-Compatible 流式客户端，解析 `content`、`reasoning_content` 与末尾 `usage`）
  * `backend/internal/llm/registry.go`（国内主力模型配置表：硅基流动 / 阿里云百炼 / 火山方舟的 Base URL、单价、官方备案号）
  * `backend/internal/handler/replay.go`（实现第 2.3 节复用 SSE 协议 + 第 3.1 节递归 CTE + 第 3.3 节扇入并发）
* **边界与避坑**：
  * 国内部分模型流式默认不返回 `usage`，请求体 **MUST** 携带 `"stream_options": {"include_usage": true}`；若上游仍未返回，则用 Go 本地字符/tiktoken 估算器兜底计费；
  * 任何一路上游返回非 200 状态码或超时，只推送该 `slot_id` 的 `run_error` 事件，绝不影响其他并发模型继续完成并落库。
* **自动化验收标准（Acceptance Criteria）**：
  1. 模拟 3 路并发（2 个有效模型 + 1 个故意填错 Key 的 BYOK），SSE 流持续正常推送前 2 路文本与最终 `run_metrics`，第 3 路精准吐出 `run_error`，最终吐出 `all_done`；
  2. 在流式生成第 2 秒主动断开 `curl` 连接，服务端日志证明上游 HTTP 请求在 200ms 内触发 `context canceled` 停止拉流；
  3. 全文搜索 Go 运行日志与数据库表，零出现测试传入的 `X-BYOK-Api-Key` 明文字符串。

---

### `SPEC-05`：Nuxt 3 分叉实验室（`ssr: false`）与并排对比工作台
* **目标意图（Goal）**：提供极度丝滑的多模型并排对比体验——左侧管理对话树与上游轮次裁剪开关，右侧 2–3 列同屏实时渲染流式思考过程、HTML 沙盒运行画面、代码/文本 Diff 及成本/耗时仪表盘。
* **必须产出**：
  * `frontend/pages/studio/[id].vue` + `frontend/composables/useReplayStream.ts`
  * `frontend/components/ContextPruner.vue`（勾选删减轮次 + 实时估算节省 Token%）
  * `frontend/components/CompareGrid.vue`（2–3 列同屏沙盒预览 / 代码 Diff / 文本 Diff 切换 + 最低成本/最快速度徽章）
  * `frontend/pages/settings.vue`（BYOK 密钥 LocalStorage 加密面板 + 常用国产平台一键预填模板）
* **边界与避坑**：
  * 流式输出过程中禁止每收到 1 个字符就刷新 `iframe`（会导致剧烈闪烁），**MUST** 在流式阶段展示代码打字机，收到 `artifact_extracted` 事件后再渲染独立沙盒 `iframe`；
  * 使用 `fetch` + `ReadableStream` + `AbortController` 消费 POST SSE（原生 `EventSource` 不支持 POST Body 与自定义 BYOK Header！）。
* **自动化验收标准（Acceptance Criteria）**：
  1. 勾选剔除 2 轮历史对话后发起对比，Network 面板确认请求体正确携带 `pruned_node_ids`；
  2. 点击「停止生成」按钮后前端立刻中止流、按钮恢复可用且已输出的部分内容不丢失；
  3. 刷新页面后，已保存的 BYOK 配置仍存在于 `localStorage`，且重新打开工作台能正确还原刚刚分叉出的新分支树。

---

### `SPEC-06`：闭环提示词一键压缩（One-Shot）与 5 维自动打分引擎
* **目标意图（Goal）**：兑现平台核心付费差异化价值——把十几轮纠错对话压缩成 1 条高命中率提示词并支持“一键发给便宜模型实跑验收”，同时对多模型结果给出客观 5 维评分与战报金句。
* **必须产出**：
  * `backend/internal/optimizer/compress.go` 与 `judge.go`（内嵌第 4.2 节元提示词与严格 JSON Schema 校验解析，若模型返回包裹在 `` ```json `` 中需自动剥离容错）
  * `frontend/components/OptimizeDrawer.vue`（展示压缩后的 System/User Prompt、节省 Token 比例、剔除的废话清单，以及高亮按钮 **「立刻用便宜模型实跑验收」**）
* **边界与避坑**：
  * 点击「立刻实跑验收」时，前端自动在对话根节点创建一条全新极简分支（不带历史噪音），调用 `SPEC-04` 并发回放接口，实现真正的“压缩 → 实测 → 并排对比原最终版”闭环！
* **自动化验收标准（Acceptance Criteria）**：
  1. 对一段 8 轮 HTML 修改对话调用 `/optimize/compress`，返回完全符合第 4.2-A Schema 的 JSON，且 `estimated_token_saving_pct > 0`；
  2. 对 2 个不同模型生成的产出节点调用 `/optimize/judge`，数据库对应节点的 `eval_scores` 字段正确落盘 5 维分数，且返回 `winner_node_id` 与 `battle_card_headline`。

---

### `SPEC-07`：原子化积分账本、16 位卡密核销与阿里云内容机审守卫
* **目标意图（Goal）**：打通商业化收钱与国内内容合规防线，保证高并发下绝不亏钱、绝不透支、绝不放行违规公开内容。
* **必须产出**：
  * `backend/internal/billing/ledger.go`（实现第 3.2 节 `FOR UPDATE` 预扣 + `defer` 独立 Context 多退少补 + Redis 防重锁）
  * `backend/internal/billing/redeem.go`（卡密批量生成 CLI 工具 + 核销接口）
  * `backend/internal/redactor/moderation.go`（阿里云内容安全 API 封装，支持通过环境变量 `MODERATION_MOCK=true` 在本地无密钥测试）
  * `frontend/pages/billing.vue`（余额展示、卡密核销输入框、消费流水表）
* **边界与避坑**：
  * 核销卡密必须使用 `UPDATE redeem_codes SET used_by = $1, used_at = NOW() WHERE code_hash = $2 AND used_by IS NULL RETURNING credits`，天然杜绝同一张卡密并发双花！
* **自动化验收标准（Acceptance Criteria）**：
  1. 编写 Go 并发压测用例：用 10 个 goroutine 同时核销同一张有效卡密，必须且仅有 **1 次成功**，其余 9 次返回已使用错误；
  2. 编写 Go 并发压测用例：账户余额 20 积分，同时发起 5 次各需预扣 10 积分的请求，最终余额必须 `>= 0` 且总扣减与 `credit_ledger` 求和 100% 吻合；
  3. 当模拟机审返回违规时，项目公开接口返回 `40301` 且数据库 `visibility` 维持 `private` 不变。

---

### `SPEC-08`：开源 Chrome MV3 采集插件与小红书/即刻 3:4 对比战报长图导出
* **目标意图（Goal）**：打通“最低摩擦内容入口（3 秒抓取导入）”与“最高转化社交出口（高颜值对比战报图引流）”。
* **必须产出**：
  * `extension/`（Manifest V3，WXT/Vite + TS，启动时拉取 `/api/v1/public/extension/adapters` 缓存 24 小时，内置 DeepSeek/豆包/Kimi/千问/ChatGPT/Claude 6 套默认 Selector，支持一键抓取 + 脱敏弹窗 + 跳转主站导入）
  * `frontend/components/BattleCardExporter.vue`（基于 `modern-screenshot` / `html-to-image`，一键导出 1080×1440 小红书 3:4 竖版及 1920×1080 横版 PNG，含作品标题、模型成本降幅徽章、评分对比、平台品牌角标与扫码体验二维码）
* **边界与避坑**：
  * 战报图内若包含跨源沙盒画面（浏览器安全限制不能直接截图跨域 iframe），MVP 阶段允许用户点击「粘贴作品截图 / 自动用封面图」或由前端渲染精简代码/视觉摘要卡片，确保导出 PNG 100% 不报 `SecurityError: Tainted canvas`！
* **自动化验收标准（Acceptance Criteria）**：
  1. Chrome 加载 `extension/dist` 后，在任意支持的对话页点击插件图标，能正确提取至少 2 轮 User/Assistant 文本并识别其中 HTML 代码块，成功组装合法的 UCAS v1.0 JSON；
  2. 在对比工作台点击「导出小红书战报」，3 秒内下载清晰的 1080×1440 PNG 图片，无跨域 Canvas 报错、无文字截断乱码。
