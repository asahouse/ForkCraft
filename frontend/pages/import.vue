<script setup lang="ts">
import { maskText, maskUCAS, scanText } from '~/composables/useRedactor'
import type { RedactionCategory, RedactionHit } from '~/composables/useRedactor'
import { parseToUCAS } from '~/utils/ucas'
import type { UCASDocument } from '~/utils/ucas'

useHead({ title: '上传作品 — ForkCraft 复刻工坊' })

type PlatformId = 'deepseek' | 'doubao' | 'kimi' | 'qwen' | 'chatgpt' | 'claude'
type CategoryId = 'html_app' | 'doc_report'

interface PreviewSegment {
  key: number
  text: string
  severity?: 'high' | 'medium'
  label?: string
}

interface FieldErrorItem {
  field: string
  message: string
}

interface ImportEnvelope {
  code?: number
  message?: string
  request_id?: string
  data?: {
    project_id?: string
    slug?: string
    errors?: FieldErrorItem[]
  } | null
}

const config = useRuntimeConfig()
const { openAuthModal } = useAuthModal()

const apiBase = computed(() => String(config.public.apiBase || '/api').replace(/\/+$/, ''))

const platforms: { id: PlatformId; label: string }[] = [
  { id: 'deepseek', label: 'DeepSeek' },
  { id: 'doubao', label: '豆包' },
  { id: 'kimi', label: 'Kimi' },
  { id: 'qwen', label: '通义千问' },
  { id: 'chatgpt', label: 'ChatGPT' },
  { id: 'claude', label: 'Claude' }
]

const categories: { id: CategoryId; label: string; hint: string }[] = [
  { id: 'html_app', label: '可运行 HTML 网页', hint: '单文件交互页面、可视化大屏、小游戏等' },
  { id: 'doc_report', label: '商业研报与图文', hint: '结构化长文、行业研报、图文分析等' }
]

const categoryLabels: Record<RedactionCategory, string> = {
  api_key: '通用 API Key',
  bearer_token: 'Bearer 令牌',
  cloud_key: '云厂商访问密钥',
  id_card: '身份证号',
  phone: '手机号',
  email: '电子邮箱',
  private_ip: '内网 IP 地址'
}

const secretCategories: RedactionCategory[] = ['api_key', 'bearer_token', 'cloud_key']

const sampleSecret = 'sk-' + 'demo-placeholder-token-1234567890'

const sampleDialogue = [
  'User: 请帮我做一个展示太阳系八大行星的交互网页，支持鼠标拖拽旋转和滚轮缩放，我想发给团队伙伴一起看。',
  'Assistant: 好的，下面是一份可直接运行的单文件 HTML 页面：',
  '```html',
  '<!DOCTYPE html>',
  '<html lang="zh-CN">',
  '<head>',
  '  <meta charset="utf-8" />',
  '  <meta name="viewport" content="width=device-width, initial-scale=1" />',
  '  <title>3D 太阳系</title>',
  '  <style>body{margin:0;background:#0b1026;color:#fff;font-family:sans-serif}#scene{display:block;width:100vw;height:100vh}</style>',
  '</head>',
  '<body>',
  '  <canvas id="scene"></canvas>',
  '  <script>',
  '    const canvas = document.getElementById("scene");',
  '    const ctx = canvas.getContext("2d");',
  '    canvas.width = window.innerWidth; canvas.height = window.innerHeight;',
  '    const planets = [40, 70, 105, 140];',
  '    let t = 0;',
  '    function draw(){',
  '      ctx.clearRect(0,0,canvas.width,canvas.height);',
  '      ctx.fillStyle = "#ffd166";',
  '      ctx.beginPath(); ctx.arc(canvas.width/2, canvas.height/2, 18, 0, Math.PI*2); ctx.fill();',
  '      planets.forEach((r, i) => {',
  '        const a = t * (0.02 - i * 0.003) + i;',
  '        ctx.fillStyle = ["#4cc9f0","#f72585","#90be6d","#f8961e"][i];',
  '        ctx.beginPath(); ctx.arc(canvas.width/2 + Math.cos(a)*r*1.6, canvas.height/2 + Math.sin(a)*r, 8-i, 0, Math.PI*2); ctx.fill();',
  '      });',
  '      t += 1; requestAnimationFrame(draw);',
  '    }',
  '    draw();',
  '  <' + '/script>',
  '</body>',
  '</html>',
  '```',
  '',
  '页面已支持拖拽旋转与缩放，如需调整配色可以继续告诉我。',
  '',
  'User: 把地球公转速度调慢一点，并在页脚补充作者联系方式，顺便记录一下我本地的调试令牌 ' + sampleSecret,
  '',
  'Assistant: 已将地球公转速度调整为原来的 0.7 倍，并在页脚补充了联系方式，调试令牌也已从示例中移除。',
  '',
  'User: 最后把背景换成深空蓝并加上渐变标题，谢谢。',
  '',
  'Assistant: 已完成深空蓝背景与渐变标题样式，当前版本可以直接保存分享。'
].join('\n')

