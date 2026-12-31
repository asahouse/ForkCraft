<script setup lang="ts">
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
  { id: 'n3', role: 'user', label: '问题排查：外部资源加载失败', tokens: 240, pruned: true },
  { id: 'n4', role: 'assistant', label: '修复资源并保留深空视觉风格', tokens: 1680, pruned: false }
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
    model: 'claude-sonnet-4（本地密钥）',
    provider: '本地浏览器密钥',
    status: '待配置密钥',
    ttft: '-',
    estCost: '自付',
    badge: '本地密钥'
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
    <div class="fc-card flex flex-col gap-3 p-4 sm:flex-row sm:items-center sm:justify-between">
      <div>
        <div class="flex items-center gap-2 text-xs">
          <span class="fc-badge bg-[#F4F4F4] text-[#606060]">作品编号：{{ projectId }}</span>
        </div>
        <h1 class="mt-1.5 text-lg font-bold text-[#222222]">分叉实验与多模型对比工作台</h1>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <span class="fc-badge bg-[#F0FAF3] text-[#16A34A]">
          预计精简轮次可节省 Token：-{{ savedTokensPct }}%
        </span>
        <NuxtLink to="/settings" class="fc-btn fc-btn-secondary px-3 py-1.5 text-xs">
          配置本地密钥
        </NuxtLink>
        <button type="button" disabled class="fc-btn fc-btn-primary px-4 py-1.5 text-xs">
          开始并发对比
        </button>
      </div>
    </div>

    <div class="mt-5 grid grid-cols-1 gap-5 lg:grid-cols-12">
      <aside class="fc-card flex flex-col p-4 lg:col-span-4 xl:col-span-3">
        <div class="flex items-center justify-between border-b border-[#E8E8E8] pb-3">
          <h2 class="text-sm font-bold text-[#222222]">创作过程轮次</h2>
          <span class="text-[11px] text-[#858585]">勾选可精简的轮次</span>
        </div>

        <div class="mt-3 flex-1 space-y-2.5">
          <label
            v-for="node in treeNodes"
            :key="node.id"
            class="flex cursor-pointer items-start gap-2.5 rounded-[3px] border p-3 transition-colors"
            :class="
              node.pruned
                ? 'border-[#F3DFA8] bg-[#FFF9E8] text-[#858585] line-through'
                : 'border-[#E8E8E8] bg-[#F9F9F9] text-[#222222] hover:border-[#DADADA]'
            "
          >
            <input
              v-model="node.pruned"
              type="checkbox"
              class="mt-0.5 h-4 w-4 rounded border-[#DADADA] accent-[#FA5C5C]"
            />
            <div class="min-w-0 flex-1 text-xs">
              <div class="flex items-center justify-between gap-2">
                <span class="font-semibold" :class="node.role === 'user' ? 'text-[#606060]' : 'text-[#FA5C5C]'">
                  {{ node.role === 'user' ? '用户' : '模型' }}
                </span>
                <span class="fc-num text-[11px] text-[#858585]">{{ node.tokens }} tok</span>
              </div>
              <p class="mt-1 leading-relaxed no-underline">{{ node.label }}</p>
            </div>
          </label>
        </div>

        <div class="fc-subpanel mt-4 p-3 text-xs text-[#606060]">
          <p class="font-medium text-[#222222]">小提示</p>
          <p class="mt-1 leading-relaxed">
            勾选并移除无效的排查轮次后，新分支只会携带有效上下文，对比结果会更准确，花费也更低。
          </p>
        </div>
      </aside>

      <section class="lg:col-span-8 xl:col-span-9">
        <div class="grid grid-cols-1 gap-4 xl:grid-cols-3">
          <div v-for="slot in compareSlots" :key="slot.id" class="fc-card flex min-h-[460px] flex-col overflow-hidden">
            <div class="border-b border-[#E8E8E8] bg-white p-3.5">
              <div class="flex items-center justify-between gap-2">
                <span class="fc-num truncate text-xs font-semibold text-[#222222]">{{ slot.model }}</span>
                <span class="fc-badge bg-[#FDECEC] text-[10px] text-[#FA5C5C]">{{ slot.badge }}</span>
              </div>
              <div class="mt-2 flex items-center justify-between text-[11px] text-[#858585]">
                <span>{{ slot.provider }}</span>
                <span class="fc-num">首字 {{ slot.ttft }} · {{ slot.estCost }}</span>
              </div>
            </div>

            <div class="flex flex-1 flex-col items-center justify-center bg-[#F9F9F9] p-6 text-center">
              <div class="flex h-10 w-10 items-center justify-center rounded-[3px] border border-dashed border-[#DADADA] text-[#858585]">
                ◧
              </div>
              <p class="mt-3 text-xs font-medium text-[#222222]">{{ slot.status }}</p>
              <p class="mt-1.5 max-w-[220px] text-[11px] leading-relaxed text-[#858585]">
                生成过程中展示思考与代码，作品完成后自动切换为在线预览。
              </p>
            </div>

            <div class="flex items-center justify-between border-t border-[#E8E8E8] bg-white px-3.5 py-2 text-[11px] text-[#858585]">
              <span>{{ slot.id }}</span>
              <span>效果 / 代码差异 / 文本差异</span>
            </div>
          </div>
        </div>
      </section>
    </div>
  </div>
</template>
