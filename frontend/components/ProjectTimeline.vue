<script setup lang="ts">
// 模块职责：作品详情页的「创作对话」时间轴——逐轮渲染用户/模型/System 消息卡片，
//   富产物卡片（HTML 源码 / Markdown 全文）、思考过程折叠、复制提示词、从此轮分叉、
//   展示此对话切换与「设为默认展示」作者操作。
// 渲染模式：随 /p/[slug] SSR 直出；复制/折叠等交互仅在客户端事件中触发，SSR 安全。
// 关键数据流：props 输入 nodes / artifacts / activeArtifactId / defaultDisplayArtifactId；
//   nodeRichContentMap 一次性预计算每轮富产物信息（替代模板内多次重复解析）；
//   分叉、默认展示设置、产物切换与富文本阅读全部经 emits 交还父页面执行写操作。
// 安全边界：组件零网络请求；demo 兜底（usingDemoFallback）与非 UUID 节点隐藏分叉入口；
//   所有文本走插值输出，无原始 HTML 注入。
import {
  PROJECT_UUID_RE,
  detectNodeRichContent,
  formatLatency,
  nodeTokenTotal
} from '~/utils/publicProject'
import type { RichContentInfo } from '~/utils/publicProject'
import type { PublicArtifact, PublicProject, PublicProjectNode } from '~/utils/demoProject'

const props = defineProps<{
  project: PublicProject
  nodes: PublicProjectNode[]
  artifacts: PublicArtifact[]
  activeArtifactId: string
  defaultDisplayArtifactId: string
  sandboxOrigin: string
  usingDemoFallback: boolean
  forking: boolean
  promotingNodeId: string
  promoteMessage: string
}>()

const emit = defineEmits<{
  (e: 'toggle-artifact', artifactId?: string): void
  (e: 'fork', nodeId: string): void
  (e: 'promote-default', nodeId: string): void
  (e: 'open-rich', info: RichContentInfo): void
}>()

// ==================== 1. 富产物信息预计算 ====================
function resolveSandboxUrl(artifact: PublicArtifact | null): string {
  if (!artifact) return ''
  if (artifact.sandbox_url) return artifact.sandbox_url
  if (PROJECT_UUID_RE.test(artifact.id)) return `${props.sandboxOrigin}/render/${encodeURIComponent(artifact.id)}`
  return ''
}

// 每轮只解析一次（此前模板内对同一节点重复调用多达 11 次）；节点或产物变化时整体重算。
const nodeRichContentMap = computed<Map<string, RichContentInfo | null>>(() => {
  const map = new Map<string, RichContentInfo | null>()
  for (const node of props.nodes) {
    map.set(node.id, detectNodeRichContent(node, props.artifacts, resolveSandboxUrl))
  }
  return map
})

function richInfo(node: PublicProjectNode): RichContentInfo | null {
  return nodeRichContentMap.value.get(node.id) || null
}

// ==================== 2. 展示切换与默认版本徽标 ====================
const totalTokens = computed(() => props.nodes.reduce((sum, node) => sum + nodeTokenTotal(node), 0))

function nodeCanShowArtifact(node: PublicProjectNode): boolean {
  if (!node.artifact_id) return false
  return props.artifacts.some((artifact) => artifact.id === node.artifact_id)
}

function isActiveNodeArtifact(node: PublicProjectNode): boolean {
  return Boolean(node.artifact_id && node.artifact_id === props.activeArtifactId)
}

// 「当前默认展示」只认初始默认版本（default_artifact_id / default_node_id 优先，见 pickInitialArtifactId），
// 与「✓ 已设为默认展示」（default_node_id 精确匹配）指向同一轮，不再出现两轮各挂一个默认徽标的冲突。
function isDefaultDisplayNodeArtifact(node: PublicProjectNode): boolean {
  return Boolean(node.artifact_id && node.artifact_id === props.defaultDisplayArtifactId)
}

// ==================== 3. 思考过程折叠（aria-expanded 与 details 同步） ====================
const reasoningOpenIds = ref<Set<string>>(new Set())

function onReasoningToggle(nodeId: string, event: Event) {
  const open = Boolean((event.target as HTMLDetailsElement | null)?.open)
  const next = new Set(reasoningOpenIds.value)
  if (open) next.add(nodeId)
  else next.delete(nodeId)
  reasoningOpenIds.value = next
}

// ==================== 4. 复制提示词 ====================
const copiedPromptNodeId = ref('')
let promptCopyTimer: ReturnType<typeof setTimeout> | null = null

async function copyPrompt(node: PublicProjectNode) {
  if (typeof navigator === 'undefined' || !navigator.clipboard) return
  try {
    await navigator.clipboard.writeText(node.content || '')
    copiedPromptNodeId.value = node.id
    if (promptCopyTimer) clearTimeout(promptCopyTimer)
    promptCopyTimer = setTimeout(() => {
      if (copiedPromptNodeId.value === node.id) copiedPromptNodeId.value = ''
      promptCopyTimer = null
    }, 1800)
  } catch {
    copiedPromptNodeId.value = ''
  }
}

