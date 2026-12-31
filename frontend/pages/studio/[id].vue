<script setup lang="ts">
// 本路由在 nuxt.config.ts 中已配置 ssr: false，为纯客户端 SPA 工作台。
// 后续在 SPEC-05 接入 fetch + ReadableStream + AbortController 消费 Go API 并发 SSE。

const route = useRoute()
const projectId = computed(() => String(route.params.id || 'demo'))

interface TreeNode {
  id: string
  role: 'user' | 'assistant'
  label: string
  tokens: number
  pruned: boolean
}

const treeNodes = ref<TreeNode[]>([
  { id: 'n1', role: 'user', label: '初始需求：制作 3D 太阳系交互网页', tokens: 185, pruned: false },
  { id: 'n2', role: 'assistant', label: '生成 v1 版本（存在移动端缩放偏移）', tokens: 1420, pruned: true },
  { id: 'n3', role: 'user', label: '报错排查：CDN 资源加载 404', tokens: 240, pruned: true },
  { id: 'n4', role: 'assistant', label: '修复 CDN 并保留深空视觉风格', tokens: 1680, pruned: false }
])

const compareSlots = ref([
  {
    id: 'slot_0',
    model: 'deepseek-ai/DeepSeek-V3',
    provider: '硅基流动',
    status: '就绪',
    ttft: '420ms',
    estCost: '¥0.015',
    badge: '成本最低'
  },
  {
    id: 'slot_1',
    model: 'qwen-max',
    provider: '阿里云百炼',
    status: '就绪',
    ttft: '380ms',
    estCost: '¥0.048',
    badge: '速度最快'
  },
  {
    id: 'slot_2',
    model: 'claude-sonnet-4（BYOK）',
    provider: '本地浏览器密钥',
    status: '待配置 Key',
    ttft: '-',
    estCost: '自付',
    badge: 'BYOK'
  }
])

const savedTokensPct = computed(() => {
  const total = treeNodes.value.reduce((s, n) => s + n.tokens, 0)
  const pruned = treeNodes.value.filter((n) => n.pruned).reduce((s, n) => s + n.tokens, 0)
  return total === 0 ? 0 : Math.round((pruned / total) * 100)
})
</script>

