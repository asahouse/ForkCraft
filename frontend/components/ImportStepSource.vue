<script setup lang="ts">
import {
  CHAT_AGENT_PLATFORMS,
  CODING_AGENT_PLATFORMS,
  recognizeShareUrl,
  type ImportPlatformMeta
} from '~/utils/platforms'
import type { UCASSourcePlatform } from '~/utils/ucas'

const props = withDefaults(
  defineProps<{
    externalError?: string
    apiBase?: string
  }>(),
  {
    externalError: '',
    apiBase: '/api'
  }
)

type ImportSourceMode = 'file' | 'link' | 'paste'

interface ImportAnalyzePayload {
  content: string
  fileName?: string
  sourceKind: 'file' | 'paste' | 'sample' | 'link'
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
}

const emit = defineEmits<{
  (e: 'analyze', payload: ImportAnalyzePayload): void
}>()

interface PendingLinkContext {
  url: string
  platform: ImportPlatformMeta
  titleHint?: string
}

interface FetchLinkData {
  status?: string
  content?: string | null
  title?: string
  normalized_url?: string
  detected_platform?: UCASSourcePlatform | null
  reason?: string
  title_hint?: string
  export_guide?: string
}

interface FetchLinkEnvelope {
  code?: number
  message?: string
  data?: FetchLinkData | null
}

interface LinkAssistState {
  url: string
  platform: ImportPlatformMeta
  reason: string
  titleHint: string
  exportGuide: string
}

const MAX_FILE_SIZE = 20 * 1024 * 1024
const ALLOWED_EXTENSIONS = ['.json', '.md', '.txt', '.html', '.htm']
const LINK_FETCH_TIMEOUT_MS = 25000
const QUICK_CHAT_IDS: UCASSourcePlatform[] = ['deepseek', 'doubao', 'kimi', 'qwen', 'zhipu', 'yuanbao']

const modes: { id: ImportSourceMode; label: string }[] = [
  { id: 'file', label: '上传文件' },
  { id: 'link', label: '分享链接' },
  { id: 'paste', label: '粘贴文本' }
]

const activeMode = ref<ImportSourceMode>('file')
const fileInputRef = ref<HTMLInputElement | null>(null)
const isDragging = ref(false)
const dragDepth = ref(0)
const localError = ref('')
const pasteText = ref('')

const pendingLinkContext = ref<PendingLinkContext | null>(null)
const linkInput = ref('')
const fetchingLink = ref(false)
const linkError = ref('')
const linkAssist = ref<LinkAssistState | null>(null)
const activeQuickPlatformId = ref<UCASSourcePlatform | null>(null)

const resolvedApiBase = computed(() => (props.apiBase || '/api').replace(/\/+$/, ''))
const displayError = computed(() => localError.value || props.externalError || '')
const errorMessage = computed(() => linkError.value || displayError.value)
const linkRecognition = computed(() => recognizeShareUrl(linkInput.value))
const hasLinkInput = computed(() => linkInput.value.trim().length > 0)
const activeModeHint = computed(() => {
  if (activeMode.value === 'link') return '仅解析公开分享链接，不会携带你的登录态'
  if (activeMode.value === 'paste') return '粘贴内容仅在当前浏览器内存解析'
  return '支持最大 20MB，仅在当前浏览器内存解析，提交前绝不上传服务器'
})
const linkWarnText = computed(() => {
  const error = linkRecognition.value.error || ''
  if (error && error.includes('https://')) {
    return `${error}，建议改用「上传文件」或「粘贴文本」导入。`
  }
  if (error) {
    return `${error}。仅支持 https:// 公开分享链接，建议改用「上传文件」或「粘贴文本」导入。`
  }
  return '仅支持 https:// 公开分享链接，建议改用「上传文件」或「粘贴文本」导入。'
})

const formatHints = [
  { ext: '.json', label: '对话导出' },
  { ext: '.md', label: '研报 / 对话' },
  { ext: '.html', label: '单文件网页' },
  { ext: '.txt', label: '纯文本对话' }
]

const quickPlatforms: ImportPlatformMeta[] = [
  ...CODING_AGENT_PLATFORMS,
  ...CHAT_AGENT_PLATFORMS.filter((item) => QUICK_CHAT_IDS.includes(item.id))
]

const activeQuickPlatform = computed(
  () => quickPlatforms.find((item) => item.id === activeQuickPlatformId.value) ?? null
)

const trustGroups = [
  { key: 'coding', title: '编程智能体', items: CODING_AGENT_PLATFORMS },
  {
    key: 'chat',
    title: '国内对话平台',
    items: CHAT_AGENT_PLATFORMS.filter((item) => item.id !== 'manual')
  }
]

const DEMO_PLACEHOLDER_TOKEN = 'sk-' + 'demo-placeholder-token-1234567890'

