# ForkCraft 同类站点功能对标与改进建议报告

> **调研方式**：通过 3 路并行 Qoder CLI（`qoderclicn.exe`）分别调研账号体系与作品管理、发现页与作品详情页、多模型对比实验室与商业化转化，并与 ForkCraft 当前代码逐项交叉核实。  
> **参考平台**：CodePen、Hugging Face Spaces、Poe、Coze、Replit、GitHub Gist、OpenProcessing、FlowGPT、Civitai、LMSYS Chatbot Arena、OpenRouter、Vercel AI Playground、Dify、PromptLayer。

---

## 一、已核实的 ForkCraft 现状缺口与 Bug

| 类别 | 现状问题 | 代码位置 | 影响 |
| --- | --- | --- | --- |
| **账号会话缺口** | 缺少 `GET /api/v1/auth/me` 与 `POST /api/v1/auth/logout` 接口；页面刷新后顶栏丢失已登录昵称和积分 | `backend/cmd/api/main.go`、`frontend/app.vue`、`frontend/composables/useAuth.ts` | 用户无法感知当前是否登录、无法主动退出账号 |
| **账户菜单缺口** | 顶栏登录后仅静态显示昵称和积分徽章，没有下拉菜单入口（我的作品 / 账号与密钥 / 退出登录） | `frontend/app.vue` | 与所有同类平台的标准心智不一致 |
| **作品管理缺口** | 缺少创作者「我的作品」列表页与 `GET /api/v1/projects`、`PATCH /api/v1/projects/{id}`、`DELETE /api/v1/projects/{id}` 接口 | `backend/cmd/api/main.go`、`frontend/pages/` | 用户导入的 `private` 草稿或 `unlisted` 作品没有统一管理入口，无法改标题、切可见性或删除 |
| **BYOK 余额误导 Bug** | `replay/stream` 在结束事件 `all_done` 中硬编码 `BalanceAfter: 0` | `backend/internal/handler/replay.go:323` | BYOK 重放完成后前端可能误把用户余额刷新为 `0`，引发焦虑 |
| **长文分支锚定问题** | 实测对长 Markdown 研报分支提问“≤120 字电梯演讲”时，模型被历史轮次锚定并重复输出整篇报告（1,780–2,467 tokens） | `backend/internal/handler/replay.go`、`frontend/pages/studio/[id].vue` | 白白浪费 Token 且违背用户当前分支意图 |

---

## 二、三路竞品调研精华汇总

### 轨道 A：账号体系、登录态与作品管理
（对比：CodePen、HF Spaces、Poe、Coze、Replit、GitHub Gist）
- **顶栏账号菜单极简标准化**：头像/昵称下拉只放 **「我的作品」「账号与密钥」「退出登录」** 三个高频入口。
- **`/me` 返回 JSON 而非 302**：未登录返回 `401`，避免 `fetch` 拿到 HTML 登录页；前端刷新时自动水合顶栏状态。
- **`/logout` 必须走 `POST`**：服务端清除 `HttpOnly` Cookie（防止 GET 预取或 `<img>` 误触发登出），前端同步清空 `authUser` 并回退到「登录 / 注册」。
- **三档可见性语义清晰**：草稿（`private`）/ 仅链接（`unlisted` + 随机 slug + `noindex`）/ 公开（`public`）。切换可见性走原子 `PATCH`，从公开降级后不再出现在广场与 Sitemap。
- **删除必须二次确认 + 软删可逆**：明确提示会级联影响的节点/产物数，避免误删不可恢复。

### 轨道 B：发现页与作品详情页
（对比：HF Spaces、CodePen、OpenProcessing、FlowGPT、Civitai）
- **让游客 5 秒内想 Fork**：详情页首屏核心是「可运行沙箱 / 安全渲染」+「一句话任务、模型徽章、预估成本与主按钮 Fork/复刻」。
- **无封面卡片差异化**：继续强化 ForkCraft 已有优势——用“标题/摘要 + 模型徽章 + 哈希配色/类型图标”替代统一灰图。
- **筛选少而准**：一级按类型（交互应用 / 研报 / 图文），二级按来源模型，默认按最新或复刻数排序，避免照搬重型目录。
- **安全隔离可见化**：在沙箱运行区常驻「沙箱隔离 · 可停止」提示，并强化全屏按钮与一键复制提示词（带参数/来源）。
- **轻互动沉淀价值**：后续可补充「收藏 / 复刻次数 / 来源追溯（Fork 自哪个作品）」。