onBeforeUnmount(() => {
  if (promptCopyTimer) {
    clearTimeout(promptCopyTimer)
    promptCopyTimer = null
  }
})
</script>

<template>
  <section class="mt-7">
    <div class="mb-3 flex items-center justify-between gap-2">
      <h2 class="text-sm font-bold text-[#18181B]">创作对话</h2>
      <span class="fc-num text-xs text-[#8A8A93]">
        {{ nodes.length }} 轮对话<template v-if="totalTokens > 0">，{{ totalTokens.toLocaleString() }} Token</template>
      </span>
    </div>
    <p
      v-if="promoteMessage"
      class="mb-3 rounded-[6px] border border-[#16A34A]/25 bg-[#ECFDF5] px-3 py-2 text-[11.5px] font-medium text-[#15803D]"
      role="status"
    >
      {{ promoteMessage }}
    </p>

    <div v-if="nodes.length" class="flex flex-col gap-3">
      <article
        v-for="node in nodes"
        :key="node.id"
        class="turn-card"
        :class="{
          'turn-card-active': node.role === 'assistant' && isActiveNodeArtifact(node),
          'turn-card-user': node.role === 'user'
        }"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div class="flex flex-wrap items-center gap-1.5">
            <span
              class="fc-badge"
              :class="
                node.role === 'user'
                  ? 'bg-[#F2F1ED] text-[#52525B]'
                  : node.role === 'system'
                    ? 'bg-[#EEF2F6] text-[#475569]'
                    : 'bg-[#FFF1F2] text-[#BE123C]'
              "
            >
              {{ node.role === 'user' ? '我' : node.role === 'assistant' ? '模型回复' : 'System Prompt' }}
            </span>
            <span
              v-if="node.branch_label && node.branch_label !== 'main'"
              class="text-[11px] text-[#8A8A93]"
            >
              {{ node.branch_label }}
            </span>
          </div>
          <div class="flex items-center gap-1.5">
            <ModelCostBadge
              v-if="node.role === 'assistant' && node.model_name"
              :model-name="node.model_name"
              :cost="node.est_cost_cny"
            />
            <span v-else-if="node.role === 'assistant'" class="text-[11px] text-[#858585]">AI 助手</span>
            <button
              v-if="node.role === 'user' || node.role === 'system'"
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm"
              @click="copyPrompt(node)"
            >
              {{ copiedPromptNodeId === node.id ? '已复制' : '复制提示词' }}
            </button>
            <button
              v-if="!usingDemoFallback && PROJECT_UUID_RE.test(node.id)"
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm"
              :disabled="forking"
              @click="emit('fork', node.id)"
            >
              从此轮分叉
            </button>
          </div>
        </div>

        <template v-if="richInfo(node)">
          <p v-if="richInfo(node)!.introText" class="turn-content">
            {{ richInfo(node)!.introText }}
          </p>
          <button
            type="button"
            class="rich-artifact-card"
            :class="richInfo(node)!.kind === 'html' ? 'rich-artifact-html' : 'rich-artifact-md'"
            @click="emit('open-rich', richInfo(node)!)"
          >
            <span class="rich-artifact-icon" aria-hidden="true">
              {{ richInfo(node)!.kind === 'html' ? '</>' : 'MD' }}
            </span>
            <span class="min-w-0 flex-1 text-left">
              <span class="block text-xs font-bold tracking-tight">
                {{ richInfo(node)!.kind === 'html' ? 'HTML 源码' : 'Markdown 原文' }}
                <template v-if="richInfo(node)!.title"> · {{ richInfo(node)!.title }}</template>
              </span>
              <span class="fc-num mt-0.5 block text-[11px] opacity-75">
                {{ richInfo(node)!.lines }} 行，{{ richInfo(node)!.chars.toLocaleString() }} 字
              </span>
            </span>
            <span class="shrink-0 text-xs font-semibold">{{ richInfo(node)!.kind === 'html' ? '查看源码' : '阅读全文' }}</span>
          </button>
        </template>
        <p v-else class="turn-content">{{ node.content }}</p>

        <details
          v-if="node.reasoning"
          class="turn-reasoning"
          @toggle="onReasoningToggle(node.id, $event)"
        >
          <summary :aria-expanded="reasoningOpenIds.has(node.id)">查看思考过程</summary>
          <p class="mt-1.5 whitespace-pre-wrap">{{ node.reasoning }}</p>
        </details>

        <footer
          v-if="node.role === 'assistant' && (nodeTokenTotal(node) || node.latency_ms || nodeCanShowArtifact(node))"
          class="flex flex-wrap items-center gap-2 border-t border-[#EFEFEF] pt-2 text-[11px] text-[#858585]"
        >
          <span v-if="nodeTokenTotal(node)" class="fc-num">Token {{ nodeTokenTotal(node).toLocaleString() }}</span>
          <span v-if="node.ttft_ms" class="fc-num">首字 {{ formatLatency(node.ttft_ms) }}</span>
          <span v-if="node.latency_ms" class="fc-num">耗时 {{ formatLatency(node.latency_ms) }}</span>
          <button
            v-if="nodeCanShowArtifact(node)"
            type="button"
            class="turn-artifact-btn"
            :class="{ active: isActiveNodeArtifact(node) }"
            :aria-pressed="isActiveNodeArtifact(node)"
            :disabled="isActiveNodeArtifact(node) && isDefaultDisplayNodeArtifact(node)"
            @click="emit('toggle-artifact', node.artifact_id)"
          >
            {{
              isActiveNodeArtifact(node) && isDefaultDisplayNodeArtifact(node)
                ? '当前默认展示'
                : isActiveNodeArtifact(node)
                  ? '取消展示此对话'
                  : '展示此对话'
            }}
          </button>
          <template v-if="project.is_owner && PROJECT_UUID_RE.test(node.id) && nodeCanShowArtifact(node)">
            <span
              v-if="node.id === project.default_node_id"
              class="inline-flex items-center gap-1 rounded-[6px] border border-[#16A34A]/25 bg-[#ECFDF5] px-2 py-1 text-[10.5px] font-semibold text-[#15803D]"
            >
              ✓ 已设为默认展示
            </span>
            <button
              v-else
              type="button"
              class="fc-btn fc-btn-secondary fc-btn-sm"
              :disabled="promotingNodeId === node.id"
              @click="emit('promote-default', node.id)"
            >
              {{ promotingNodeId === node.id ? '设置中…' : '设为默认展示' }}
            </button>
          </template>
        </footer>
      </article>
    </div>
    <div v-else class="fc-card px-4 py-8 text-center text-xs text-[#858585]">
      该作品暂无公开的对话过程记录。
    </div>
  </section>
