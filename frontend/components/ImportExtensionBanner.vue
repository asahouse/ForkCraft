<script setup lang="ts">
// 模块职责：浏览器采集插件引导横幅——展示支持的对话平台清单、三步安装指引，并提供扩展管理页地址的一键复制。
// 渲染模式：用于 /import/** 工作台（SPA）；网络请求只在 onMounted 发起，SSR 阶段无副作用。
// 关键数据流：props.apiBase 输入；无 emits；平台列表来自 Go 公开接口 /v1/public/extension/adapters，
//   失败/超时静默回退到静态兜底列表，横幅永远完整可用。
import { getModelIconUrl } from '~/utils/models'

const props = withDefaults(
  defineProps<{
    apiBase?: string
  }>(),
  {
    apiBase: '/api'
  }
)

interface ExtensionPlatform {
  platform: string
  label: string
}

interface AdaptersEnvelope {
  code?: number
  data?: {
    platforms?: { platform?: string; label?: string }[] | null
  } | null
}

// 静态兜底平台列表：接口不可用时首屏也能完整展示六个支持平台，避免横幅出现空态。
const FALLBACK_PLATFORMS: ExtensionPlatform[] = [
  { platform: 'deepseek', label: 'DeepSeek' },
  { platform: 'doubao', label: '豆包' },
  { platform: 'kimi', label: 'Kimi' },
  { platform: 'qwen', label: '通义千问' },
  { platform: 'chatgpt', label: 'ChatGPT' },
  { platform: 'claude', label: 'Claude' }
]

const KNOWN_LABELS = new Map(FALLBACK_PLATFORMS.map((item) => [item.platform, item.label]))
const ADAPTERS_TIMEOUT_MS = 6000
// chrome:// 协议地址被浏览器禁止从网页直接跳转（安全限制），只能复制后由用户粘贴到地址栏——
// 这就是下方「复制地址」按钮存在的原因。
const EXTENSIONS_URL = 'chrome://extensions'

const platforms = ref<ExtensionPlatform[]>([...FALLBACK_PLATFORMS])
const guideOpen = ref(false)
const copied = ref(false)

// 两个待清理资源的句柄：在途请求的 AbortController 与「已复制」文案的复位定时器，卸载时统一释放。
let adaptersController: AbortController | null = null
let copyTimer: ReturnType<typeof setTimeout> | null = null

const resolvedApiBase = computed(() => (props.apiBase || '/api').replace(/\/+$/, ''))

// 后端列表清洗：仅信封 code===0 才采信；platform 统一小写去重；
// 已知平台强制用本地统一文案（保证展示口径一致），未知平台回退后端 label 或 platform id；
// 清洗后为空则整体回退静态列表——任何异常输入都不会让横幅缺内容。
function normalizePlatforms(payload: AdaptersEnvelope | null): ExtensionPlatform[] {
  const list = payload?.code === 0 ? payload.data?.platforms : null
  if (!Array.isArray(list)) return [...FALLBACK_PLATFORMS]
  const seen = new Set<string>()
  const result: ExtensionPlatform[] = []
  for (const item of list) {
    const platform = typeof item?.platform === 'string' ? item.platform.trim().toLowerCase() : ''
    if (!platform || seen.has(platform)) continue
    seen.add(platform)
    const label =
      KNOWN_LABELS.get(platform) ||
      (typeof item?.label === 'string' && item.label.trim() ? item.label.trim() : platform)
    result.push({ platform, label })
  }
  return result.length > 0 ? result : [...FALLBACK_PLATFORMS]
}