const rawInput = ref('')
const sourcePlatform = ref<PlatformId>('deepseek')
const category = ref<CategoryId>('html_app')
const redactionConfirmed = ref(false)
const fileName = ref('')
const fileError = ref('')
const maskNotice = ref('')
const submitError = ref('')
const fieldErrors = ref<FieldErrorItem[]>([])
const submitting = ref(false)
const fileInputRef = ref<HTMLInputElement | null>(null)

watch(
  rawInput,
  () => {
    redactionConfirmed.value = false
    submitError.value = ''
    fieldErrors.value = []
    maskNotice.value = ''
    fileName.value = ''
  },
  { flush: 'sync' }
)

const parseState = computed<{ doc: UCASDocument | null; error: string; empty: boolean }>(() => {
  if (!rawInput.value.trim()) return { doc: null, error: '', empty: true }
  try {
    return {
      doc: parseToUCAS(rawInput.value, {
        sourcePlatform: sourcePlatform.value,
        category: category.value
      }),
      error: '',
      empty: false
    }
  } catch (err) {
    return {
      doc: null,
      error: err instanceof Error ? err.message : '内容解析失败，请检查对话格式后重试。',
      empty: false
    }
  }
})

const parsedDoc = computed(() => parseState.value.doc)
const parseError = computed(() => parseState.value.error)
const isEmptyInput = computed(() => parseState.value.empty)

const hits = computed<RedactionHit[]>(() => scanText(rawInput.value))
const highHits = computed(() => hits.value.filter((hit) => hit.severity === 'high'))
const mediumHits = computed(() => hits.value.filter((hit) => hit.severity === 'medium'))
const secretHitCount = computed(
  () => hits.value.filter((hit) => secretCategories.includes(hit.category)).length
)
const piiHitCount = computed(() => hits.value.length - secretHitCount.value)

const hitItems = computed(() =>
  hits.value.map((hit, index) => ({
    key: index,
    line: rawInput.value.slice(0, hit.start).split('\n').length,
    label: categoryLabels[hit.category],
    severity: hit.severity,
    placeholder: hit.placeholder
  }))
)

const previewSegments = computed<PreviewSegment[]>(() => {
  const text = rawInput.value
  const segments: PreviewSegment[] = []
  let cursor = 0
  for (const hit of hits.value) {
    if (hit.start > cursor) {
      segments.push({ key: segments.length, text: text.slice(cursor, hit.start) })
    }
    segments.push({
      key: segments.length,
      text: text.slice(hit.start, hit.end),
      severity: hit.severity,
      label: categoryLabels[hit.category]
    })
    cursor = hit.end
  }
  if (cursor < text.length) {
    segments.push({ key: segments.length, text: text.slice(cursor) })
  }
  return segments
})

const canSubmit = computed(
  () => Boolean(parsedDoc.value) && redactionConfirmed.value && !submitting.value
)

const fieldMessageMap: Record<string, string> = {
  'schema_version must be 1.0': '版本号必须为 1.0',
  'unsupported source_platform': '来源平台不在支持范围内',
  'unsupported category': '作品类型不在支持范围内',
  'title must not be empty': '作品标题不能为空',
  'title exceeds 200 characters': '作品标题不能超过 200 个字符',
  'nodes count must be between 1 and 100': '对话节点数量需在 1 至 100 之间',
  'client_id must not be empty': '节点编号不能为空',
  'duplicate client_id': '存在重复的节点编号',
  'unsupported role': '对话角色不受支持',
  'content must not be empty': '对话内容不能为空',
  'unsupported artifact_type': '产物类型不受支持',
  'source_code exceeds 524288 bytes': '产物源码超过 512KB 限制',
  'node must not be its own parent': '节点不能指向自身作为上一轮',
  'parent_client_id references an unknown node': '上一轮引用的节点不存在',
  'parent chain contains a cycle': '对话节点之间存在循环引用',
  'redaction_confirmed must be true': '请先勾选“我已确认完成隐私脱敏检查”',
  'invalid JSON body': '提交数据格式有误',
  'request body exceeds 20MB limit': '导入内容超过 20MB 限制'
}

