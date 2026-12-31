# ForkCraft（复刻工坊）真实数据灌入与 Qoder CLI 执行评审报告

> **执行环境**：本地 Docker 全栈（`http://localhost`，6 容器 Healthy）+ 临时本地 OpenAI 兼容代理 `qoder_openai_proxy.mjs`（底层调用本机 `qoderclicn.exe v1.2.6`，执行完毕后已关闭）。  
> **数据来源**：全部账号、兑换码、项目、重放、压缩与评审均通过 ForkCraft 真实后端 API（`POST /api/v1/...`、`PATCH /api/v1/...`）写入 PostgreSQL，无任何静态假数据直插。

---

## 一、数据库最终落盘汇总

执行完成后查询 PostgreSQL 实时表计数：

| 数据表 | 总行数 | 说明 |
| --- | ---: | --- |
| `users` | 15 | 新增 12 个拟真创作者账号 + 此前 E2E 测试 3 个账号 |
| `projects` | 19 | 新增 15 个真实项目 + 1 个 `40002` 密钥阻断测试草稿 + 此前 3 个 |
| `conversation_nodes` | 97 | 16 个新项目各 5 个节点 + 2 次双模型重放新增 6 个分支节点 + 历史节点 |
| `artifacts` | 26 | 含 10 个单文件 HTML 交互应用、5 篇结构化 Markdown 研报等 |
| `credit_ledger` | 21 | 含注册赠额、兑换码核销流水 |
| `redeem_codes`（总数 / 已核销） | 9 / 6 | 新增 `seed-v1` 批次 6 张（已用 4 张，剩余 2 张备用：`L64XA4KDSCMDFNW3`、`JSK9ZU7PGP2L6NRT`） |

公开列表校验：`GET /api/v1/public/explore?page=1&page_size=50` 返回 **14** 个公开项目（新增 13 个公开项目 + 此前 1 个历史公开项目），私有与仅链接可见项目未泄露到公开流。

---

## 二、12 个真实测试账号明细

所有账号均通过 `POST /api/v1/auth/register`（邀请码 `FORK-BETA-001`）真实注册，初始赠送 `200` 积分；前 4 个账号额外核销了真实 16 位测试兑换码（`+990` 积分）并校验 `GET /api/v1/billing/ledger` 流水。

| # | 昵称 | 邮箱 | 角色设定 | 兑换码 | 最终积分 |
| ---: | --- | --- | --- | --- | ---: |
| 1 | 林晨_前端架构 | `lin.chen@forkcraft.demo` | 前端架构师 | `DQ33JP6BFZ326D4F` (+990) | 1190 |
| 2 | 周明_数据产品 | `zhou.ming@forkcraft.demo` | 数据产品经理 | `UV6P8AWRZH8XKQH4` (+990) | 1190 |
| 3 | 苏婉_独立设计 | `su.wan@forkcraft.demo` | UI/动效设计师 | `TVY9F3EVVVNB2YPD` (+990) | 1190 |
| 4 | 许博_后端工程 | `xu.bo@forkcraft.demo` | Go/分布式工程师 | `FGYFEST62RQ2BHDY` (+990) | 1190 |
| 5 | 唐语_商业分析 | `tang.yu@forkcraft.demo` | SaaS 商业分析师 | — | 200 |
| 6 | 何伟_安全合规 | `he.wei@forkcraft.demo` | 应用安全工程师 | — | 200 |
| 7 | 顾清_跨境增长 | `gu.qing@forkcraft.demo` | 出海增长负责人 | — | 200 |
| 8 | 沈逸_游戏开发 | `shen.yi@forkcraft.demo` | 独立游戏开发者 | — | 200 |
| 9 | 陆帆_全栈创客 | `lu.fan@forkcraft.demo` | 全栈独立开发者 | — | 200 |
| 10 | 程诺_金融工程 | `cheng.nuo@forkcraft.demo` | 量化/财税工具作者 | — | 200 |
| 11 | 白泽_效率工具 | `bai.ze@forkcraft.demo` | 效率工具爱好者 | — | 200 |
| 12 | 乔安_技术写作 | `qiao.an@forkcraft.demo` | 技术作家/文档控 | — | 200 |

---

## 三、15 个真实项目 + 1 个密钥阻断草稿明细

每个项目均包含 5 个完整 UCAS v1.0 对话节点（`system` → `user` → `assistant` → `user` → `assistant`）和可直接运行或安全渲染的真实产物。