### 轨道 C：多模型对比实验室、提示词优化与商业化
（对比：LMSYS、OpenRouter、Vercel AI Playground、Dify、PromptLayer）
- **分支续问“锚定模式”三档选择**：`承接全文` / `只承接结论` / `从零重放`。对超过阈值的长文分支默认提示用户使用摘要或剪枝，从根本上解决重复输出长报告的问题。
- **剪枝先预览、后执行**：展示“本分支当前承载 X 字，约 Y tokens”，让用户明确知道删掉了哪些轮次。
- **双账本余额语义**：平台积分（Credits）与自有密钥（BYOK）明确区分；BYOK 模式下显示「走自有密钥，不扣平台积分」，**绝不显示 `0`**。
- **对比字段固定透明**：固定展示模型名、TTFT、总耗时、Token 数、费用与评分来源（LLM 裁判 / 人工）。

---

## 三、建议吸收的改进路线图

### P0：立即修复（体验硬伤 + 安全性）

| # | 改进项 | 状态 | 参考来源 | 落地说明 |
| ---: | --- | --- | --- | --- |
| **P0-0** | **首页三段式响应式侧边栏与流体网格（最高优）** | ✅ 已完成 | CodePen / HF Spaces | 宽屏（`>=1024px`）展开完整侧栏 → 中屏（`640–1023px`）缩为 56px 图标栏（悬停提示 + 可展开抽屉）→ 窄屏（`<640px`）完全隐藏侧栏仅留筛选图标按钮；右侧列表保持最大宽度，缩至单列 `1fr` 后不再挤压 |
| **P0-1** | **补齐 `/api/v1/auth/me` 与 `POST /api/v1/auth/logout`** | ✅ 已完成 | HF Spaces / CodePen / Replit | 后端新增 `Me`/`Logout`，前端刷新自动水合登录态 |
| **P0-2** | **顶栏登录后账户下拉菜单** | ✅ 已完成 | 全平台通用 | 展示昵称/邮箱/积分，提供「我的作品」「账号与密钥」「退出登录」 |
| **P0-3** | **修复 BYOK `balance_after: 0` 误导** | ✅ 已完成 | OpenRouter | 后端返回真实余额；前端 BYOK 模式明确提示「走自有密钥，不扣平台积分」 |
| **P0-4** | **「我的作品」管理页（`/my`）** | ✅ 已完成 | CodePen / Gist / Coze | 新增 `GET/PATCH/DELETE /api/v1/projects` 与 `/my` 筛选/重命名/切可见性/删除 |
| **P0-5** | **递归式 UI/UX 调研与体验闭环（长期必选）** | ✅ 已纳入并持续执行 | 全平台通用 | 每个阶段完成后必须对真实渲染 UI 做递归巡检（样式类完整性、空态、移动端、文案歧义、交互一致性），问题打回 Qoder 修复并复验后再收口 |

### P1：高价值体验提升（直接放大核心差异化）

| # | 改进项 | 状态 | 参考来源 | 落地说明 |
| ---: | --- | --- | --- | --- |
| P1-1 | **分支重放“锚定模式”与 Token 预览条** | ✅ 已完成 | PromptLayer / OpenRouter | `studio/[id].vue` 支持 `承接全文 / 仅保留最近 2 轮 / 从零重放` 与实时 Token 预览 |
| P1-2 | **详情页增强：沙箱全屏 + 隔离标识 + 复制提示词** | ✅ 本轮落地 | CodePen / HF Spaces / Civitai | 舞台工具栏增加「沙箱隔离」与「全屏预览」，用户/System Prompt 轮次增加一键「复制提示词」 |
| P1-3 | **发现页按模型筛选与关键词搜索** | ⏳ 待排期 | FlowGPT / HF Spaces | 在首页筛选栏补充轻量关键词搜索和来源模型下拉 |
| P1-4 | **公开作品一键“复刻到我的实验室”** | ⏳ 待排期 | CodePen Fork / HF Duplicate | 允许登录用户一键 Fork 公开作品到私有草稿并记录来源 |
| P1-5 | **时间轴与只读产物体验递归优化** | ✅ 已完成 | CodePen / 开源编辑器生态 | `System Prompt` 与 `main对话分支` 明确标识、父子链拓扑排序、主实测模型汇总总费用、`展示此对话`/`取消展示此对话` 默认最新项、HTML/Markdown 缩略大标识 + CodeMirror 6 / `md-editor-v3` 只读弹窗、`.fc-textarea`/`.fc-select`/`.fc-btn-sm` 全局补齐 |

