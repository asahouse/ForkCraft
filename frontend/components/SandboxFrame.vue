<script setup lang="ts">
// 模块职责：用户 HTML 产物唯一的在线运行容器——带桌面/手机视口切换与「重跑」能力的沙盒 iframe 预览框。
// 渲染模式：SSR 展示页（/p/**）与 SPA 工作台共用；脚本仅用 ref/computed/watch，不直接访问浏览器 API，SSR 安全。
// 关键数据流：props 输入 src（沙盒域 URL）/srcdoc（内置演示 HTML）/initialViewport 等；无 emits，
//   通过 defineExpose 暴露 reload/setViewport 供父组件以模板 ref 调用。
// 安全边界（本组件存在的核心理由）：
//   1. 真实产物必须经 src 指向与主站完全不同根域名的独立沙盒服务，跨域名物理隔离是第一道防线；
//   2. iframe 的 sandbox 白名单只放行脚本执行、表单提交与弹窗，绝不授予同源权限——
//      一旦授予，产物脚本会被浏览器视为与主站同源，可直接读取主站 cookie、localStorage（含 BYOK Key），
//      跨域隔离即被完全击穿，因此该权限在任何情况下都不得加入；
//   3. referrerpolicy 设为 no-referrer，避免主站页面地址经 Referer 泄漏给产物内的第三方资源。
type ViewportMode = 'desktop' | 'mobile'

const props = withDefaults(
  defineProps<{
    src: string
    srcdoc?: string
    title?: string
    caption?: string
    initialViewport?: ViewportMode
  }>(),
  {
    srcdoc: '',
    title: 'ForkCraft 作品在线预览',
    caption: '',
    initialViewport: 'desktop'
  }
)

const viewportMode = ref<ViewportMode>(props.initialViewport)
const reloadSeed = ref(0)

// 两条互斥加载路径：src 优先——真实作品一律走远程沙盒域名（模板中对应更完整的 sandbox 白名单）；
// 仅当没有远程地址时才用 srcdoc 渲染内置演示 HTML（demo 路径，模板中白名单收紧为只允许脚本）。
// 两者都为空时模板显示「暂无预览」占位，绝不降级为直接注入主站 DOM。
const hasRemoteSrc = computed(() => Boolean(props.src && props.src.trim()))
const hasSrcdoc = computed(() => !hasRemoteSrc.value && Boolean(props.srcdoc && props.srcdoc.trim()))

// 「重跑」实现：给 URL 追加递增的 _r 查询参数破缓存；已有查询串时用 & 拼接，避免产生第二个 ?。
const frameSrc = computed(() => {
  if (!hasRemoteSrc.value) return ''
  if (reloadSeed.value === 0) return props.src
  const separator = props.src.includes('?') ? '&' : '?'
  return `${props.src}${separator}_r=${reloadSeed.value}`
})

// key 变化让 Vue 销毁并重建 iframe 节点，实现彻底重载（srcdoc 没有 URL 可加参数，只能靠 key 重建）。
const frameKey = computed(() => (hasRemoteSrc.value ? frameSrc.value : `srcdoc-${reloadSeed.value}`))

function setViewport(mode: ViewportMode) {
  viewportMode.value = mode
}

function reload() {
  reloadSeed.value += 1
}

// 内容源切换（换作品/换版本）时把重跑计数归零，避免旧 _r 参数残留在新 URL 上。
watch(
  () => [props.src, props.srcdoc],
  () => {
    reloadSeed.value = 0
  }
)

// 显式暴露命令式接口：父组件（如工作台）可在生成完成后调用 reload() 强制刷新产物。
defineExpose({ reload, setViewport })
</script>

<template>
  <section class="fc-sandbox w-full max-w-full overflow-x-hidden rounded-[6px] border border-black/[0.08] bg-white">
    <div class="flex flex-wrap items-center justify-between gap-2 border-b border-black/[0.07] bg-[#FAF9F6] px-3 py-2">
      <div class="flex min-w-0 items-center gap-2 text-xs">
        <span class="h-2 w-2 shrink-0 rounded-full bg-[#16A34A]"></span>
        <span class="font-semibold text-[#18181B]">在线运行</span>
        <span v-if="caption" class="fc-num truncate text-[#8A8A93]">{{ caption }}</span>
      </div>

      <div class="flex items-center gap-1.5 text-xs">
        <button
          type="button"
          class="fc-sandbox-btn"
          :class="viewportMode === 'desktop' ? 'fc-sandbox-btn-active' : ''"
          :aria-pressed="viewportMode === 'desktop'"
          @click="setViewport('desktop')"
        >
          桌面
        </button>
        <button
          type="button"
          class="fc-sandbox-btn"
          :class="viewportMode === 'mobile' ? 'fc-sandbox-btn-active' : ''"
          :aria-pressed="viewportMode === 'mobile'"
          @click="setViewport('mobile')"
        >
          手机
        </button>
        <button
          type="button"
          class="fc-sandbox-btn border-[#DCDAD4] text-[#52525B] hover:border-[#C7C4BC] hover:text-[#18181B]"
          @click="reload"
        >
          重跑
        </button>
      </div>
    </div>

    <div class="flex w-full max-w-full justify-center overflow-x-hidden bg-[#F7F6F3] p-3 sm:p-4">
      <div
        v-if="hasRemoteSrc || hasSrcdoc"
        class="max-w-full overflow-hidden bg-white transition-all duration-200"
        :class="viewportMode === 'mobile'
          ? 'rounded-[14px] border border-black/[0.14] shadow-[0_6px_24px_rgba(24,24,27,0.1)] ring-4 ring-black/[0.04]'
          : 'w-full rounded-[6px] border border-black/[0.08]'"
        :style="viewportMode === 'mobile'
          ? { width: '375px', maxWidth: 'min(100%, calc(100vw - 2rem))', height: '620px' }
          : { width: '100%', height: '480px' }"
      >
        <iframe
          v-if="hasRemoteSrc"
          :key="frameKey"
          :src="frameSrc"
          :title="title"
          sandbox="allow-scripts allow-forms allow-popups"
          referrerpolicy="no-referrer"
          class="h-full w-full border-0 bg-white"
        ></iframe>
        <iframe
          v-else
          :key="frameKey"
          :srcdoc="props.srcdoc"
          :title="title"
          sandbox="allow-scripts"
          referrerpolicy="no-referrer"
          class="h-full w-full border-0 bg-white"
        ></iframe>
      </div>
      <div
        v-else
        class="flex h-[240px] w-full items-center justify-center rounded-[3px] border border-dashed border-[#DADADA] bg-white px-4 text-center text-xs text-[#858585]"
      >
        暂无可在线运行的预览版本
      </div>
    </div>
  </section>
</template>

<style scoped>
.fc-sandbox-btn {
  border: 1px solid transparent;
  border-radius: 6px;
  padding: 3px 9px;
  font-size: 12px;
  font-weight: 600;
  line-height: 1.5;
  background: transparent;
  color: #52525b;
  cursor: pointer;
  transition: background-color 0.15s ease, color 0.15s ease, border-color 0.15s ease;
}

.fc-sandbox-btn:hover {
  background: #eceae4;
  color: #18181b;
}

.fc-sandbox-btn-active {
  background: #18181b;
  color: #ffffff;
}

.fc-sandbox-btn-active:hover {
  background: #18181b;
  color: #ffffff;
}
</style>
