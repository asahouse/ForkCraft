<script lang="ts">
// 类型再导出：studio 页面通过 `import type { BattleCardModel } from '~/components/BattleCardExporter.vue'`
// 引用契约类型；实现已抽到 utils/battleCardCanvas.ts，这里保持旧导入路径可用。
export type { BattleCardModel, BattleCardDimensions, BattleCardFormat } from '~/utils/battleCardCanvas'
</script>

<script setup lang="ts">
// 模块职责：对比战报长图导出弹窗——管理 dialog 生命周期、画幅切换与 PNG 下载；
//   全部 Canvas 绘制管线（品牌头/模型卡/二维码/两种整版布局）位于 utils/battleCardCanvas.ts。
// 渲染模式：绘制只发生在客户端（onMounted / watch 打开后），SSR 阶段零 DOM 访问，无 hydration 风险。
// 关键数据流：props open/title/models/shareUrl → 派生 BattleCardRenderInput 快照 →
//   watch 触发 render() 重设 canvas 物理尺寸 → drawVerticalCard/drawHorizontalCard → downloadPng() toBlob 下载。
// 安全边界：全程本地生成，不向服务端上传任何数据；画布不加载外部图片/字体，永不被跨域内容污染。
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import {
  buildBattleCardQrMatrix,
  drawHorizontalCard,
  drawVerticalCard,
  type BattleCardFormat,
  type BattleCardModel,
  type BattleCardRenderInput
} from '~/utils/battleCardCanvas'

// ==================== 1. Props / Emits / 常量 ====================
const props = withDefaults(
  defineProps<{
    open: boolean
    title?: string
    models?: BattleCardModel[]
    shareUrl?: string
  }>(),
  {
    title: '未命名对话作品',
    models: () => [],
    shareUrl: ''
  }
)

const emit = defineEmits<{
  (e: 'close'): void
}>()

const FORMATS: Array<{ key: BattleCardFormat; label: string; size: string }> = [
  { key: '3:4', label: '3:4 竖版', size: '1080×1440' },
  { key: '16:9', label: '16:9 横版', size: '1920×1080' }
]

// ==================== 2. 派生状态与绘制输入快照 ====================
const dialogRef = ref<HTMLDialogElement | null>(null)
const canvasRef = ref<HTMLCanvasElement | null>(null)
const format = ref<BattleCardFormat>('3:4')
const exportError = ref('')
let downOutside = false

// 最多导出 3 路模型，与工作台并排上限一致，保证版面不被挤压。
const exportModels = computed(() => props.models.slice(0, 3))
const displayTitle = computed(() => (props.title || '').trim() || '未命名对话作品')
const todayLabel = computed(() => {
  const now = new Date()
  const y = now.getFullYear()
  const m = String(now.getMonth() + 1).padStart(2, '0')
  const d = String(now.getDate()).padStart(2, '0')
  return `${y}-${m}-${d}`
})

// 二维码是纯本地布尔矩阵逐格 fillRect 绘制（M → L → 站点首页逐级降级），
// 整张图不加载任何外部图片——这是画布保持「干净」、toBlob 不会因污染被浏览器拒绝的关键前提。
const renderInput = computed<BattleCardRenderInput>(() => ({
  title: displayTitle.value,
  models: exportModels.value,
  shareUrl: (props.shareUrl || '').trim(),
  dateLabel: todayLabel.value,
  qrMatrix: buildBattleCardQrMatrix(props.shareUrl)
}))

// ==================== 3. 渲染入口与 PNG 导出 ====================
// 重设 canvas.width/height 会同时清空画布并重置绘图状态，因此 render 天然幂等，
// 反复切换画幅/数据重绘不会叠加残影；模板中 CSS 只缩放显示尺寸，物理分辨率始终足额。
function render() {
  const canvas = canvasRef.value
  if (!canvas) return
  const ctx = canvas.getContext('2d')
  if (!ctx) {
    exportError.value = '当前浏览器不支持 Canvas 2D 绘图。'
    return
  }
  if (format.value === '3:4') {
    canvas.width = 1080
    canvas.height = 1440
    drawVerticalCard(ctx, renderInput.value)
  } else {
    canvas.width = 1920
    canvas.height = 1080
    drawHorizontalCard(ctx, renderInput.value)
  }
}

// 导出生命周期：优先 toBlob（比 dataURL 更省内存）→ 临时 ObjectURL + 隐形 <a download> 触发下载；
// ObjectURL 延迟 1 秒再 revoke，确保浏览器已开始下载后才释放；<a> 用完即从 DOM 移除。
// 旧环境无 toBlob 时回退 toDataURL；抛异常通常是画布被跨域内容污染——本组件全程无外部图片，
// 理论上不会发生，catch 仅作为兜底提示。
function downloadPng() {
  const canvas = canvasRef.value
  if (!canvas) return
  exportError.value = ''
  const filename = `forkcraft-battle-${format.value.replace(':', 'x')}-${todayLabel.value}.png`
  const trigger = (href: string) => {
    const link = document.createElement('a')
    link.href = href
    link.download = filename
    document.body.appendChild(link)
    link.click()
    link.remove()
  }
  try {
    if (typeof canvas.toBlob === 'function') {
      canvas.toBlob((blob) => {
        if (!blob) {
          exportError.value = '图片生成失败，请重试。'
          return
        }
        const objectUrl = URL.createObjectURL(blob)
        trigger(objectUrl)
        setTimeout(() => URL.revokeObjectURL(objectUrl), 1000)
      }, 'image/png')
    } else {
      trigger(canvas.toDataURL('image/png'))
    }
  } catch {
    exportError.value = '导出失败：画布未包含跨域内容，请刷新页面后重试。'
  }
}