// 拉取平台适配器列表：AbortController + 6 秒超时兜底；失败/超时静默保留兜底列表（不打扰用户），
// finally 中必清超时定时器，成功路径也不残留。
async function loadAdapters() {
  adaptersController = new AbortController()
  const timer = setTimeout(() => adaptersController?.abort(), ADAPTERS_TIMEOUT_MS)
  try {
    const response = await fetch(`${resolvedApiBase.value}/v1/public/extension/adapters`, {
      signal: adaptersController.signal,
      headers: { Accept: 'application/json' }
    })
    if (!response.ok) return
    const body = (await response.json()) as AdaptersEnvelope
    platforms.value = normalizePlatforms(body)
  } catch {
    // 网络失败或超时：保留 6 个平台的静态兜底列表
  } finally {
    clearTimeout(timer)
  }
}

// 复制成功反馈 1.8 秒后自动复位；重复点击先清旧定时器再重开，避免旧定时器提前把新反馈复位。
// 剪贴板 API 失败（无权限/非安全上下文）时不显示「已复制」，不误导用户。
async function copyExtensionsUrl() {
  try {
    await navigator.clipboard.writeText(EXTENSIONS_URL)
    copied.value = true
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copied.value = false
    }, 1800)
  } catch {
    copied.value = false
  }
}

onMounted(() => {
  void loadAdapters()
})

// 卸载清理：中止在途请求（防止卸载后继续 setState）+ 清掉复制反馈定时器，杜绝泄漏。
onBeforeUnmount(() => {
  adaptersController?.abort()
  if (copyTimer) clearTimeout(copyTimer)
})
</script>