<template>
  <div class="mx-auto max-w-[1600px] px-4 py-6 sm:px-6 lg:px-8">
    <!-- 顶部工作台工具栏 -->
    <div class="flex flex-col gap-3 rounded-2xl border border-slate-800 bg-slate-900/80 p-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <div class="flex items-center gap-2 text-xs">
          <span class="fc-badge border border-indigo-400/30 bg-indigo-400/10 text-indigo-300">
            纯 SPA 工作台 · ssr: false
          </span>
          <span class="font-mono text-slate-400">project: {{ projectId }}</span>
        </div>
        <h1 class="mt-1.5 text-lg font-bold text-white">分叉实验与跨模型并发对比工作台</h1>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <span class="rounded-lg border border-emerald-400/25 bg-emerald-400/10 px-3 py-1.5 text-xs font-medium text-emerald-300">
          预计裁剪节省 Token：-{{ savedTokensPct }}%
        </span>
        <NuxtLink
          to="/settings"
          class="rounded-lg border border-slate-700 px-3 py-1.5 text-xs text-slate-300 hover:border-cyan-400/40 hover:text-cyan-200 transition-colors"
        >
          配置 BYOK
        </NuxtLink>
        <button
          type="button"
          disabled
          class="cursor-not-allowed rounded-lg bg-cyan-400/40 px-4 py-1.5 text-xs font-semibold text-slate-950"
          title="将在 SPEC-04 / SPEC-05 接入 Go 并发 SSE 流后启用"
        >
          ▶ 并发回放对比（占位骨架）
        </button>
      </div>
    </div>

    <!-- 主体两栏布局：左侧对话树裁剪区 + 右侧并排对比网格 -->
    <div class="mt-5 grid grid-cols-1 gap-5 lg:grid-cols-12">
      <!-- 左侧：对话树与上下文裁剪器 -->
      <aside class="lg:col-span-4 xl:col-span-3 fc-glass flex flex-col rounded-2xl p-4">
        <div class="flex items-center justify-between border-b border-slate-800 pb-3">
          <h2 class="text-sm font-bold text-white">对话树裁剪区</h2>
          <span class="text-[11px] text-slate-400">勾选剔除噪音轮次</span>
        </div>

        <div class="mt-3 flex-1 space-y-2.5">
          <label
            v-for="node in treeNodes"
            :key="node.id"
            class="flex cursor-pointer items-start gap-2.5 rounded-xl border p-3 transition-colors"
            :class="
              node.pruned
                ? 'border-amber-400/30 bg-amber-400/5 text-slate-400 line-through'
                : 'border-slate-800 bg-slate-950/60 text-slate-200 hover:border-slate-700'
            "
          >
            <input
              v-model="node.pruned"
              type="checkbox"
              class="mt-0.5 h-4 w-4 rounded border-slate-600 bg-slate-900 accent-cyan-400"
            />
            <div class="min-w-0 flex-1 text-xs">
              <div class="flex items-center justify-between gap-2">
                <span class="font-semibold" :class="node.role === 'user' ? 'text-indigo-300' : 'text-cyan-300'">
                  {{ node.role === 'user' ? 'User' : 'Assistant' }}
                </span>
                <span class="font-mono text-[11px] text-slate-500">{{ node.tokens }} tok</span>
              </div>
              <p class="mt-1 leading-relaxed no-underline">{{ node.label }}</p>
            </div>
          </label>
        </div>

        <div class="mt-4 rounded-xl border border-slate-800 bg-slate-950/70 p-3 text-xs text-slate-400">
          <p class="font-medium text-slate-300">说明</p>
          <p class="mt-1 leading-relaxed">
            并发回放请求将直接经由 Nginx 代理到 Go API 的 SSE 网关（不经过 Nuxt Node 进程），支持断连秒级中止上游请求。
          </p>
        </div>
      </aside>

      <!-- 右侧：并排多模型对比网格 -->
      <section class="lg:col-span-8 xl:col-span-9">
        <div class="grid grid-cols-1 gap-4 xl:grid-cols-3">
          <div
            v-for="slot in compareSlots"
            :key="slot.id"
            class="fc-glass flex min-h-[460px] flex-col rounded-2xl overflow-hidden"
          >
            <!-- 槽位顶部指标条 -->
            <div class="border-b border-slate-800 bg-slate-900/90 p-3.5">
              <div class="flex items-center justify-between gap-2">
                <span class="truncate font-mono text-xs font-semibold text-white">{{ slot.model }}</span>
                <span class="fc-badge border border-cyan-400/25 bg-cyan-400/10 text-[10px] text-cyan-300">
                  {{ slot.badge }}
                </span>
              </div>
              <div class="mt-2 flex items-center justify-between text-[11px] text-slate-400">
                <span>{{ slot.provider }}</span>
                <span class="font-mono">TTFT: {{ slot.ttft }} · {{ slot.estCost }}</span>
              </div>
            </div>

            <!-- 槽位输出预览占位区 -->
            <div class="flex flex-1 flex-col items-center justify-center p-6 text-center">
              <div class="flex h-10 w-10 items-center justify-center rounded-xl border border-dashed border-slate-700 text-slate-500">
                ◧
              </div>
              <p class="mt-3 text-xs font-medium text-slate-300">{{ slot.status }}</p>
              <p class="mt-1.5 max-w-[220px] text-[11px] leading-relaxed text-slate-500">
                流式生成阶段展示代码与思维链，提取产物后切换为独立安全沙盒实时渲染。
              </p>
            </div>

            <!-- 槽位底部切换条 -->
            <div class="flex items-center justify-between border-t border-slate-800 bg-slate-950/60 px-3.5 py-2 text-[11px] text-slate-500">
              <span>{{ slot.id }}</span>
              <span>效果 / 代码 Diff / 文本 Diff</span>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