const SAMPLE_SOLAR_HTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>3D 太阳系</title>
<style>
  * { box-sizing: border-box; }
  html, body { margin: 0; height: 100%; background: #05060f; color: #e8ecff; font-family: system-ui, -apple-system, "Segoe UI", sans-serif; overflow: hidden; }
  #app { display: flex; height: 100%; }
  #scene { flex: 1 1 auto; display: block; width: 100%; height: 100%; cursor: grab; touch-action: none; }
  #scene.dragging { cursor: grabbing; }
  #panel { width: 280px; flex: 0 0 280px; background: rgba(12, 16, 34, 0.92); border-left: 1px solid rgba(120, 140, 220, 0.25); padding: 18px 16px; display: flex; flex-direction: column; gap: 12px; overflow-y: auto; }
  h1 { font-size: 16px; margin: 0; letter-spacing: 0.5px; }
  #clock { font-variant-numeric: tabular-nums; font-size: 13px; color: #9fb4ff; }
  #info h2 { margin: 0 0 6px; font-size: 15px; color: #ffd479; }
  #info p { margin: 0 0 6px; font-size: 12px; line-height: 1.6; color: #c3cbe8; }
  .hint { font-size: 11px; color: #8490b5; line-height: 1.6; }
  @media (max-width: 720px) {
    #app { flex-direction: column; }
    #panel { width: 100%; flex: 0 0 auto; max-height: 42%; border-left: 0; border-top: 1px solid rgba(120, 140, 220, 0.25); }
  }
</style>
</head>
<body>
<div id="app">
  <canvas id="scene"></canvas>
  <aside id="panel">
    <h1>3D 太阳系</h1>
    <div id="clock">模拟时间：加载中…</div>
    <div id="info">
      <h2 id="info-name">太阳</h2>
      <p id="info-meta">距太阳：0 AU · 公转周期：—</p>
      <p id="info-desc">太阳系中心的恒星，占太阳系总质量的 99.86%。</p>
    </div>
    <p class="hint">拖拽旋转视角 · 滚轮缩放 · 点击行星查看信息</p>
  </aside>
</div>
<script>
(function () {
  var canvas = document.getElementById('scene');
  var ctx = canvas.getContext('2d');
  var clockEl = document.getElementById('clock');
  var nameEl = document.getElementById('info-name');
  var metaEl = document.getElementById('info-meta');
  var descEl = document.getElementById('info-desc');

  var sunBody = { name: '太阳', distanceAu: 0, periodDays: 0, desc: '太阳系中心的恒星，占太阳系总质量的 99.86%。' };

  var planets = [
    { name: '水星', radius: 4, orbit: 58, periodDays: 88, color: '#b8b0a6', distanceAu: 0.39, desc: '距离太阳最近的行星，公转周期约 88 天。' },
    { name: '金星', radius: 6, orbit: 80, periodDays: 225, color: '#e8c07a', distanceAu: 0.72, desc: '被浓密二氧化碳大气包裹，表面温度极高。' },
    { name: '地球', radius: 6.5, orbit: 104, periodDays: 365, color: '#4f9dff', distanceAu: 1.0, desc: '目前已知唯一存在生命的行星。' },
    { name: '火星', radius: 5, orbit: 126, periodDays: 687, color: '#e06a3b', distanceAu: 1.52, desc: '表面富含氧化铁，呈现红色，拥有两颗卫星。' },
    { name: '木星', radius: 13, orbit: 162, periodDays: 4333, color: '#d7a46f', distanceAu: 5.2, desc: '太阳系最大的行星，拥有著名的大红斑。' },
    { name: '土星', radius: 11, orbit: 196, periodDays: 10759, color: '#e6d39a', distanceAu: 9.58, desc: '拥有壮观的环系统，主要由冰与岩石颗粒组成。' },
    { name: '天王星', radius: 8.5, orbit: 226, periodDays: 30687, color: '#7fd6d9', distanceAu: 19.2, desc: '自转轴几乎躺在轨道面上，呈淡青蓝色。' },
    { name: '海王星', radius: 8, orbit: 252, periodDays: 60190, color: '#4c6fff', distanceAu: 30.1, desc: '太阳系最远的行星，风速可达每小时 2000 公里。' }
  ];

  var stars = [];
  for (var i = 0; i < 3000; i++) {
    stars.push({
      x: (Math.random() - 0.5) * 2400,
      y: (Math.random() - 0.5) * 1500,
      z: (Math.random() - 0.5) * 2400,
      size: Math.random() * 1.4 + 0.3
    });
  }

  var yaw = 0.4;
  var pitch = 0.55;
  var zoom = 1;
  var dragging = false;
  var moved = 0;
  var lastX = 0;
  var lastY = 0;
  var elapsedDays = 0;
  var lastTime = 0;
  var selectedBody = sunBody;
  var hitTargets = [];

  function resize() {
    var dpr = window.devicePixelRatio || 1;
    var rect = canvas.getBoundingClientRect();
    canvas.width = Math.max(1, Math.floor(rect.width * dpr));
    canvas.height = Math.max(1, Math.floor(rect.height * dpr));
    ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
  }
  window.addEventListener('resize', resize);
  resize();

  function project(x, y, z) {
    var cosY = Math.cos(yaw);
    var sinY = Math.sin(yaw);
    var x1 = x * cosY - z * sinY;
    var z1 = x * sinY + z * cosY;
    var cosP = Math.cos(pitch);
    var sinP = Math.sin(pitch);
    var y1 = y * cosP - z1 * sinP;
    var z2 = y * sinP + z1 * cosP;
    var scale = 1 / (1 + z2 / 1600);
    return {
      x: canvas.clientWidth / 2 + (x1 * scale) / 0.68,
      y: canvas.clientHeight / 2 - (y1 * scale) / 0.68,
      depth: z2,
      scale: scale * zoom
    };
  }

  function showInfo(body) {
    selectedBody = body;
    nameEl.textContent = body.name;
    var periodText = body.periodDays > 0 ? body.periodDays + ' 天' : '—';
    metaEl.textContent = '距太阳：' + body.distanceAu + ' AU · 公转周期：' + periodText;
    descEl.textContent = body.desc;
  }

  function pick(event) {
    var rect = canvas.getBoundingClientRect();
    var mx = event.clientX - rect.left;
    var my = event.clientY - rect.top;
    var best = null;
    var bestDist = 1e9;
    for (var i = 0; i < hitTargets.length; i++) {
      var target = hitTargets[i];
      var dist = Math.hypot(mx - target.x, my - target.y);
      if (dist <= target.r && dist < bestDist) {
        best = target;
        bestDist = dist;
      }
    }
    if (best) showInfo(best.body);
  }

  canvas.addEventListener('pointerdown', function (event) {
    dragging = true;
    moved = 0;
    lastX = event.clientX;
    lastY = event.clientY;
    canvas.classList.add('dragging');
    if (canvas.setPointerCapture) canvas.setPointerCapture(event.pointerId);
  });

  canvas.addEventListener('pointermove', function (event) {
    if (!dragging) return;
    var dx = event.clientX - lastX;
    var dy = event.clientY - lastY;
    lastX = event.clientX;
    lastY = event.clientY;
    moved += Math.abs(dx) + Math.abs(dy);
    yaw += dx * 0.006;
    pitch = Math.max(-1.25, Math.min(1.25, pitch + dy * 0.005));
  });

  canvas.addEventListener('pointerup', function (event) {
    if (!dragging) return;
    dragging = false;
    canvas.classList.remove('dragging');
    if (moved < 4) pick(event);
  });

  canvas.addEventListener('pointercancel', function () {
    dragging = false;
    canvas.classList.remove('dragging');
  });

  canvas.addEventListener('wheel', function (event) {
    event.preventDefault();
    zoom = Math.max(0.45, Math.min(2.4, zoom * (event.deltaY < 0 ? 1.08 : 0.92)));
  }, { passive: false });

  function updateClock() {
    var base = new Date(Date.UTC(2026, 0, 1));
    var simulated = new Date(base.getTime() + elapsedDays * 86400000);
    var y = simulated.getUTCFullYear();
    var m = String(simulated.getUTCMonth() + 1).padStart(2, '0');
    var d = String(simulated.getUTCDate()).padStart(2, '0');
    clockEl.textContent = '模拟时间：' + y + '-' + m + '-' + d + ' · 已运行 ' + Math.floor(elapsedDays) + ' 天';
  }

  function drawGlow(x, y, radius, color) {
    var grad = ctx.createRadialGradient(x - radius * 0.35, y - radius * 0.35, radius * 0.15, x, y, radius);
    grad.addColorStop(0, '#ffffff');
    grad.addColorStop(0.3, color);
    grad.addColorStop(1, 'rgba(0, 0, 0, 0.55)');
    ctx.beginPath();
    ctx.arc(x, y, Math.max(radius, 0.8), 0, Math.PI * 2);
    ctx.fillStyle = grad;
    ctx.fill();
  }

  function render() {
    var w = canvas.clientWidth;
    var h = canvas.clientHeight;
    ctx.clearRect(0, 0, w, h);

    for (var i = 0; i < stars.length; i++) {
      var star = stars[i];
      var sp = project(star.x, star.y, star.z);
      if (sp.depth < -1500) continue;
      var alpha = Math.max(0.12, 0.9 - sp.depth / 2400);
      ctx.fillStyle = 'rgba(200, 220, 255, ' + alpha.toFixed(3) + ')';
      ctx.fillRect(sp.x, sp.y, star.size, star.size);
    }

    ctx.lineWidth = 1;
    ctx.strokeStyle = 'rgba(120, 150, 255, 0.22)';
    for (var o = 0; o < planets.length; o++) {
      var orbit = planets[o].orbit;
      ctx.beginPath();
      for (var a = 0; a <= 72; a++) {
        var angle = (a / 72) * Math.PI * 2;
        var op = project(Math.cos(angle) * orbit, 0, Math.sin(angle) * orbit);
        if (a === 0) ctx.moveTo(op.x, op.y);
        else ctx.lineTo(op.x, op.y);
      }
      ctx.stroke();
    }

    var sun = project(0, 0, 0);
    var sunRadius = 13 * sun.scale;
    var glow = ctx.createRadialGradient(sun.x, sun.y, 2, sun.x, sun.y, sunRadius * 2.6);
    glow.addColorStop(0, '#fff7c2');
    glow.addColorStop(0.4, '#ffb347');
    glow.addColorStop(1, 'rgba(255, 120, 40, 0)');
    ctx.beginPath();
    ctx.arc(sun.x, sun.y, sunRadius * 2.6, 0, Math.PI * 2);
    ctx.fillStyle = glow;
    ctx.fill();
    drawGlow(sun.x, sun.y, sunRadius, '#ffd166');

    hitTargets = [{ x: sun.x, y: sun.y, r: sunRadius + 8, body: sunBody }];

    for (var p = 0; p < planets.length; p++) {
      var planet = planets[p];
      var theta = (elapsedDays / planet.periodDays) * Math.PI * 2 + p * 1.15;
      var pos = project(Math.cos(theta) * planet.orbit, 0, Math.sin(theta) * planet.orbit);
      var pr = Math.max(2, planet.radius * pos.scale);
      if (p === 5) {
        ctx.beginPath();
        ctx.ellipse(pos.x, pos.y, pr * 1.9, pr * 0.62, -0.35 + yaw * 0.2, 0, Math.PI * 2);
        ctx.strokeStyle = 'rgba(230, 211, 154, 0.75)';
        ctx.lineWidth = Math.max(1.5, pr * 0.28);
        ctx.stroke();
      }
      drawGlow(pos.x, pos.y, pr, planet.color);
      hitTargets.push({ x: pos.x, y: pos.y, r: pr + 5, body: planet });
      if (selectedBody === planet) {
        ctx.beginPath();
        ctx.arc(pos.x, pos.y, pr + 5, 0, Math.PI * 2);
        ctx.strokeStyle = 'rgba(255, 212, 121, 0.85)';
        ctx.lineWidth = 1.5;
        ctx.stroke();
      }
    }
  }

  function frame(now) {
    if (!lastTime) lastTime = now;
    var dt = Math.min(0.1, (now - lastTime) / 1000);
    lastTime = now;
    elapsedDays += dt * 30;
    updateClock();
    render();
    requestAnimationFrame(frame);
  }

  showInfo(sunBody);
  requestAnimationFrame(frame);
})();
${'<' + '/script>'}
</body>
</html>`

const sampleDialogue = [
  'User: 请帮我写一个交互式 3D 太阳系网页，用 Three.js 渲染太阳和八大行星，支持鼠标拖拽旋转视角、滚轮缩放，并在右侧显示行星信息面板。',
  '',
  'Assistant: 下面是一个单文件 3D 太阳系交互网页（使用 Canvas 渲染，无需任何外部依赖，保存为 solar-system.html 即可直接运行）。它绘制太阳、八大行星及轨道线，左侧为可拖拽旋转的 3D 场景，右侧为行星信息面板。点击任意行星即可查看距离、公转周期与简介。',
  '',
  '```html',
  SAMPLE_SOLAR_HTML,
  '```',
  '',
  'User: 很好！请再给右侧面板加一个实时模拟时钟，并接入星空背景。我先在本地测试，接口配置用这个临时密钥：' + DEMO_PLACEHOLDER_TOKEN + '，上线前我会换成自己的。',
  '',
  'Assistant: 已更新：1）右侧面板顶部新增模拟时钟，按 1 秒 = 30 天加速推进行星公转位置；2）场景加入 3000 颗随机星点背景与轻微自转；3）保留原有的拖拽旋转、滚轮缩放与行星点击查看面板交互。直接保存为 solar-system.html 即可在浏览器运行。'
].join('\n')

function linkAnalysisMeta(): {
  sourceUrl?: string
  platformHint?: UCASSourcePlatform | null
  titleHint?: string
} {
  const context = pendingLinkContext.value
  if (!context) return {}
  const meta: { sourceUrl?: string; platformHint?: UCASSourcePlatform | null; titleHint?: string } = {
    sourceUrl: context.url,
    platformHint: context.platform.id
  }
  if (context.titleHint?.trim()) meta.titleHint = context.titleHint.trim()
  return meta
}

function clearPendingLink() {
  pendingLinkContext.value = null
}

function switchMode(mode: ImportSourceMode) {
  if (activeMode.value === mode) return
  activeMode.value = mode
  localError.value = ''
  linkError.value = ''
  if (mode !== 'link') linkAssist.value = null
}

function onTabKeydown(event: KeyboardEvent, index: number) {
  if (event.key !== 'ArrowRight' && event.key !== 'ArrowLeft') return
  event.preventDefault()
  const direction = event.key === 'ArrowRight' ? 1 : -1
  const next = modes[(index + direction + modes.length) % modes.length]
  if (!next) return
  switchMode(next.id)
  if (typeof document !== 'undefined') {
    document.getElementById(`import-tab-${next.id}`)?.focus()
  }
}

watch(linkInput, () => {
  linkAssist.value = null
  linkError.value = ''
})

function attachPendingLink(
  url: string,
  platform: ImportPlatformMeta,
  nextMode: 'file' | 'paste',
  titleHint = ''
) {
  pendingLinkContext.value = titleHint.trim()
    ? { url, platform, titleHint: titleHint.trim() }
    : { url, platform }
  linkAssist.value = null
  linkError.value = ''
  localError.value = ''
  activeMode.value = nextMode
}

function toggleQuickPlatform(id: UCASSourcePlatform) {
  activeQuickPlatformId.value = activeQuickPlatformId.value === id ? null : id
}

function showManualAssist(options: {
  url: string
  platform: ImportPlatformMeta
  reason: string
  titleHint: string
  exportGuide: string
}) {
  linkAssist.value = {
    url: options.url,
    platform: options.platform,
    reason: options.reason,
    titleHint: options.titleHint,
    exportGuide: options.exportGuide || options.platform.exportGuide
  }
}

async function submitLink() {
  if (fetchingLink.value) return
  if (!linkInput.value.trim()) return
  localError.value = ''
  linkError.value = ''
  linkAssist.value = null

  const recognition = linkRecognition.value
  const platform = recognition.platform
  if (!recognition.valid || !recognition.normalizedUrl) {
    linkError.value = recognition.error || '链接格式不正确，请检查后重试'
    return
  }
  const normalizedUrl = recognition.normalizedUrl || linkInput.value.trim()
  const extractedTitleHint = recognition.extractedTitle || ''

  fetchingLink.value = true
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), LINK_FETCH_TIMEOUT_MS)
  try {
    const response = await fetch(`${resolvedApiBase.value}/v1/import/fetch-link`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ url: normalizedUrl }),
      signal: controller.signal
    })

    let envelope: FetchLinkEnvelope | null = null
    try {
      envelope = (await response.json()) as FetchLinkEnvelope
    } catch {
      envelope = null
    }

    if (envelope && typeof envelope.code === 'number' && envelope.code !== 0) {
      linkError.value = envelope.message || '链接解析失败，请稍后重试或改用文件上传。'
      return
    }

    const data = envelope && envelope.code === 0 ? envelope.data : undefined
    const mergedTitleHint = data?.title_hint || extractedTitleHint
    if (data?.status === 'extracted' && data.content) {
      emit('analyze', {
        content: data.content,
        fileName: data.title || '分享链接导入',
        sourceKind: 'link',
        sourceUrl: data.normalized_url || normalizedUrl,
        platformHint: data.detected_platform || platform?.id || null,
        titleHint: mergedTitleHint || undefined
      })
      return
    }

    if (data?.status === 'manual_assist' && platform) {
      showManualAssist({
        url: data.normalized_url || normalizedUrl,
        platform,
        reason: data.reason || '该分享页依赖浏览器动态渲染或登录态，暂无法服务端直抓正文。',
        titleHint: mergedTitleHint,
        exportGuide: data.export_guide || ''
      })
      return
    }

    if (platform) {
      showManualAssist({
        url: normalizedUrl,
        platform,
        reason: data?.reason || '服务端暂时无法直接抓取该分享页正文，请按平台指引导出后上传或粘贴。',
        titleHint: mergedTitleHint,
        exportGuide: data?.export_guide || ''
      })
      return
    }

    linkError.value = envelope?.message || '链接解析失败，请稍后重试或改用文件上传。'
  } catch {
    if (platform) {
      showManualAssist({
        url: normalizedUrl,
        platform,
        reason: '解析请求超时或网络暂不可达，已为你准备好该平台的导出指引，可先导出文件或粘贴对话继续导入。',
        titleHint: extractedTitleHint,
        exportGuide: ''
      })
      return
    }
    linkError.value = '网络异常，暂时无法解析该链接，请检查网络后重试。'
  } finally {
    clearTimeout(timer)
    fetchingLink.value = false
  }
}