function translateMessage(message: string): string {
  return fieldMessageMap[message] || message || '内容格式不正确，请检查后重试'
}

function describeField(field: string): string {
  if (field === 'schema_version') return '协议版本'
  if (field === 'source_platform') return '来源平台'
  if (field === 'category') return '作品类型'
  if (field === 'title') return '作品标题'
  if (field === 'nodes') return '对话节点'
  if (field === 'redaction_confirmed') return '脱敏确认'
  if (field === 'document') return '导入内容'

  const nodeMatch = /^nodes\[(\d+)\](?:\.(.+))?$/.exec(field)
  if (nodeMatch) {
    const index = Number(nodeMatch[1]) + 1
    const sub = nodeMatch[2] || ''
    if (sub === 'client_id') return `第 ${index} 个对话节点的节点编号`
    if (sub === 'role') return `第 ${index} 个对话节点的角色`
    if (sub === 'content') return `第 ${index} 个对话节点的内容`
    if (sub === 'parent_client_id') return `第 ${index} 个对话节点的上一轮引用`
    if (sub === 'artifacts') return `第 ${index} 个对话节点的产物列表`
    if (sub.startsWith('artifacts[')) {
      const artMatch = /^artifacts\[(\d+)\](?:\.(.+))?$/.exec(sub)
      if (artMatch) {
        const artIndex = Number(artMatch[1]) + 1
        const artSub = artMatch[2] || ''
        if (artSub === 'artifact_type') return `第 ${index} 个对话节点的第 ${artIndex} 个产物类型`
        if (artSub === 'source_code') return `第 ${index} 个对话节点的第 ${artIndex} 个产物源码`
        return `第 ${index} 个对话节点的第 ${artIndex} 个产物`
      }
    }
    return `第 ${index} 个对话节点`
  }
  return '内容'
}

function handleFilePick() {
  fileError.value = ''
  fileInputRef.value?.click()
}

function handleFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return

  fileError.value = ''
  const lowerName = file.name.toLowerCase()
  if (!lowerName.endsWith('.json') && !lowerName.endsWith('.md')) {
    fileError.value = '仅支持上传 .json 或 .md 文件'
    input.value = ''
    return
  }
  if (file.size > 20 * 1024 * 1024) {
    fileError.value = '文件过大，请选择 20MB 以内的文件'
    input.value = ''
    return
  }

  const reader = new FileReader()
  reader.onload = () => {
    rawInput.value = typeof reader.result === 'string' ? reader.result : ''
    if (rawInput.value.trim()) {
      fileName.value = file.name
    } else {
      fileError.value = '文件内容为空，请重新选择'
    }
    input.value = ''
  }
  reader.onerror = () => {
    fileError.value = '文件读取失败，请重试'
    input.value = ''
  }
  reader.readAsText(file)
}

function loadSample() {
  rawInput.value = sampleDialogue
  fileError.value = ''
  maskNotice.value = ''
}

function handleMaskAll() {
  const doc = parsedDoc.value
  if (!doc) return
  const { document, stats } = maskUCAS(doc)
  document.title = maskText(document.title).text
  rawInput.value = JSON.stringify(document, null, 2)
  maskNotice.value = `已完成一键脱敏：替换密钥 ${stats.secrets_masked} 处、隐私信息 ${stats.pii_masked} 处。请确认内容无误后勾选下方确认项。`
}

