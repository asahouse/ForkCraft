<script setup lang="ts">
// 本路由在 nuxt.config.ts 中已配置 ssr: false，为纯客户端 SPA 页面。
// 后续在 SPEC-02 接入双端统一 PII/Secret 正则脱敏高亮与 UCAS v1.0 导入接口。

const rawInput = ref('')
const sourcePlatform = ref('deepseek')
const redactionConfirmed = ref(false)

const platforms = [
  { id: 'deepseek', label: 'DeepSeek 网页版' },
  { id: 'doubao', label: '豆包' },
  { id: 'kimi', label: 'Kimi' },
  { id: 'qwen', label: '通义千问' },
  { id: 'chatgpt', label: 'ChatGPT' },
  { id: 'claude', label: 'Claude' },
  { id: 'manual', label: 'Markdown / UCAS JSON' }
]
</script>

<template>
  <div class="mx-auto max-w-4xl px-4 py-10 sm:px-6 lg:px-8">
    <div class="flex items-center gap-2 text-xs">
      <span class="fc-badge border border-indigo-400/30 bg-indigo-400/10 text-indigo-300">
        纯 SPA 页面 · ssr: false
      </span>
      <span class="text-slate-400">默认导入项目为私有（private）</span>
    </div>
    <h1 class="mt-2 text-2xl font-bold text-white sm:text-3xl">多源对话导入与本地脱敏预览</h1>
    <p class="mt-2 text-sm text-slate-400">
      支持粘贴 Markdown 对话、上传 ChatGPT conversations.json 或接收 Chrome 插件导出的 UCAS v1.0 JSON。
      上传前将在浏览器本地扫描 API Key、手机号、身份证与内网 IP 并提醒一键打码。
    </p>

    <div class="mt-6 fc-glass rounded-2xl p-6 space-y-5">
      <div>
        <label class="block text-xs font-medium text-slate-300">来源平台</label>
        <div class="mt-2 flex flex-wrap gap-2">
          <button
            v-for="p in platforms"
            :key="p.id"
            type="button"
            class="rounded-lg px-3 py-1.5 text-xs transition-colors"
            :class="
              sourcePlatform === p.id
                ? 'bg-cyan-400 font-semibold text-slate-950'
                : 'border border-slate-700 bg-slate-900/70 text-slate-300 hover:border-slate-500'
            "
            @click="sourcePlatform = p.id"
          >
            {{ p.label }}
          </button>
        </div>
      </div>

      <div>
        <label for="ucas-input" class="block text-xs font-medium text-slate-300">
          粘贴对话内容或 UCAS v1.0 JSON
        </label>
        <textarea
          id="ucas-input"
          v-model="rawInput"
          rows="10"
          placeholder="在此粘贴 User:/Assistant: 对话记录或标准 UCAS JSON（本地脱敏引擎将在 SPEC-02 接入）..."
          class="mt-2 w-full rounded-xl border border-slate-700 bg-slate-950/90 p-3.5 font-mono text-xs text-slate-100 placeholder:text-slate-600 focus:border-cyan-400 focus:outline-none"
        ></textarea>
      </div>

      <label class="flex items-start gap-2.5 text-xs text-slate-300">
        <input
          v-model="redactionConfirmed"
          type="checkbox"
          class="mt-0.5 h-4 w-4 rounded border-slate-600 bg-slate-900 accent-cyan-400"
        />
        <span>
          我确认已检查并脱敏对话中的密钥（API Key / Token）与个人隐私信息。导入后项目默认为私有，公开前还将经过 Go 服务端二次扫描与内容安全审核。
        </span>
      </label>

      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-800 pt-4">
        <NuxtLink to="/studio/demo" class="text-xs text-cyan-300 hover:underline">
          先体验演示工作台 →
        </NuxtLink>
        <button
          type="button"
          disabled
          class="cursor-not-allowed rounded-xl bg-cyan-400/40 px-5 py-2 text-xs font-semibold text-slate-950"
          title="将在 SPEC-02 接入 POST /api/v1/import/ucas 后启用"
        >
          扫描脱敏并导入（占位骨架）
        </button>
      </div>
    </div>
  </div>
</template>