function onLinkKeydown(event: KeyboardEvent) {
  if (event.isComposing || event.shiftKey) return
  event.preventDefault()
  void submitLink()
}

function triggerFilePicker() {
  fileInputRef.value?.click()
}

function onDropzoneKeydown(event: KeyboardEvent) {
  if (event.key === 'Enter' || event.key === ' ') {
    event.preventDefault()
    triggerFilePicker()
  }
}

function onDragEnter(event: DragEvent) {
  event.preventDefault()
  dragDepth.value += 1
  isDragging.value = true
}

function onDragOver(event: DragEvent) {
  event.preventDefault()
}

function onDragLeave(event: DragEvent) {
  event.preventDefault()
  dragDepth.value = Math.max(0, dragDepth.value - 1)
  if (dragDepth.value === 0) isDragging.value = false
}

function onDrop(event: DragEvent) {
  event.preventDefault()
  dragDepth.value = 0
  isDragging.value = false
  const file = event.dataTransfer?.files?.[0]
  if (file) void readFile(file)
}

function onFileChange(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (file) void readFile(file)
  input.value = ''
}

function hasAllowedExtension(name: string): boolean {
  const lower = name.toLowerCase()
  return ALLOWED_EXTENSIONS.some(ext => lower.endsWith(ext))
}

