// 模块职责：对比实验室（/studio/[id]）「示例演示模式」的全部静态数据与纯函数。
// 渲染模式：SSR / SPA 通用（纯数据 + 纯函数，不依赖任何浏览器 API 或 Vue 响应式）。
// 关键数据流：页面在 isDemoMode（无项目 ID 或 ID 为 demo）时，用这里的预置结果
//   填充 CompareSlot / 评分 / 压缩抽屉，让未登录访客也能完整体验并发对比流程。
// 安全边界：所有产物 HTML 仅作为字符串传入 SandboxFrame 的 srcdoc，在仅允许脚本的
//   空源（null-origin）沙盒 iframe 中渲染（非远程沙盒域名路径）；本模块不做任何网络请求，
//   也不接触 BYOK 密钥（只接收模型显示名字符串）。

import { DEMO_SOLAR_V1_HTML, DEMO_SOLAR_V2_HTML } from './demoSolar'
import { estimateTokens } from './studio'
import type { CompareSlot, StudioTreeNode } from './studio'

// 构造演示槽位所需的模型选项最小结构（与页面内 ModelOption 结构兼容）。
export interface DemoModelOption {
  id: string
  provider: string
  provider_label: string
  model_name: string
}

// 裁判评分结果结构：与后端 /optimize/judge 返回的 data 字段保持同构，
// 页面的 judgeResult ref 直接复用此类型。
export interface DemoJudgeResult {
  winner_node_id: string
  battle_card_headline: string
  prompt_diagnosis?: { weaknesses?: string[]; suggested_prompt_diff?: string }
  model_rankings: Array<{
    node_id: string
    model_name: string
    overall_score: number
    dimensions: Record<string, number>
    verdict: string
  }>
}

// 压缩结果结构：与 OptimizeDrawer 的 CompressPayload 字段一一对应（结构化兼容，
// 避免 utils 反向依赖组件文件）。
export interface DemoCompressResult {
  optimized_system_prompt: string
  optimized_user_prompt: string
  removed_noise_summary: string[]
  estimated_token_saving_pct: number
  key_constraints_preserved: string[]
}

// 演示模式的上游对话树：模拟「初始需求 → 第 1 版草稿 → 修复问题」三轮迭代，
// Token 数用 estimateTokens 现场估算，保证与裁剪器的统计口径一致。
export const DEMO_UPSTREAM_NODES: StudioTreeNode[] = [
  { id: 'node-1', role: 'user', branch_label: 'main', label: '初始需求', preview: '请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放。', tokens: estimateTokens('请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放。') },
  { id: 'node-2', role: 'assistant', branch_label: 'main', label: '第 1 版草稿', preview: '已生成基础椭圆轨道与行星公转动画，引入了外部脚本依赖。', tokens: estimateTokens('已生成基础椭圆轨道与行星公转动画，引入了外部脚本依赖。') + 640 },
  { id: 'node-3', role: 'user', branch_label: 'main', label: '修复问题', preview: '刚才外部依赖无法加载，请改成零依赖单文件版本并适配 375px 手机屏幕。', tokens: estimateTokens('刚才外部依赖无法加载，请改成零依赖单文件版本并适配 375px 手机屏幕。') }
]

// 演示模式预填的本轮提示词（与上游第 3 轮诉求衔接，突出移动端与重置视角约束）。
export const DEMO_INITIAL_PROMPT =
  '请用单文件 HTML + Canvas 实现深空 3D 太阳系轨道动画，支持鼠标拖拽缩放、手机 375px 无横向滚动条，并在右上角提供重置视角按钮。'

// 演示模式的 5 维评分结果：node_id 与 buildDemoShowcaseSlots 里各槽位的
// metrics.assistant_node_id 对齐，战报导出据此关联评分。
export const DEMO_JUDGE_RESULT: DemoJudgeResult = {
  winner_node_id: 'demo-node-deepseek',
  battle_card_headline: 'DeepSeek-V3 成本最低且完整实现拖拽缩放与 375px 适配，性价比最优',
  prompt_diagnosis: {
    weaknesses: ['未明确指定行星公转速度倍率与暂停/继续控制'],
    suggested_prompt_diff: '+ 增加速度倍率滑块（0.5x–4x）与空格键暂停/继续轨道动画'
  },
  model_rankings: [
    {
      node_id: 'demo-node-deepseek',
      model_name: 'DeepSeek-V3',
      overall_score: 9.2,
      dimensions: {
        instruction_following: 9.5,
        visual_or_structure_quality: 9.2,
        completeness_and_edge_cases: 9.0,
        conciseness: 9.0,
        cost_efficiency: 9.6
      },
      verdict: '单次成本最低（¥0.011），星尘背景与拖拽缩放流畅，移动端无溢出。'
    },
    {
      node_id: 'demo-node-qwen',
      model_name: 'Qwen-Max',
      overall_score: 9.0,
      dimensions: {
        instruction_following: 9.4,
        visual_or_structure_quality: 9.3,
        completeness_and_edge_cases: 9.2,
        conciseness: 8.6,
        cost_efficiency: 8.4
      },
      verdict: '标注面板信息最完整，结构工整，但单次成本较 DeepSeek-V3 高约 72%。'
    },
    {
      node_id: 'demo-node-doubao',
      model_name: 'Doubao-1.5-Pro',
      overall_score: 8.4,
      dimensions: {
        instruction_following: 8.5,
        visual_or_structure_quality: 8.0,
        completeness_and_edge_cases: 8.2,
        conciseness: 9.1,
        cost_efficiency: 9.0
      },
      verdict: '首字与整包速度最快（2.29s），代码精简，但缺少深空星尘细节。'
    }
  ]
}

