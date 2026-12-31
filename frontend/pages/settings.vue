<script setup lang="ts">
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
    saveNotice.value = '已保存到当前浏览器（不会上传至服务器）'
  } catch {
    saveNotice.value = '浏览器本地存储不可用，请检查隐私模式设置'
  }
}

function clearLocalConfig() {
  window.localStorage.removeItem(STORAGE_KEY)
  apiKey.value = ''
  saveNotice.value = '已清空本地保存的密钥配置'
}
</script>

<template>
  <div class="mx-auto max-w-3xl px-4 py-10 sm:px-6 lg:px-8">
    <h1 class="text-2xl font-bold text-[#222222] sm:text-3xl">账号与密钥设置</h1>
    <p class="mt-2 text-sm text-[#606060]">
      填写你自己的模型服务密钥，可在对比实验中使用个人额度；密钥只保存在当前浏览器本地。
    </p>

    <div class="mt-5 rounded-[3px] border border-[#BFE3CB] bg-[#F0FAF3] p-4 text-xs leading-relaxed text-[#166534]">
      <p class="font-semibold">本地密钥安全说明</p>
      <p class="mt-1">
        您填写的 API Key <strong>仅保存在当前浏览器本地</strong>，不会上传到服务器保存，也不会写入任何访问日志。
        发起对比时仅在当次请求中临时使用，清空本地密钥后立即失效。
      </p>
    </div>

    <div class="fc-card mt-6 space-y-5 p-6">
      <div>
        <span class="block text-xs font-medium text-[#222222]">常用平台快捷填入</span>
        <div class="mt-2 flex flex-wrap gap-2">
          <button
            v-for="preset in providerPresets"
            :key="preset.name"
            type="button"
            class="rounded-[3px] border border-[#DADADA] bg-white px-3 py-1.5 text-xs text-[#606060] transition-colors hover:border-[#FA5C5C] hover:text-[#FA5C5C]"
            @click="baseUrl = preset.baseUrl"
          >
            {{ preset.name }}
          </button>
        </div>
      </div>

      <div>
        <label for="byok-base-url" class="mb-1.5 block text-xs font-medium text-[#222222]">API 地址</label>
        <input
          id="byok-base-url"
          v-model="baseUrl"
          type="url"
          placeholder="https://api.siliconflow.cn/v1"
          class="fc-input font-mono text-xs"
        />
      </div>

      <div>
        <label for="byok-model" class="mb-1.5 block text-xs font-medium text-[#222222]">默认模型名称</label>
        <input
          id="byok-model"
          v-model="modelName"
          type="text"
          placeholder="deepseek-ai/DeepSeek-V3"
          class="fc-input font-mono text-xs"
        />
      </div>

      <div>
        <label for="byok-key" class="mb-1.5 block text-xs font-medium text-[#222222]">API Key（仅保存在本机浏览器）</label>
        <input
          id="byok-key"
          v-model="apiKey"
          type="password"
          autocomplete="off"
          placeholder="请输入你的 API Key"
          class="fc-input font-mono text-xs"
        />
      </div>

      <div class="flex flex-wrap items-center justify-between gap-3 border-t border-[#E8E8E8] pt-4">
        <button type="button" class="fc-btn fc-btn-secondary px-3.5 py-2 text-xs" @click="clearLocalConfig">
          清空本地密钥
        </button>

        <div class="flex items-center gap-3">
          <span v-if="saveNotice" class="text-xs text-[#16A34A]">{{ saveNotice }}</span>
          <button type="button" class="fc-btn fc-btn-primary px-4 py-2 text-xs" @click="saveLocalConfig">
            仅保存到本地浏览器
          </button>
        </div>
      </div>
    </div>
  </div>
</template>