// ==================== 4. 弹窗生命周期与清理 ====================
// 点击遮罩关闭的兼容层：支持 closedBy 属性的新浏览器由原生 closedby="any" 接管，这里直接跳过；
// 旧浏览器手动判定「按下与抬起都在面板矩形之外」才关闭，避免拖拽选择误关。
function isOutside(e: PointerEvent, el: HTMLDialogElement): boolean {
  const r = el.getBoundingClientRect()
  return e.clientX < r.left || e.clientX > r.right || e.clientY < r.top || e.clientY > r.bottom
}

function handlePointerDown(e: PointerEvent) {
  const el = dialogRef.value
  if (!el || 'closedBy' in HTMLDialogElement.prototype) return
  downOutside = isOutside(e, el)
}

function handlePointerUp(e: PointerEvent) {
  const el = dialogRef.value
  if (!el || 'closedBy' in HTMLDialogElement.prototype) return
  if (downOutside && isOutside(e, el)) el.close()
  downOutside = false
}

// 原生 close 事件（含底部 form method=dialog 按钮）统一转发为 close 事件，由父组件收回 open 状态。
function handleClose() {
  emit('close')
}

// open=true：showModal 后必须 await nextTick 等 canvas 真正挂载进顶层 dialog 再 render，
// 否则 canvasRef 为空导致首帧空白。
watch(
  () => props.open,
  async (next) => {
    const el = dialogRef.value
    if (!el) return
    if (next && !el.open) {
      el.showModal()
      await nextTick()
      render()
    } else if (!next && el.open) {
      el.close()
    }
  }
)

// 任一输入（画幅/绘制快照）变化即整图重绘：绘制是同步且幂等的，无需防抖或增量更新。
watch([format, renderInput], async () => {
  if (!props.open) return
  await nextTick()
  render()
})

onMounted(() => {
  const el = dialogRef.value
  if (el && props.open && !el.open) {
    el.showModal()
    render()
  }
})

// 清理约定：卸载时关闭仍开着的 dialog，防止顶层元素残留；
// 指针/close 监听全部经模板绑定，随组件自动解绑；无常驻定时器——
// 唯一的一次性 setTimeout 用于延迟释放导出 ObjectURL，1 秒后自行结束。
onBeforeUnmount(() => {
  const el = dialogRef.value
  if (el?.open) el.close()
})
</script>

<template>
  <dialog
    ref="dialogRef"
    closedby="any"
    aria-labelledby="battle-card-title"
    class="battle-dialog w-[calc(100%-32px)] max-w-[860px] rounded-[8px] border border-black/[0.08] bg-white p-0 text-[#18181B] shadow-xl"
    @pointerdown="handlePointerDown"
    @pointerup="handlePointerUp"
    @close="handleClose"
  >
    <div class="flex items-center justify-between border-b border-black/[0.07] px-5 py-3.5">
      <h2 id="battle-card-title" class="text-base font-bold text-[#18181B]">
        导出对比战报长图
      </h2>
      <form method="dialog">
        <button type="submit" class="fc-btn fc-btn-secondary fc-btn-sm">关闭</button>
      </form>
    </div>

    <div class="max-h-[80vh] space-y-3 overflow-auto px-5 py-4">
      <div class="flex flex-wrap items-center justify-between gap-2">
        <div class="flex flex-wrap items-center gap-2" role="group" aria-label="选择战报比例">
          <button
            v-for="item in FORMATS"
            :key="item.key"
            type="button"
            class="fc-btn fc-btn-sm"
            :class="format === item.key ? '!border-[#E5484D] !bg-[#FFF5F5] !text-[#BE123C]' : 'fc-btn-secondary'"
            :aria-pressed="format === item.key"
            @click="format = item.key"
          >
            {{ item.label }}
            <span class="fc-num text-[11px] opacity-75">{{ item.size }}</span>
          </button>
        </div>
        <p class="text-xs text-[#71717A]">
          本地生成高清分享图，展示模型单次花费与 5 维评分。
        </p>
      </div>

      <div
        v-if="exportError"
        class="rounded-[6px] border border-[#FECACA] bg-[#FEF2F2] px-3.5 py-2.5 text-xs text-[#991B1B]"
        role="alert"
      >
        {{ exportError }}
      </div>

      <div class="flex justify-center rounded-[6px] border border-black/[0.06] bg-[#F7F6F3] p-3">
        <canvas
          ref="canvasRef"
          class="max-h-[56vh] max-w-full rounded-[6px] border border-black/[0.06] bg-white"
          width="1080"
          height="1440"
          aria-label="对比战报长图预览"
        ></canvas>
      </div>
    </div>

    <div class="flex items-center justify-end gap-2 border-t border-black/[0.07] px-5 py-3">
      <span class="fc-num mr-auto text-xs text-[#8A8A93]">
        {{ format === '3:4' ? '1080×1440 PNG' : '1920×1080 PNG' }}
      </span>
      <form method="dialog">
        <button type="submit" class="fc-btn fc-btn-secondary fc-btn-sm">取消</button>
      </form>
      <button type="button" class="fc-btn fc-btn-primary fc-btn-sm px-4" @click="downloadPng">
        下载 PNG 长图
      </button>
    </div>
  </dialog>
</template>

<style scoped>
.battle-dialog:modal {
  overscroll-behavior: contain;
}
.battle-dialog::backdrop {
  overflow: hidden;
  overscroll-behavior: contain;
  background: rgba(0, 0, 0, 0.45);
}
</style>