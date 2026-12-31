<script setup lang="ts">
// 本路由在 nuxt.config.ts 中已配置 ssr: false，为纯客户端 SPA 页面。
// 安全铁律：BYOK API Key 仅保存在当前浏览器 localStorage 中，严禁发送给 Nuxt 服务端存储，
// 也绝不写入 Go 数据库、Redis 或任何级别的日志。

const STORAGE_KEY = 'forkcraft_byok_config_v1'

const providerPresets = [
  { name: '硅基流动 (SiliconFlow)', baseUrl: 'https://api.siliconflow.cn/v1' },
  { name: '阿里云百炼 (DashScope)', baseUrl: 'https://dashscope.aliyuncs.com/compatible-mode/v1' },
  { name: '火山方舟 (Volcengine)', baseUrl: 'https://ark.cn-beijing.volces.com/api/v3' },
  { name: 'DeepSeek 官方', baseUrl: 'https://api.deepseek.com/v1' }
]

const baseUrl = ref('https://api.siliconflow.cn/v1')
const apiKey = ref('')
const modelName = ref('deepseek-ai/DeepSeek-V3')
const saveNotice = ref('')

onMounted(() => {
  try {
    const raw = window.localStorage.getItem(STORAGE_KEY)
    if (raw) {
      const parsed = JSON.parse(raw)
      if (parsed.baseUrl) baseUrl.value = parsed.baseUrl
      if (parsed.apiKey) apiKey.value = parsed.apiKey
      if (parsed.modelName) modelName.value = parsed.modelName
    }
  } catch {
    // 忽略本地解析异常
  }
})

function saveLocalConfig() {
  try {
    window.localStorage.setItem(
      STORAGE_KEY,
      JSON.stringify({
        baseUrl: baseUrl.value.trim(),
        apiKey: apiKey.value.trim(),
        modelName: modelName.value.trim()
      })
    )
    saveNotice.value = '已保存至当前浏览器 localStorage（未上传至任何服务器）'
  } catch {
    saveNotice.value = '浏览器存储不可用，请检查隐私模式设置'
  }
}

function clearLocalConfig() {
  window.localStorage.removeItem(STORAGE_KEY)
  apiKey.value = ''
  saveNotice.value = '已清空本地保存的 BYOK 配置'
}
</script>

<template>
  <div class="mx-auto max-w-3xl px-4 py-10 sm:px-6 lg:px-8">
    <div class="flex items-center gap-2 text-xs">
      <span class="fc-badge border border-indigo-400/30 bg-indigo-400/10 text-indigo-300">
        纯 SPA 页面 · ssr: false
      </span>
      <span class="fc-badge border border-emerald-400/30 bg-emerald-400/10 text-emerald-300">
        零服务端存储
      </span>
    </div>
    <h1 class="mt-2 text-2xl font-bold text-white sm:text-3xl">BYOK 密钥与本地偏好设置</h1>

    <!-- 隐私安全承诺卡片 -->
    <div class="mt-5 rounded-2xl border border-emerald-400/25 bg-emerald-400/5 p-4 text-xs leading-relaxed text-emerald-100/90">
      <p class="font-semibold text-emerald-300">BYOK 零存储零日志承诺</p>
      <p class="mt-1">
        您填写的 API Key <strong>仅保存在本地浏览器 <code class="rounded bg-slate-900/70 px-1.5 py-0.5 font-mono">localStorage</code> 中</strong>。
        发起并发对比时，前端仅通过瞬态请求头（<code class="rounded bg-slate-900/70 px-1.5 py-0.5 font-mono">X-BYOK-Config</code>）透传给 Go 后端代理；
        服务端严禁将密钥写入数据库、Redis、磁盘文件或任何级别日志。
      </p>
    </div>

    <!-- 本地配置表单 -->
    <div class="mt-6 fc-glass rounded-2xl p-6 space-y-5">
      <div>
        <span class="block text-xs font-medium text-slate-300">国内常用兼容 OpenAI 协议平台快捷填入</span>
        <div class="mt-2 flex flex-wrap gap-2">
          <button
            v-for="preset in providerPresets"
            :key="preset.name"
            type="button"
            class="rounded-lg border border-slate-700 bg-slate-900/70 px-3 py-1.5 text-xs text-slate-300 hover:border-cyan-400/40 hover:text-cyan-200 transition-colors"
            @click="baseUrl = preset.baseUrl"
          >
            {{ preset.name }}
          </button>
        </div>
      </div>

      <div>
        <label for="byok-base-url" class="block text-xs font-medium text-slate-300">API Base URL</label>
        <input
          id="byok-base-url"
          v-model="baseUrl"
          type="url"
          placeholder="https://api.siliconflow.cn/v1"
          class="mt-1.5 w-full rounded-xl border border-slate-700 bg-slate-950/90 px-3.5 py-2.5 font-mono text-xs text-slate-100 focus:border-cyan-400 focus:outline-none"
        />
      </div>

      <div>
        <label for="byok-model" class="block text-xs font-medium text-slate-300">默认模型名称</label>
        <input
          id="byok-model"
          v-model="modelName"
          type="text"
          placeholder="deepseek-ai/DeepSeek-V3"
          class="mt-1.5 w-full rounded-xl border border-slate-700 bg-slate-950/90 px-3.5 py-2.5 font-mono text-xs text-slate-100 focus:border-cyan-400 focus:outline-none"
        />
      </div>

      <div>
        <label for="byok-key" class="block text-xs font-medium text-slate-300">API Key（仅存于本机浏览器）</label>
        <input
          id="byok-key"
          v-model="apiKey"
          type="password"
          autocomplete="off"
          placeholder="sk-..."
          class="mt-1.5 w-full rounded-xl border border-slate-700 bg-slate-950/90 px-3.5 py-2.5 font-mono text-xs text-slate-100 focus:border-cyan-400 focus:outline-none"
        />
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-slate-800 pt-4">
        <button
          type="button"
          class="rounded-lg border border-slate-700 px-3.5 py-2 text-xs text-slate-300 hover:border-rose-400/50 hover:text-rose-300 transition-colors"
          @click="clearLocalConfig"
        >
          清空本地密钥
        </button>

        <div class="flex items-center gap-3">
          <span v-if="saveNotice" class="text-xs text-emerald-300">{{ saveNotice }}</span>
          <button
            type="button"
            class="rounded-xl bg-cyan-400 px-4 py-2 text-xs font-semibold text-slate-950 hover:bg-cyan-300 transition-colors"
            @click="saveLocalConfig"
          >
            仅保存至本地浏览器
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