// 演示模式的提示词压缩结果：展示「多轮试错上下文 → 单轮直出提示词」的收敛效果。
export const DEMO_COMPRESS_RESULT: DemoCompressResult = {
  optimized_system_prompt: '你是资深前端图形工程师，仅输出零外部依赖的单文件 HTML + Canvas 交互网页。',
  optimized_user_prompt: '请用单文件 HTML + Canvas 2D 实现深空 3D 太阳系轨道动画：支持鼠标拖拽旋转与滚轮缩放、右上角重置视角按钮、深空星尘背景，并在 375px 手机屏幕下无横向滚动条。',
  removed_noise_summary: [
    '移除第 1 轮草稿中引入外部 CDN 导致加载失败的试错上下文',
    '合并多次补充的移动端 375px 与视角重置约束为一次性明确规格'
  ],
  estimated_token_saving_pct: 76,
  key_constraints_preserved: [
    '零外部脚本依赖的单文件 HTML + Canvas 2D 实现',
    '鼠标拖拽旋转、滚轮缩放与右上角重置视角按钮',
    '375px 手机屏幕自适应且无横向滚动条'
  ]
}

// 按当前选中的模型选项生成演示对比槽位（纯函数，无副作用）。
// savedByokModelName 仅用于把「自备模型」槽位的显示名替换为用户本地保存的模型名，
// 不接收也不传递任何 API Key。
export function buildDemoShowcaseSlots(
  selectedOptions: readonly DemoModelOption[],
  savedByokModelName?: string
): CompareSlot[] {
  const demoMap: Record<string, Partial<CompareSlot>> = {
    'deepseek-v3': {
      status: 'done',
      reasoning: '采用单文件 Canvas 2D 透视投影，将轨道矩阵与鼠标拖拽事件解耦，兼顾 375px 窄屏与零外部脚本依赖。',
      content: `已完成零依赖单文件 3D 太阳系实现，重点优化了深空星尘渲染、拖拽旋转与移动端触控缩放。\n\n\`\`\`html\n${DEMO_SOLAR_V2_HTML}\n\`\`\``,
      artifact: {
        artifact_id: 'demo-deepseek-v3',
        artifact_type: 'html',
        sandbox_url: '',
        demo_srcdoc: DEMO_SOLAR_V2_HTML
      },
      metrics: {
        assistant_node_id: 'demo-node-deepseek',
        token_in: 612,
        token_out: 1480,
        ttft_ms: 480,
        latency_ms: 3120,
        cost_credits: 1,
        est_cost_cny: 0.011,
        model_filing_no: ''
      }
    },
    'qwen-max': {
      status: 'done',
      reasoning: '先建立自适应 DPR 画布和太阳系轨道参数表，再增加行星悬停提示与右上角重置视角按钮。',
      content: `已重构为单文件 HTML + Canvas 方案，补充了高分屏 DPR 适配与清晰的行星参数标注面板。\n\n\`\`\`html\n${DEMO_SOLAR_V2_HTML.replace('3D 交互太阳系', '通义 3D 太阳系视图')}\n\`\`\``,
      artifact: {
        artifact_id: 'demo-qwen-max',
        artifact_type: 'html',
        sandbox_url: '',
        demo_srcdoc: DEMO_SOLAR_V2_HTML
      },
      metrics: {
        assistant_node_id: 'demo-node-qwen',
        token_in: 612,
        token_out: 1620,
        ttft_ms: 540,
        latency_ms: 3480,
        cost_credits: 2,
        est_cost_cny: 0.019,
        model_filing_no: ''
      }
    },
    'doubao-pro': {
      status: 'done',
      reasoning: '优先保证首帧速度与轻量化结构，使用精简循环绘制 8 颗行星轨道并保留基础缩放交互。',
      content: `已生成轻量单文件太阳系版本，首字与整包生成耗时最短，代码体积紧凑便于二次改造。\n\n\`\`\`html\n${DEMO_SOLAR_V1_HTML}\n\`\`\``,
      artifact: {
        artifact_id: 'demo-doubao-pro',
        artifact_type: 'html',
        sandbox_url: '',
        demo_srcdoc: DEMO_SOLAR_V1_HTML
      },
      metrics: {
        assistant_node_id: 'demo-node-doubao',
        token_in: 612,
        token_out: 1120,
        ttft_ms: 340,
        latency_ms: 2290,
        cost_credits: 1,
        est_cost_cny: 0.014,
        model_filing_no: ''
      }
    }
  }
  return selectedOptions.map((opt, idx) => {
    const preset = demoMap[opt.id]
    return {
      slot_id: `slot_${idx}`,
      provider: opt.provider,
      provider_label: opt.provider_label,
      model_name: opt.id === 'byok' && savedByokModelName ? savedByokModelName : opt.model_name,
      status: preset?.status || 'done',
      reasoning: preset?.reasoning || '按提示词生成零依赖单文件实现并适配窄屏视口。',
      content: preset?.content || `已完成单文件交互实现。\n\n\`\`\`html\n${DEMO_SOLAR_V1_HTML}\n\`\`\``,
      artifact: preset?.artifact || {
        artifact_id: `demo-${opt.id}`,
        artifact_type: 'html',
        sandbox_url: '',
        demo_srcdoc: DEMO_SOLAR_V1_HTML
      },
      metrics: preset?.metrics || {
        assistant_node_id: `demo-node-${opt.id}`,
        token_in: 612,
        token_out: 1240,
        ttft_ms: 420,
        latency_ms: 2680,
        cost_credits: 1,
        est_cost_cny: 0.015,
        model_filing_no: ''
      },
      error: null
    }
  })
}