<template>
  <section class="fc-card min-w-0 rounded-[8px] border-black/[0.08] p-4 sm:p-5" aria-label="浏览器采集插件">
    <div class="flex flex-wrap items-center gap-x-3 gap-y-2">
      <div class="flex min-w-0 flex-1 items-center gap-2.5">
        <span
          class="flex h-9 w-9 shrink-0 items-center justify-center rounded-[8px] bg-[#FFF1F2] text-[#E5484D]"
          aria-hidden="true"
        >
          <svg
            width="18"
            height="18"
            viewBox="0 0 24 24"
            fill="none"
            stroke="currentColor"
            stroke-width="1.8"
            stroke-linecap="round"
            stroke-linejoin="round"
          >
            <path d="M10 3.5a2 2 0 0 1 4 0V5h3a2 2 0 0 1 2 2v3h1.5a2 2 0 0 1 0 4H19v3a2 2 0 0 1-2 2h-3v-1.5a2 2 0 0 0-4 0V19H7a2 2 0 0 1-2-2v-3H3.5a2 2 0 0 1 0-4H5V7a2 2 0 0 1 2-2h3z" />
          </svg>
        </span>
        <div class="min-w-0">
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <h2 class="text-sm font-bold leading-snug text-[#18181B]">浏览器采集插件</h2>
            <span class="fc-badge shrink-0 bg-[#F2F1ED] font-medium text-[#52525B]">MV3 · 仅本地脱敏</span>
          </div>
        </div>
      </div>

      <button
        type="button"
        class="fc-btn fc-btn-secondary fc-btn-sm shrink-0"
        :aria-expanded="guideOpen"
        aria-controls="fc-extension-guide"
        @click="guideOpen = !guideOpen"
      >
        安装指引
        <svg
          width="12"
          height="12"
          viewBox="0 0 16 16"
          fill="none"
          stroke="currentColor"
          stroke-width="1.8"
          stroke-linecap="round"
          stroke-linejoin="round"
          class="transition-transform duration-150"
          :class="guideOpen ? 'rotate-180' : ''"
          aria-hidden="true"
        >
          <path d="m4 6 4 4 4-4" />
        </svg>
      </button>
    </div>

    <p class="mt-2.5 text-xs leading-relaxed text-[#52525B]">
      在以下 AI 对话网页中一键采集当前对话并直达本页完成脱敏上传：
    </p>

    <ul class="mt-2.5 flex flex-wrap gap-1.5" aria-label="支持的对话平台">
      <li
        v-for="item in platforms"
        :key="item.platform"
        class="inline-flex min-w-0 max-w-full items-center gap-1.5 rounded-full border border-black/[0.08] bg-[#FAF9F6] px-2.5 py-1"
      >
        <img
          :src="getModelIconUrl(item.platform)"
          alt=""
          width="14"
          height="14"
          class="h-3.5 w-3.5 shrink-0"
          loading="lazy"
        />
        <span class="truncate text-[11px] font-semibold leading-none text-[#18181B]">{{ item.label }}</span>
      </li>
    </ul>

    <div
      v-if="guideOpen"
      id="fc-extension-guide"
      class="fc-subpanel mt-3.5 rounded-[8px] p-3.5 sm:p-4"
      role="region"
      aria-label="插件安装与使用指引"
    >
      <ol class="space-y-3">
        <li class="flex items-start gap-2.5">
          <span
            class="fc-num mt-px flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-[#FFF1F2] text-[11px] font-bold text-[#E5484D]"
            aria-hidden="true"
          >1</span>
          <div class="min-w-0 flex-1">
            <p class="text-xs leading-relaxed text-[#52525B]">
              打开 Chrome / Edge 地址栏访问
              <code class="mx-0.5 inline-block max-w-full break-all rounded-[4px] border border-black/[0.08] bg-white px-1.5 py-0.5 align-baseline font-mono text-[11px] text-[#18181B]">chrome://extensions</code>
              （或
              <code class="mx-0.5 inline-block max-w-full break-all rounded-[4px] border border-black/[0.08] bg-white px-1.5 py-0.5 align-baseline font-mono text-[11px] text-[#18181B]">edge://extensions</code>），打开右上角「开发者模式」。
            </p>
            <button
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm mt-1.5"
              :aria-label="copied ? '已复制 chrome://extensions' : '复制 chrome://extensions 地址'"
              @click="copyExtensionsUrl"
            >
              <svg
                v-if="copied"
                width="12"
                height="12"
                viewBox="0 0 16 16"
                fill="none"
                stroke="currentColor"
                stroke-width="2.2"
                stroke-linecap="round"
                stroke-linejoin="round"
                class="text-[#15803D]"
                aria-hidden="true"
              >
                <path d="M3.5 8.5 6.5 11.5 12.5 4.5" />
              </svg>
              <svg
                v-else
                width="12"
                height="12"
                viewBox="0 0 24 24"
                fill="none"
                stroke="currentColor"
                stroke-width="1.8"
                stroke-linecap="round"
                stroke-linejoin="round"
                aria-hidden="true"
              >
                <rect x="9" y="9" width="12" height="12" rx="2" />
                <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
              </svg>
              <span :class="copied ? 'text-[#15803D]' : ''" aria-live="polite">{{ copied ? '已复制' : '复制地址' }}</span>
            </button>
          </div>
        </li>
        <li class="flex items-start gap-2.5">
          <span
            class="fc-num mt-px flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-[#FFF1F2] text-[11px] font-bold text-[#E5484D]"
            aria-hidden="true"
          >2</span>
          <p class="min-w-0 flex-1 text-xs leading-relaxed text-[#52525B]">
            点击「加载已解压的扩展程序」，选择本项目仓库中的
            <code class="mx-0.5 inline-block max-w-full break-all rounded-[4px] border border-black/[0.08] bg-white px-1.5 py-0.5 align-baseline font-mono text-[11px] text-[#18181B]">extension/</code>
            目录（无需账号与云端权限）。
          </p>
        </li>
        <li class="flex items-start gap-2.5">
          <span
            class="fc-num mt-px flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-[#FFF1F2] text-[11px] font-bold text-[#E5484D]"
            aria-hidden="true"
          >3</span>
          <p class="min-w-0 flex-1 text-xs leading-relaxed text-[#52525B]">
            打开任意支持的 AI 对话页，点击浏览器工具栏「ForkCraft 采集当前对话」，在本地完成脱敏后会自动带回本页进入第 2 步。
          </p>
        </li>
      </ol>
    </div>
  </section>
</template>