async function submitImport() {
  const doc = parsedDoc.value
  if (!doc || !redactionConfirmed.value || submitting.value) return

  submitting.value = true
  submitError.value = ''
  fieldErrors.value = []

  try {
    const payload: UCASDocument = { ...doc, redaction_confirmed: true }
    const response = await fetch(`${apiBase.value}/v1/import/ucas`, {
      method: 'POST',
      credentials: 'include',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify(payload)
    })

    let body: ImportEnvelope | null = null
    try {
      body = await response.json()
    } catch {
      body = null
    }

    if (response.status === 401 || body?.code === 40101) {
      submitError.value = '请先登录后再创建私有作品，登录后将保留当前已填写的内容。'
      openAuthModal()
      return
    }

    if (body?.code === 40001) {
      const errors = body.data?.errors
      if (Array.isArray(errors) && errors.length > 0) {
        fieldErrors.value = errors
        submitError.value = '提交内容存在格式问题，请根据下方提示修改后重试。'
      } else {
        submitError.value = `内容校验未通过：${translateMessage(body.message || '')}`
      }
      return
    }

    if (body?.code === 40002) {
      submitError.value = '检测到尚未脱敏的高危密钥，请先点击“一键脱敏”后再提交。'
      return
    }

    if (body?.code === 40201) {
      submitError.value = '积分余额不足，请先前往账号与密钥页面兑换积分或切换本地密钥模式。'
      return
    }

    if (body?.code === 40301) {
      submitError.value = '内容未通过安全审核，请修改后重试。'
      return
    }

    const projectID = body?.data?.project_id
    if (response.ok && body?.code === 0 && projectID) {
      await navigateTo(`/studio/${projectID}`)
      return
    }

    submitError.value = `创建失败：${translateMessage(body?.message || '服务暂时不可用，请稍后重试')}`
  } catch {
    submitError.value = '网络异常，请检查网络连接后重试。'
  } finally {
    submitting.value = false
  }
}

function decodeBase64Url(input: string): string {
  const base64 = input.replace(/-/g, '+').replace(/_/g, '/')
  const padded = base64 + '='.repeat((4 - (base64.length % 4)) % 4)
  const binary = atob(padded)
  const bytes = Uint8Array.from(binary, (char) => char.charCodeAt(0))
  return new TextDecoder().decode(bytes)
}

onMounted(() => {
  if (typeof window === 'undefined') return
  const hash = window.location.hash || ''
  if (hash.startsWith('#ucas=')) {
    try {
      const decoded = decodeBase64Url(hash.slice('#ucas='.length))
      if (decoded.trim()) {
        rawInput.value = decoded
        maskNotice.value = '已从 ForkCraft 采集插件载入对话内容，请检查脱敏结果并勾选确认项后提交。'
      }
    } catch {
      // 忽略非法 hash，保持空白导入页
    }
    window.history.replaceState(null, '', window.location.pathname + window.location.search)
  }
})
</script>