async function readFile(file: File) {
  localError.value = ''
  if (!hasAllowedExtension(file.name)) {
    localError.value = `不支持的文件类型：${file.name}。仅支持 .json / .md / .txt / .html / .htm 文件。`
    return
  }
  if (file.size > MAX_FILE_SIZE) {
    localError.value = `文件过大：${file.name}（${(file.size / 1024 / 1024).toFixed(1)}MB），请控制在 20MB 以内。`
    return
  }
  try {
    const content = await file.text()
    if (!content.trim()) {
      localError.value = `文件内容为空：${file.name}，请更换包含对话记录的文件。`
      return
    }
    emit('analyze', {
      content,
      fileName: file.name,
      sourceKind: 'file',
      ...linkAnalysisMeta()
    })
  } catch {
    localError.value = `读取文件失败：${file.name}，请重试或改用直接粘贴文本。`
  }
}

function submitPaste() {
  const content = pasteText.value
  if (!content.trim()) return
  localError.value = ''
  emit('analyze', { content, sourceKind: 'paste', ...linkAnalysisMeta() })
}

function clearPaste() {
  pasteText.value = ''
  localError.value = ''
}

function useSample() {
  localError.value = ''
  linkError.value = ''
  emit('analyze', {
    content: sampleDialogue,
    fileName: '3d-solar-system-sample.md',
    sourceKind: 'sample',
    titleHint: '3D 太阳系交互网页'
  })
}
</script>