| # | 类型 | 项目标题 | 作者 | 来源平台 / 模型 | 可见性结果 | 访问地址 |
| ---: | --- | --- | --- | --- | --- | --- |
| 1 | HTML 应用 | 2048 极简数学版（键盘/按钮可玩） | 沈逸_游戏开发 | `deepseek` / `deepseek-chat` | `public` (200) | http://localhost/p/2048-ueqefc |
| 2 | HTML 应用 | SVG 圆环番茄钟与专注清单 | 苏婉_独立设计 | `qwen` / `qwen-max` | `public` (200) | http://localhost/p/svg-tq7usi |
| 3 | HTML 应用 | 个税与五险一金年度计算器（2025综合所得） | 程诺_金融工程 | `doubao` / `doubao-1-5-pro-32k` | `public` (200) | http://localhost/p/2025-tos63c |
| 4 | HTML 应用 | 房贷等额本息 vs 等额本金对比看板 | 周明_数据产品 | `kimi` / `moonshot-v1-32k` | `public` (200) | http://localhost/p/vs-dvvddl |
| 5 | HTML 应用 | 复古贪吃蛇 Canvas 2D 小游戏 | 沈逸_游戏开发 | `deepseek` / `deepseek-r1` | `public` (200) | http://localhost/p/canvas-2d-33e4tn |
| 6 | HTML 应用 | 正则表达式实时测试与高亮器 | 林晨_前端架构 | `qwen` / `qwen-coder-plus` | `public` (200) | http://localhost/p/work-x756zf |
| 7 | HTML 应用 | JSON 格式化与键名统计工具 | 许博_后端工程 | `deepseek` / `deepseek-chat` | `public` (200) | http://localhost/p/json-67wrv1 |
| 8 | HTML 应用 | HSL 和谐配色方案生成器 | 苏婉_独立设计 | `claude` / `claude-3-7-sonnet` | `public` (200) | http://localhost/p/hsl-040kre |
| 9 | HTML 应用 | 极简字数统计与阅读时长估算器 | 白泽_效率工具 | `doubao` / `doubao-1-5-lite-32k` | `public` (200) | http://localhost/p/work-tt99ue |
| 10 | HTML 应用 | 16×16 像素画板草稿（私有草稿） | 陆帆_全栈创客 | `qwen` / `qwen-plus` | `private` (保留) | http://localhost/p/16-16-7b2hwm |
| 11 | Markdown 研报 | 2026 国内中小 SaaS 续费率与定价策略研究报告 | 唐语_商业分析 | `deepseek` / `deepseek-r1` | `public` (200) | http://localhost/p/2026-saas-24k1qd |
| 12 | Markdown 研报 | AI 编程助手企业级安全合规落地指南 | 何伟_安全合规 | `qwen` / `qwen-max` | `public` (200) | http://localhost/p/ai-u96ndk |
| 13 | Markdown 研报 | 跨境独立站冷启动 90 天增长复盘 | 顾清_跨境增长 | `kimi` / `moonshot-v1-32k` | `public` (200) | http://localhost/p/90-zdpbea |
| 14 | Markdown 研报 | 高并发积分账本与并发扣费评审清单 | 许博_后端工程 | `chatgpt` / `gpt-4o` | `public` (200) | http://localhost/p/work-rpv3hw |
| 15 | Markdown 研报 | 独立开发者 MVP 需求裁剪与访谈实录（仅链接可见） | 乔安_技术写作 | `doubao` / `doubao-1-5-pro-32k` | `unlisted` (200) | http://localhost/p/mvp-pi49em |
| 16 | 安全测试草稿 | 含模拟密钥的私密排障草稿（验证 40002 阻断） | 何伟_安全合规 | `deepseek` / `deepseek-chat` | **`40002` 已拦截，保持 `private`** | http://localhost/p/40002-szxij8 |

> 第 16 项使用脚本字符串拼接生成模拟密钥，调用 `PATCH /api/v1/projects/{id}/visibility` 申请 `public` 时返回 HTTP `400`、`code: 40002`、`message: "high-risk secret detected in categories: api_key"`，证明公开前硬阻断闸门生效。

---

## 四、真实 Qoder CLI 模型执行记录

所有执行均通过 `X-BYOK-Config` 指向 `http://host.docker.internal:18088/v1`（`billing_mode: "byok"`），由本机 `qoderclicn.exe` 真实生成；`deepseek-v3-proxy` 与 `qwen-max-proxy` 为本次本地测试通道的槽位别名。

### 4.1 并发重放 #1：`2048 极简数学版（键盘/按钮可玩）`
- **分支标签**：`qoder-ux-opt`
- **提问**：「请用简洁的中文给出针对这个 2048 小游戏的 3 条可落地体验优化建议（每条不超过30字）。」
- **执行结果**：HTTP `200`，总耗时 `16,160 ms`，`completed_slots: ["slot_a", "slot_b"]`，`errors: 0`
- **槽位指标**：
  - `slot_a`（`deepseek-v3-proxy`）：`node=56d3d9ef-d637-4fad-89ac-6f798bb61cbe`，`in=66 / out=38`，`TTFT=13,388 ms`，`latency=15,960 ms`，`cost_credits=0`（BYOK）
  - `slot_b`（`qwen-max-proxy`）：`node=73e56675-8a22-4bd0-b51d-790327d796fe`，`in=66 / out=41`，`TTFT=13,070 ms`，`latency=16,140 ms`，`cost_credits=0`（BYOK）