<template>
  <div class="mx-auto max-w-7xl px-4 py-8 sm:px-6 lg:px-8">
    <div class="flex flex-col gap-2 sm:flex-row sm:items-end sm:justify-between">
      <div>
        <h1 class="text-2xl font-bold tracking-tight text-[#222222]">上传我的 AI 对话作品</h1>
        <p class="mt-1.5 text-sm text-[#606060]">
          粘贴对话记录或上传导出文件，完成隐私安全检查后即可保存为私有作品，稍后还能在对比实验室里换模型继续创作。
        </p>
      </div>
      <NuxtLink to="/studio/demo" class="shrink-0 text-xs font-medium text-[#FA5C5C] hover:underline">
        先去对比实验室看看 →
      </NuxtLink>
    </div>

    <div class="mt-6 grid grid-cols-1 gap-5 lg:grid-cols-2">
      <!-- 左侧：内容录入与基础设置 -->
      <section class="fc-card p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2 class="text-sm font-bold text-[#222222]">1. 导入对话内容</h2>
          <div class="flex min-w-0 flex-wrap items-center gap-2">
            <button type="button" class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs" @click="loadSample">
              载入示例对话
            </button>
            <button type="button" class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs" @click="handleFilePick">
              上传文件
            </button>
            <input
              ref="fileInputRef"
              type="file"
              accept=".json,.md,application/json,text/markdown,text/plain"
              class="hidden"
              @change="handleFileChange"
            />
          </div>
        </div>

        <p class="mt-1.5 text-xs leading-relaxed text-[#858585]">
          支持粘贴对话文本、标准导入数据，或上传 .json / .md 文件（文件仅在当前浏览器内读取，不会自动上传）。
        </p>

        <div v-if="fileName" class="mt-3 flex items-center justify-between gap-2 rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] px-3 py-2 text-xs text-[#606060]">
          <span class="truncate">已载入文件：{{ fileName }}</span>
          <button type="button" class="shrink-0 text-[#858585] hover:text-[#222222]" @click="rawInput = ''">
            清除
          </button>
        </div>
        <div v-if="fileError" class="mt-3 rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-3 py-2 text-xs text-[#C62828]" role="alert">
          {{ fileError }}
        </div>

        <div class="mt-4">
          <label for="ucas-input" class="mb-1.5 block text-xs font-medium text-[#222222]">
            对话内容
          </label>
          <textarea
            id="ucas-input"
            v-model="rawInput"
            rows="14"
            placeholder="在此粘贴 User: / Assistant: 对话记录、导出的 JSON 文件内容；也可以点击右上角“载入示例对话”快速体验。"
            class="fc-input font-mono text-xs"
          ></textarea>
        </div>

        <div class="mt-4 grid grid-cols-1 gap-4 sm:grid-cols-2 sm:items-stretch">
          <div class="flex min-w-0 flex-col">
            <label for="source-platform" class="mb-1.5 block text-xs font-medium text-[#222222]">来源平台</label>
            <select id="source-platform" v-model="sourcePlatform" class="fc-input min-w-0 sm:flex-1">
              <option v-for="item in platforms" :key="item.id" :value="item.id">{{ item.label }}</option>
            </select>
          </div>

          <div class="flex min-w-0 flex-col">
            <span class="mb-1.5 block text-xs font-medium text-[#222222]">作品类型</span>
            <div class="grid min-w-0 flex-1 grid-cols-1 content-stretch gap-2 sm:grid-cols-2">
              <button
                v-for="item in categories"
                :key="item.id"
                type="button"
                class="flex h-full min-w-0 flex-col items-start rounded-[3px] border px-3 py-2 text-left transition-colors"
                :class="
                  category === item.id
                    ? 'border-[#FA5C5C] bg-[#FFF7F7]'
                    : 'border-[#DADADA] bg-white hover:border-[#BCBCBC]'
                "
                :aria-pressed="category === item.id"
                @click="category = item.id"
              >
                <span class="max-w-full break-words text-xs font-semibold" :class="category === item.id ? 'text-[#FA5C5C]' : 'text-[#222222]'">
                  {{ item.label }}
                </span>
                <span class="mt-0.5 max-w-full break-words text-[11px] leading-snug text-[#858585]">{{ item.hint }}</span>
              </button>
            </div>
          </div>
        </div>
      </section>

      <!-- 右侧：隐私安全检查与高亮预览 -->
      <section class="fc-card flex flex-col p-5">
        <div class="flex flex-wrap items-center justify-between gap-3">
          <h2 class="text-sm font-bold text-[#222222]">2. 隐私安全检查与预览</h2>
          <button
            type="button"
            class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs"
            :disabled="!parsedDoc || hits.length === 0"
            @click="handleMaskAll"
          >
            一键脱敏
          </button>
        </div>

        <div class="mt-3 grid grid-cols-2 gap-2 sm:grid-cols-4">
          <div class="fc-subpanel px-3 py-2">
            <p class="text-[11px] text-[#858585]">高危命中</p>
            <p class="fc-num mt-0.5 text-lg font-bold" :class="highHits.length > 0 ? 'text-[#C62828]' : 'text-[#222222]'">
              {{ highHits.length }}
            </p>
          </div>
          <div class="fc-subpanel px-3 py-2">
            <p class="text-[11px] text-[#858585]">中危命中</p>
            <p class="fc-num mt-0.5 text-lg font-bold" :class="mediumHits.length > 0 ? 'text-[#946200]' : 'text-[#222222]'">
              {{ mediumHits.length }}
            </p>
          </div>
          <div class="fc-subpanel px-3 py-2">
            <p class="text-[11px] text-[#858585]">密钥类</p>
            <p class="fc-num mt-0.5 text-lg font-bold text-[#222222]">{{ secretHitCount }}</p>
          </div>
          <div class="fc-subpanel px-3 py-2">
            <p class="text-[11px] text-[#858585]">隐私类</p>
            <p class="fc-num mt-0.5 text-lg font-bold text-[#222222]">{{ piiHitCount }}</p>
          </div>
        </div>

        <div v-if="maskNotice" class="mt-3 rounded-[3px] border border-[#BFE3CB] bg-[#F0FAF3] px-3 py-2 text-xs leading-relaxed text-[#16A34A]" role="status">
          {{ maskNotice }}
        </div>

        <div v-if="parseError" class="mt-3 rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-3 py-2 text-xs leading-relaxed text-[#C62828]" role="alert">
          {{ parseError }}
        </div>

        <div v-if="hitItems.length > 0" class="mt-3">
          <p class="text-xs font-semibold text-[#222222]">命中清单</p>
          <div class="mt-2 max-h-[138px] space-y-1.5 overflow-auto pr-1">
            <div
              v-for="item in hitItems"
              :key="item.key"
              class="flex items-center justify-between gap-2 rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] px-2.5 py-1.5 text-[11px]"
            >
              <div class="flex min-w-0 items-center gap-2">
                <span
                  class="fc-badge shrink-0"
                  :class="
                    item.severity === 'high'
                      ? 'bg-[#FDECEC] text-[#C62828]'
                      : 'bg-[#FFF6E0] text-[#946200]'
                  "
                >
                  {{ item.severity === 'high' ? '高危' : '中危' }}
                </span>
                <span class="truncate text-[#222222]">{{ item.label }}</span>
                <span class="fc-num shrink-0 text-[#858585]">第 {{ item.line }} 行</span>
              </div>
              <span class="shrink-0 text-[#858585]">替换为 {{ item.placeholder }}</span>
            </div>
          </div>
        </div>
        <div v-else-if="!isEmptyInput && !parseError" class="mt-3 rounded-[3px] border border-[#BFE3CB] bg-[#F0FAF3] px-3 py-2 text-xs text-[#16A34A]">
          未发现敏感信息，可放心继续。
        </div>

        <div class="mt-4 flex items-center justify-between gap-2">
          <p class="text-xs font-semibold text-[#222222]">内容预览</p>
          <p v-if="parsedDoc" class="fc-num text-[11px] text-[#858585]">
            已识别 {{ parsedDoc.nodes.length }} 个对话节点
          </p>
        </div>

        <div class="mt-2 min-h-[220px] flex-1 overflow-auto rounded-[3px] border border-[#E8E8E8] bg-[#F9F9F9] p-3">
          <div v-if="isEmptyInput" class="flex h-full min-h-[180px] items-center justify-center px-6 text-center text-xs leading-relaxed text-[#858585]">
            粘贴或上传内容后，这里会实时显示隐私安全扫描结果与高亮预览。
          </div>
          <div v-else class="whitespace-pre-wrap break-words font-mono text-xs leading-relaxed text-[#222222]">
            <template v-for="segment in previewSegments" :key="segment.key">
              <mark
                v-if="segment.severity"
                class="fc-hit"
                :class="segment.severity === 'high' ? 'fc-hit-high' : 'fc-hit-medium'"
                :title="segment.label"
              >{{ segment.text }}</mark>
              <span v-else>{{ segment.text }}</span>
            </template>
          </div>
        </div>
      </section>
    </div>

    <!-- 底部确认与提交 -->
    <section class="fc-card mt-5 p-5">
      <label class="flex cursor-pointer items-start gap-2.5 text-xs leading-relaxed text-[#222222]">
        <input
          v-model="redactionConfirmed"
          type="checkbox"
          class="mt-0.5 h-4 w-4 shrink-0 accent-[#FA5C5C]"
          :disabled="!parsedDoc"
        />
        <span>
          我已确认完成隐私脱敏检查
          <span class="mt-0.5 block text-[#858585]">
            作品创建后默认为私有状态，公开分享前还会经过平台二次隐私扫描与内容安全审核。
          </span>
        </span>
      </label>

      <div v-if="submitError || fieldErrors.length > 0" class="mt-4 rounded-[3px] border border-[#F5C2C2] bg-[#FDECEC] px-3 py-2.5 text-xs leading-relaxed text-[#C62828]" role="alert">
        <p v-if="submitError">{{ submitError }}</p>
        <ul v-if="fieldErrors.length > 0" class="mt-1.5 list-disc space-y-1 pl-5">
          <li v-for="(item, index) in fieldErrors" :key="`${item.field}-${index}`">
            {{ describeField(item.field) }}：{{ translateMessage(item.message) }}
          </li>
        </ul>
      </div>

      <div class="mt-4 flex flex-col gap-3 border-t border-[#E8E8E8] pt-4 sm:flex-row sm:items-center sm:justify-between">
        <p class="text-xs text-[#858585]">
          创建成功后将自动进入作品的对比实验室页面。
        </p>
        <button
          type="button"
          class="fc-btn fc-btn-primary min-w-[140px]"
          :disabled="!canSubmit"
          @click="submitImport"
        >
          {{ submitting ? '创建中…' : '创建私有作品' }}
        </button>
      </div>
    </section>
  </div>
</template>