</template>

<style scoped>
.turn-card {
  border: 1px solid rgba(24, 24, 27, 0.08);
  border-radius: 8px;
  background: #ffffff;
  padding: 14px 16px;
  transition: border-color 0.15s ease, background-color 0.15s ease, box-shadow 0.15s ease;
}

.turn-card-user {
  background: #faf9f6;
}

.turn-card-active {
  border-color: rgba(229, 72, 77, 0.35);
  background: #fffdfd;
  box-shadow: 0 0 0 1px rgba(229, 72, 77, 0.12);
}

.turn-content {
  margin: 10px 0 0;
  white-space: pre-wrap;
  word-break: break-word;
  font-size: 13.5px;
  line-height: 1.72;
  color: #27272a;
}

.turn-reasoning {
  margin-top: 10px;
  border-radius: 6px;
  background: #f7f6f3;
  padding: 7px 10px;
  font-size: 12px;
  color: #52525b;
}

.turn-reasoning summary {
  cursor: pointer;
  font-weight: 600;
  color: #52525b;
}

.turn-reasoning[open] summary {
  margin-bottom: 4px;
}

.turn-card footer {
  margin-top: 10px;
}

.turn-artifact-btn {
  margin-left: auto;
  border: 1px solid var(--border);
  border-radius: 6px;
  background: #ffffff;
  padding: 3px 9px;
  font-size: 11px;
  font-weight: 600;
  color: #52525b;
  cursor: pointer;
  transition: border-color 0.15s ease, color 0.15s ease, background-color 0.15s ease;
}

.turn-artifact-btn:hover {
  border-color: #c7c4bc;
  color: #18181b;
}

.turn-artifact-btn.active {
  border-color: rgba(229, 72, 77, 0.35);
  background: #fff1f2;
  color: #be123c;
}

.turn-artifact-btn:disabled {
  cursor: default;
  opacity: 0.78;
}

.rich-artifact-card {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 12px;
  margin-top: 8px;
  border-radius: 6px;
  border: 1px solid rgba(24, 24, 27, 0.08);
  padding: 12px 14px;
  cursor: pointer;
  transition: transform 0.14s ease, box-shadow 0.14s ease, border-color 0.14s ease;
}

.rich-artifact-card:hover {
  transform: translateY(-1px);
  box-shadow: var(--shadow-card);
}

.rich-artifact-html {
  background: #fff8f1;
  border-color: #fed7aa;
  color: #9a3412;
}

.rich-artifact-html:hover {
  border-color: #fb923c;
}

.rich-artifact-md {
  background: #f5f7fb;
  border-color: #cbd5e1;
  color: #1e3a5f;
}

.rich-artifact-md:hover {
  border-color: #94a3b8;
}

.rich-artifact-icon {
  display: flex;
  height: 40px;
  width: 48px;
  flex-shrink: 0;
  align-items: center;
  justify-content: center;
  border-radius: 5px;
  background: rgba(255, 255, 255, 0.92);
  border: 1px solid rgba(24, 24, 27, 0.08);
  font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
  font-size: 13px;
  font-weight: 800;
}
</style>