<template>
  <section class="fc-card mx-auto max-w-[780px] p-5 sm:p-8">
    <div
      v-if="pendingLinkContext"
      class="mb-4 flex flex-wrap items-center gap-x-2 gap-y-1.5 rounded-[4px] border border-[#CDE5D5] bg-[#F3FAF5] px-3 py-2 text-[11px] leading-relaxed text-[#2F6B4A]"
    >
      <span class="shrink-0 font-semibold">已关联来源链接：</span>
      <span class="flex min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
        <span class="inline-flex min-w-0 items-center gap-1.5">
          <img
            :src="pendingLinkContext.platform.iconUrl"
            alt=""
            width="16"
            height="16"
            class="h-4 w-4 shrink-0 object-contain"
            decoding="async"
          >
          <span class="shrink-0 font-medium text-[#222222]">{{ pendingLinkContext.platform.label }}</span>
        </span>
        <span
          v-if="pendingLinkContext.titleHint"
          class="min-w-0 max-w-full break-all rounded-[3px] bg-white px-1.5 py-0.5 text-[11px] font-medium text-[#2F6B4A]"
        >
          标题线索：{{ pendingLinkContext.titleHint }}
        </span>
        <span
          class="min-w-0 max-w-full break-all font-mono text-[11px] text-[#606060]"
          :title="pendingLinkContext.url"
        >
          {{ pendingLinkContext.url }}
        </span>
      </span>
      <button
        type="button"
        class="shrink-0 rounded-[3px] px-2 py-1 text-[11px] font-semibold text-[#2F6B4A] transition-colors hover:bg-[#E3F3E9]"
        @click="clearPendingLink"
      >
        解除关联
      </button>
    </div>

    <div
      role="tablist"
      aria-label="导入来源方式"
      class="grid grid-cols-3 gap-1 rounded-[6px] border border-[#E8E8E8] bg-[#F7F7F7] p-1"
    >
      <button
        v-for="(mode, index) in modes"
        :id="`import-tab-${mode.id}`"
        :key="mode.id"
        type="button"
        role="tab"
        :aria-selected="activeMode === mode.id"
        :aria-controls="`import-panel-${mode.id}`"
        :tabindex="activeMode === mode.id ? 0 : -1"
        class="min-w-0 rounded-[4px] px-2 py-2 text-xs font-semibold transition-colors"
        :class="activeMode === mode.id
          ? 'bg-white text-[#222222] shadow-[0_1px_2px_rgba(0,0,0,0.08)]'
          : 'text-[#606060] hover:text-[#222222]'"
        @click="switchMode(mode.id)"
        @keydown="onTabKeydown($event, index)"
      >
        {{ mode.label }}
      </button>
    </div>

    <div
      v-if="activeMode === 'file'"
      id="import-panel-file"
      role="tabpanel"
      aria-labelledby="import-tab-file"
      class="mt-4 min-w-0"
    >
      <div
        role="button"
        tabindex="0"
        :aria-label="isDragging ? '松开鼠标导入文件' : '拖拽对话导出文件到这里，或点击选择文件'"
        class="flex min-h-[250px] cursor-pointer flex-col items-center justify-center gap-4 rounded-[6px] border-2 border-dashed px-4 py-8 text-center transition-colors focus-visible:outline focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-[rgba(250,92,92,0.5)]"
        :class="isDragging
          ? 'border-[#FA5C5C] bg-[#FFF5F5]'
          : 'border-[#D4D4D4] bg-[#FAFAFA] hover:border-[#FA5C5C]/60 hover:bg-[#FFF9F9]'"
        @click="triggerFilePicker"
        @keydown="onDropzoneKeydown"
        @dragenter="onDragEnter"
        @dragover="onDragOver"
        @dragleave="onDragLeave"
        @drop="onDrop"
      >
        <div class="flex h-[52px] w-[52px] items-center justify-center rounded-full bg-[#FFF0F0] text-[#FA5C5C]">
          <svg width="26" height="26" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z" />
            <path d="M14 3v5h5" />
            <path d="M12 17v-5" />
            <path d="M9.5 14.5 12 12l2.5 2.5" />
          </svg>
        </div>

        <p class="max-w-[520px] text-sm font-medium leading-relaxed text-[#222222] sm:text-base">
          {{ isDragging ? '松开鼠标，立即在本地智能识别' : '拖拽对话导出文件到这里，或点击选择文件' }}
        </p>

        <div class="flex flex-wrap justify-center gap-2">
          <span
            v-for="item in formatHints"
            :key="item.ext"
            class="inline-flex items-center gap-1.5 rounded-full border border-[#E8E8E8] bg-white px-2.5 py-1 text-[11px] leading-none text-[#606060]"
          >
            <code class="font-mono text-[11px] font-semibold text-[#FA5C5C]">{{ item.ext }}</code>
            <span>{{ item.label }}</span>
          </span>
        </div>

        <p class="text-xs leading-relaxed text-[#8A8A93]">
          最大 20MB，文件仅在当前浏览器内存解析
        </p>

        <input
          ref="fileInputRef"
          type="file"
          accept=".json,.md,.txt,.html,.htm,application/json,text/markdown,text/html,text/plain"
          class="hidden"
          @click.stop
          @change="onFileChange"
        >
      </div>
    </div>

    <div
      v-else-if="activeMode === 'link'"
      id="import-panel-link"
      role="tabpanel"
      aria-labelledby="import-tab-link"
      class="mt-4 min-w-0"
    >
      <div class="flex flex-col gap-2 sm:flex-row sm:items-start">
        <div class="flex min-w-0 flex-1 items-start gap-2 rounded-[3px] border border-[#D4D4D4] bg-white px-2.5 py-2 focus-within:border-[#FA5C5C] focus-within:ring-2 focus-within:ring-[rgba(250,92,92,0.12)]">
          <span class="mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center">
            <img
              v-if="linkRecognition.platform"
              :src="linkRecognition.platform.iconUrl"
              alt=""
              width="20"
              height="20"
              class="h-5 w-5 object-contain"
              decoding="async"
            >
            <svg
              v-else
              width="20"
              height="20"
              viewBox="0 0 24 24"
              fill="none"
              stroke="#858585"
              stroke-width="1.8"
              stroke-linecap="round"
              stroke-linejoin="round"
              aria-hidden="true"
              class="h-5 w-5"
            >
              <path d="M10 13a5 5 0 0 0 7.07 0l2.12-2.12a5 5 0 0 0-7.07-7.07L10.9 4.9" />
              <path d="M14 11a5 5 0 0 0-7.07 0L4.81 13.12a5 5 0 0 0 7.07 7.07l1.22-1.22" />
            </svg>
          </span>
          <label for="share-link-input" class="sr-only">分享链接或分享口令</label>
          <textarea
            id="share-link-input"
            v-model="linkInput"
            rows="2"
            autocomplete="off"
            spellcheck="false"
            class="min-h-[40px] min-w-0 flex-1 resize-none border-0 bg-transparent p-0 text-[13px] leading-relaxed text-[#222222] outline-none placeholder:text-[#A3A3A3]"
            placeholder="直接粘贴分享链接，或整段分享口令，如：【WorkBuddy】标题 + https://workbuddy.link/..."
            @keydown.enter="onLinkKeydown"
          />
        </div>
        <button
          type="button"
          class="fc-btn fc-btn-primary w-full shrink-0 whitespace-normal sm:w-auto"
          :disabled="fetchingLink || !linkInput.trim()"
          @click="submitLink"
        >
          {{ fetchingLink ? '智能解析中（支持动态渲染）…' : '分析并抓取链接 →' }}
        </button>
      </div>

      <div v-if="hasLinkInput" class="mt-2" role="status" aria-live="polite">
        <div
          v-if="linkRecognition.valid && linkRecognition.platform"
          class="min-w-0 rounded-[3px] bg-[#ECFDF5] px-2.5 py-2 text-[11px] leading-relaxed"
        >
          <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
            <span class="fc-badge inline-flex shrink-0 items-center gap-1 bg-white text-[#15803D]">
              <img
                :src="linkRecognition.platform.iconUrl"
                alt=""
                width="14"
                height="14"
                class="h-3.5 w-3.5 shrink-0 object-contain"
                decoding="async"
              >
              已识别为 {{ linkRecognition.platform.label }}
            </span>
            <span
              v-if="linkRecognition.fromRichText && linkRecognition.extractedTitle"
              class="fc-badge min-w-0 max-w-full break-all bg-white text-[#2F6B4A]"
            >
              提取标题：{{ linkRecognition.extractedTitle }}
            </span>
          </div>
          <p
            v-if="linkRecognition.fromRichText && linkRecognition.normalizedUrl"
            class="mt-1.5 break-all font-mono text-[11px] leading-relaxed text-[#444444]"
          >
            提取链接：{{ linkRecognition.normalizedUrl }}
          </p>
          <p class="mt-1.5 break-words text-[#2F6B4A]">
            {{ linkRecognition.platform.exportGuide }}
          </p>
        </div>
        <div
          v-else
          class="flex items-start gap-1.5 rounded-[3px] bg-[#FFF6E0] px-2.5 py-2 text-[11px] leading-relaxed text-[#B45309]"
        >
          <svg class="mt-0.5 h-3.5 w-3.5 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
            <circle cx="12" cy="12" r="9" />
            <path d="M12 8v5" />
            <path d="M12 16h.01" />
          </svg>
          <span class="min-w-0 break-words">{{ linkWarnText }}</span>
        </div>
      </div>

      <div
        v-if="linkAssist"
        class="mt-4 min-w-0 rounded-[6px] border border-[#E5E7EB] bg-[#FBFBFC] p-4"
      >
        <div class="flex items-start gap-3">
          <img
            :src="linkAssist.platform.iconUrl"
            alt=""
            width="24"
            height="24"
            class="mt-0.5 h-6 w-6 shrink-0 object-contain"
            decoding="async"
          >
          <div class="min-w-0 flex-1">
            <div class="flex flex-wrap items-center gap-x-2 gap-y-1">
              <span class="text-sm font-semibold text-[#222222]">{{ linkAssist.platform.label }}</span>
              <span class="fc-badge bg-[#FFF6E0] text-[#B45309]">需手动辅助导入</span>
            </div>
            <p v-if="linkAssist.titleHint" class="mt-1 break-words text-xs font-medium leading-relaxed text-[#222222]">
              标题线索：{{ linkAssist.titleHint }}
            </p>
            <p class="mt-1 break-all font-mono text-[11px] leading-relaxed text-[#606060]">
              {{ linkAssist.url }}
            </p>
          </div>
        </div>

        <p class="mt-3 break-words text-xs leading-relaxed text-[#606060]">{{ linkAssist.reason }}</p>

        <div class="mt-3 rounded-[4px] border border-[#E8E8E8] bg-white p-3">
          <p class="text-[11px] font-semibold text-[#222222]">专属导出指引</p>
          <p class="mt-1 break-words text-[11px] leading-relaxed text-[#606060]">{{ linkAssist.exportGuide }}</p>
        </div>

        <div class="mt-3 flex flex-col gap-2 sm:flex-row sm:flex-wrap">
          <button
            type="button"
            class="fc-btn fc-btn-sm fc-btn-primary w-full whitespace-normal text-center sm:w-auto"
            @click="attachPendingLink(linkAssist.url, linkAssist.platform, 'file', linkAssist.titleHint)"
          >
            上传导出文件并关联此链接 →
          </button>
          <button
            type="button"
            class="fc-btn fc-btn-sm fc-btn-secondary w-full whitespace-normal text-center sm:w-auto"
            @click="attachPendingLink(linkAssist.url, linkAssist.platform, 'paste', linkAssist.titleHint)"
          >
            粘贴对话内容并关联此链接 →
          </button>
        </div>
      </div>

      <div class="mt-5 min-w-0">
        <p class="text-xs font-semibold text-[#606060]">主流智能体导出与分享速查</p>
        <div class="mt-2 flex flex-wrap gap-1.5">
          <button
            v-for="platform in quickPlatforms"
            :key="platform.id"
            type="button"
            class="inline-flex items-center gap-1.5 rounded-full border px-2.5 py-1 text-[11px] leading-none transition-colors"
            :class="activeQuickPlatformId === platform.id
              ? 'border-[#FA5C5C] bg-[#FFF5F5] text-[#222222]'
              : 'border-[#E8E8E8] bg-white text-[#606060] hover:border-[#CFCFCF] hover:bg-[#FAFAFA]'"
            :aria-pressed="activeQuickPlatformId === platform.id"
            @click="toggleQuickPlatform(platform.id)"
          >
            <img
              :src="platform.iconUrl"
              alt=""
              width="16"
              height="16"
              class="h-4 w-4 shrink-0 object-contain"
              loading="lazy"
              decoding="async"
            >
            <span>{{ platform.label }}</span>
          </button>
        </div>

        <div
          v-if="activeQuickPlatform"
          class="mt-2 min-w-0 rounded-[4px] border border-[#EFEFEF] bg-[#FAFAFA] px-3 py-2.5"
        >
          <p class="flex items-center gap-1.5 text-[11px] font-semibold text-[#222222]">
            <img
              :src="activeQuickPlatform.iconUrl"
              alt=""
              width="16"
              height="16"
              class="h-4 w-4 shrink-0 object-contain"
              loading="lazy"
              decoding="async"
            >
            <span>{{ activeQuickPlatform.label }} 导出与分享</span>
          </p>
          <p class="mt-1.5 break-words text-[11px] leading-relaxed text-[#606060]">
            <span class="font-semibold text-[#222222]">导出：</span>{{ activeQuickPlatform.exportGuide }}
          </p>
          <p
            v-if="activeQuickPlatform.shareExample"
            class="mt-1 break-all font-mono text-[11px] leading-relaxed text-[#606060]"
          >
            分享示例：{{ activeQuickPlatform.shareExample }}
          </p>
        </div>
      </div>
    </div>

    <div
      v-else
      id="import-panel-paste"
      role="tabpanel"
      aria-labelledby="import-tab-paste"
      class="mt-4 min-w-0"
    >
      <div class="rounded-[6px] border border-[#EFEFEF] bg-[#FAFAFA] p-3 sm:p-4">
        <label for="paste-dialogue-input" class="mb-2 block text-xs font-semibold text-[#222222]">
          粘贴对话内容或导出源码
        </label>
        <textarea
          id="paste-dialogue-input"
          v-model="pasteText"
          rows="10"
          class="fc-input font-mono text-xs"
          placeholder="粘贴 User: / Assistant: 对话记录、导出的 JSON、Markdown 研报或单文件 HTML 源码…"
        />
        <div class="mt-3 flex flex-wrap items-center justify-between gap-3">
          <button
            type="button"
            class="fc-btn fc-btn-sm fc-btn-ghost"
            :disabled="!pasteText"
            @click="clearPaste"
          >
            清空
          </button>
          <button
            type="button"
            class="fc-btn fc-btn-primary"
            :disabled="!pasteText.trim()"
            @click="submitPaste"
          >
            开始智能识别 →
          </button>
        </div>
      </div>
    </div>

    <div
      v-if="errorMessage"
      role="alert"
      class="mt-4 flex items-start gap-2 rounded-[6px] border border-[#F5C2C2] bg-[#FFF5F5] px-3.5 py-3 text-xs leading-relaxed text-[#B42318] sm:text-sm"
    >
      <svg class="mt-0.5 h-4 w-4 shrink-0" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">
        <circle cx="12" cy="12" r="9" />
        <path d="M12 8v5" />
        <path d="M12 16h.01" />
      </svg>
      <span class="min-w-0 break-words">{{ errorMessage }}</span>
    </div>

    <div class="mt-5 flex flex-wrap items-center justify-between gap-3">
      <p v-if="activeMode !== 'file'" class="min-w-0 flex-1 text-[11px] leading-relaxed text-[#8A8A93]">{{ activeModeHint }}</p>
      <span v-else class="text-xs text-[#8A8A93]">手头没有现成文件？</span>
      <button
        type="button"
        class="fc-btn fc-btn-sm fc-btn-secondary shrink-0"
        @click="useSample"
      >
        体验示例对话
      </button>
    </div>

    <div v-if="activeMode !== 'link'" class="mt-6 border-t border-black/[0.06] pt-5">
      <p class="text-xs font-semibold text-[#52525B]">支持自动识别主流平台导出</p>
      <div class="mt-3 space-y-3">
        <div v-for="group in trustGroups" :key="group.key" class="min-w-0">
          <p class="text-[11px] font-medium text-[#8A8A93]">{{ group.title }}</p>
          <div class="mt-1.5 flex flex-wrap items-center gap-x-4 gap-y-2">
            <span
              v-for="platform in group.items"
              :key="platform.id"
              class="inline-flex items-center gap-1.5 text-xs text-[#52525B]"
            >
              <img
                :src="platform.iconUrl"
                :alt="platform.label"
                width="18"
                height="18"
                loading="lazy"
                decoding="async"
                class="h-[18px] w-[18px] shrink-0 object-contain"
              >
              <span>{{ platform.label }}</span>
            </span>
          </div>
        </div>
      </div>
    </div>
  </section>
</template>