- **实际输出**：
  - `slot_a`：
    1. 增加单步撤销功能，减少误滑带来的挫败感。
    2. 合并时用弹出动画并高亮数值，强化操作反馈。
    3. 本地保存最高分和当前棋盘，刷新后可继续挑战。
  - `slot_b`：
    1. 新增“撤销一步”功能：误操作可回退，降低挫败感。
    2. 合并时加滑动与缩放动画，并显示得分飘字反馈。
    3. 本地保存最高分与残局，支持继续上局并展示排行榜。

### 4.2 并发重放 #2：`2026 国内中小 SaaS 续费率与定价策略研究报告`
- **分支标签**：`qoder-pitch`
- **提问**：「请基于上述 SaaS 定价报告，用一段不超过 120 字的中文写一个适合路演开场的电梯演讲总结。」
- **执行结果**：HTTP `200`，总耗时 `52,961 ms`，`completed_slots: ["slot_a", "slot_b"]`，`errors: 0`
- **槽位指标**：
  - `slot_a`：`in=94 / out=1780`，`TTFT=35,590 ms`，`latency=37,091 ms`
  - `slot_b`：`in=94 / out=2467`，`TTFT=51,588 ms`，`latency=52,937 ms`
- **输出摘要**：两个槽位均先重新展开了一整篇完整的 B2B SaaS 三级定价研究报告（1,780–2,467 tokens），仅在文章末尾附上了 ≤120 字的路演电梯演讲段落（详见下方内容评审问题 #1）。

### 4.3 One-Shot 提示词压缩：`SVG 圆环番茄钟与专注清单`
- **接口**：`POST /api/v1/projects/e3f26589-96a0-4c7b-abdf-ed6014890208/optimize/compress`
- **执行结果**：HTTP `200`，`ok: true`
- **预估节省 Token**：`28%`
- **去噪摘要**：
  - 剔除第 1 轮中“商业分析顾问”等与当前单文件前端任务无关的空泛角色描述；
  - 剔除第 3 轮无代码的规划寒暄；
  - 保留全部 7 项核心约束并整合为可一轮直出的完整单文件规格（SVG 圆环、25/5 切换、计时控制、待办增删改勾、空状态校验、响应式与无外部依赖）。

### 4.4 5 维 LLM-as-a-Judge 评审：`2048 极简数学版` 双候选对比
- **接口**：`POST /api/v1/projects/b9f7fd66-53a7-4485-bcba-93fca7006f72/optimize/judge`
- **胜出节点**：`56d3d9ef-d637-4fad-89ac-6f798bb61cbe`（`deepseek-v3-proxy`）
- **战报标题**：「一对一改动更胜一筹：DeepSeek 三条建议条条聚焦纯前端可落地，Qwen 末条堆叠排行榜功能失焦」
- **分项评分**：

| 候选模型别名 | 综合分 | 指令遵循 | 结构/视觉 | 完整/边界 | 简洁度 | 性价比 |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| `deepseek-v3-proxy`（胜出） | **8.6** | 9 | 8 | 8 | 9 | 9 |
| `qwen-max-proxy` | **7.8** | 8 | 8 | 7 | 8 | 8 |

- **提示词诊断亮点**：准确指出原始提示词未限制“每条只聚焦一个改动点”、未限定“纯前端无服务端依赖”、未要求跨维度覆盖，并给出可直接应用的 `suggested_prompt_diff`。

---

## 五、客观质量评审与后续改进建议

| 级别 | 发现项 | 具体证据 | 建议动作 |
| --- | --- | --- | --- |
| **中（产品/上下文）** | 长报告分支重放时，模型被历史消息锚定，重复生成整篇报告 | 重放 #2 仅要求一段 ≤120 字电梯演讲，但输出达到 1,780–2,467 tokens，最后才附演讲词 | 1）在 `replay` 上下文中对更早的 `user` 需求与当前分支提问增加明确指令边界；2）代理测试脚本可将 `system` 独立传给 `--system-prompt` 避免多轮 `[USER]` 权重混淆；3）在 UI 上为“长文续问/分支”默认提示用户可勾选裁剪历史轮次。 |
| **低（接口语义）** | BYOK 重放 `all_done.balance_after` 返回 `0` | 两次 BYOK 并发重放完成后均返回 `"balance_after": 0` | 后端在 `billing_mode: "byok"` 时应查询并返回用户当前真实余额（如 `200`/`1190`）或改为可空字段，避免前端误刷新顶部余额显示为 `0`。 |
| **低（数据展示）** | 本次双槽位均由同一本机 `qoderclicn` 后端驱动 | 仅适合验证 SSE 并发、落库、压缩与评审链路，不代表真实 DeepSeek / Qwen 厂商质量差异 | 正式对外演示对比结论前，需使用真实各厂商 API Key 或平台聚合 Key 跑出横评样本。 |
| **已通过（亮点）** | 安全闸门、压缩与 5 维评审质量超出预期 | `40002` 精准拦截 `api_key`；压缩去噪逻辑扎实；Judge 精准识别“排行榜隐含服务端成本”这一细微差异 | 保持现有安全与评审提示词框架，后续仅做轻量 UX 细节打磨。 |