### P2：后续迭代（社区与商业化放大）
- 轻互动：收藏 / 点赞 / 复刻计数。
- 会话安全升级：服务端 session 黑名单 / 「退出所有设备」。
- 软删除回收站（7 天可恢复）与更细的战报卡片参数溯源（展示生成时间与采样配置）。

---

## 四、Qoder 5 分钟颗粒度微任务拆解（P1/P2 逐步执行清单）

每个微任务严格限定 **1–2 个文件、5 分钟内可完成并可独立验收**，执行顺序遵循「派发 Qoder → 独立验 diff / 测试 / 构建 → 不合格打回 → 通过后收口」。

| 编号 | 所属级别 | 微任务目标 | 涉及文件 | 验收标准（可自动化/可点击验证） |
| --- | --- | --- | --- | --- |
| `Q-01` | P1-3 | 后端 `GET /api/v1/public/explore` 增加 `q`（标题/摘要模糊搜索）与 `model` 过滤验证 | `backend/internal/repo/public.go` | `go test ./internal/repo/...` 通过；带 `?q=2048` / `?model=deepseek` 精确过滤 |
| `Q-02` | P1-3 | 首页筛选栏新增轻量关键词搜索框（防抖 300ms）与来源模型下拉筛选 | `frontend/pages/index.vue` | 输入关键词/切换模型立即联动列表，无结果时显示清晰空态 |
| `Q-03` | P1-4 | 后端新增 `ForkProject` 仓储方法（复制项目/节点/产物，记录 `forked_from_id`，默认 `private`） | `backend/internal/repo/projects.go` | 单测验证克隆后节点 `parent_id` 重映射正确、可见性固定为 `private` |
| `Q-04` | P1-4 | 后端注册 `POST /api/v1/projects/{id}/fork` 接口（鉴权 + 仅允许公开或本人作品） | `backend/internal/handler/projects.go`、`backend/cmd/api/main.go` | 未登录返回 `401`；他人私有作品返回 `404`；成功返回新 `project_id` |
| `Q-05` | P1-4 | 详情页「Fork 并换模型对比」接入真实 Fork 接口并跳转 `/studio/{newId}` | `frontend/pages/p/[slug].vue` | 登录点击后创建私有副本并进入对比实验室；未登录弹出登录框 |
| `Q-06` | P2 | 详情页展示可溯源标签（「复刻自：原作品标题」链接） | `backend/internal/repo/public.go`、`frontend/pages/p/[slug].vue` | 被 Fork 的公开作品正确显示来源链接，未 Fork 不显示 |
| `Q-07` | P2 | 递归 UI 巡检：检查 `/import`、`/settings`、`/my` 在 `375px` 手机端的溢出与表单对齐 | `frontend/pages/import.vue`、`settings.vue`、`my.vue` | 375px 宽度下无横向滚动条、按钮不换行错位 |
| `Q-08` | P2 | 对比实验室 `studio/[id].vue` 中屏/窄屏下将左侧 `ContextPruner` 改为可折叠抽屉 | `frontend/pages/studio/[id].vue` | `<1024px` 默认折叠，点击图标按钮展开裁剪面板，主对比区保持宽敞 |
| `Q-09` | P2 | 数据库与接口新增「退出所有设备」支持（JWT `token_version` 字段 + 迁移脚本） | `backend/migrations/`、`backend/internal/auth/` | 调用后旧 Cookie 立即返回 `401` |
| `Q-10` | P2 | 战报卡片导出增加生成时间与模型参数摘要，避免过期战报误导 | `frontend/components/BattleCardExporter.vue` | 导出 PNG 右下角含日期与对比槽位说明 |

---

## 五、明确避免的反模式
1. **不要把 `unlisted` 当作严格私有**：确保 `unlisted` 绝不进入 `/explore`、搜索结果或 `sitemap.xml`，且保持 `noindex`。
2. **不要仅在前端清状态假登出**：必须由后端 `POST /api/v1/auth/logout` 清除 `HttpOnly` Cookie。
3. **不要在 BYOK 模式下提示“0 积分”**：避免用户误以为需要充值才能使用自己的 Key。
4. **不要把筛选栏做重**：保持首页清爽，优先让作品本身和沙箱能力说话。

---

*如果你认可，建议下一步直接先落地 **P0 全部四项**（`/auth/me` + `/auth/logout` + 顶栏账户菜单 + `/my` 我的作品管理 + BYOK 余额修复），改动集中、见效最快。*
