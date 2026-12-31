# ForkCraft Chrome 采集插件（Manifest V3）

开源、最小权限的对话采集插件：在 **DeepSeek / 豆包 / Kimi / 通义千问 / ChatGPT / Claude** 网页端一键抓取 User/Assistant 轮次，本地完成 7 类敏感信息脱敏，组装为合法的 **UCAS v1.0 JSON**，复制或打开主站导入页。

## 目录结构

```
extension/
├── manifest.json        # Manifest V3，仅申请 activeTab / storage / scripting
└── src/
    ├── adapters.js      # 6 大平台默认 CSS Selector + 24 小时缓存热更新
    ├── redactor.js      # 与 Go 后端 / Nuxt 前端一致的 7 类脱敏正则
    ├── content.js       # 轮次提取、代码块识别、UCAS v1.0 组装
    ├── popup.html       # 浅色弹窗 UI
    └── popup.js         # 提取 → 命中统计 → 一键打码 → 复制/打开导入页
```

## 权限与安全设计

- `manifest.json` 仅声明 `activeTab`、`storage`、`scripting`，**不申请 `<all_urls>` 或任何 host 权限**。
- 只有在用户点击弹窗按钮时，才通过 `chrome.scripting.executeScript` 向当前激活标签页注入采集脚本。
- 采集脚本仅使用 `textContent` / 文本节点遍历读取页面，绝不使用 `innerHTML` 拼接网页文本。
- 所有脱敏均在本地浏览器完成；API Key 等敏感信息不会上传到任何服务器。

## 本地加载调试

1. 在 Chrome 地址栏打开 `chrome://extensions/`。
2. 打开右上角「开发者模式」。
3. 点击「加载已解压的扩展程序」，选择本仓库的 `extension/` 目录（`manifest.json` 所在目录）。
4. 打开任一支持的对话页面（例如 `https://chat.deepseek.com/`），等待对话加载完成。
5. 点击浏览器工具栏的 ForkCraft 图标：
   - 点击「提取当前对话」，弹窗展示对话轮次、产物数量与脱敏命中统计；
   - 点击「一键打码」，本地替换所有命中的密钥 / 隐私信息；
   - 点击「复制 UCAS JSON」或「打开导入页」（同时写入剪贴板，若内容较小也会通过 URL hash 自动带入导入页）。
6. 无需重新加载插件即可关闭弹窗再次使用；若平台改版导致选择器失效，可在弹窗中修改「主站地址」后点击「刷新适配器配置」拉取最新配置（缓存 24 小时，失败自动回退内置默认配置）。

## 热更新适配器接口

- 接口：`GET /api/v1/public/extension/adapters`
- 返回：`schema_version`、`updated_at`、`cache_ttl_hours` 与 6 个平台的 `domains` / `default_model` / `selectors`。
- 插件启动时优先读取本地缓存（24 小时内直接复用），过期后尝试拉取远端配置并回写 `chrome.storage.local`；网络不可用或受 CORS 限制时回退到过期缓存或内置默认 Selector。

## 支持的产物识别

- `html`：`` ```html `` / `` ```htm `` 代码块，且满足完整 HTML 结构或脚本 + 容器结构、体积不超过 512KB。
- `svg`：`` ```svg `` / `` ```xml `` 代码块，根节点为 `<svg` 且以 `</svg>` 闭合。
- `mermaid`：`` ```mermaid `` 代码块非空即可提取。
- 其余对话自动归类为 `doc_report`。

## 语法校验

```bash
node --check extension/src/adapters.js
node --check extension/src/redactor.js
node --check extension/src/content.js
node --check extension/src/popup.js
```
