// 模块职责：作品详情页（/p/[slug]）的公开数据契约类型 + 示例作品兜底构造器。
// 渲染模式：SSR / SPA 通用（纯类型与纯函数，不依赖浏览器 API）。
// 关键数据流：详情页优先展示后端 /v1/public/projects/:slug 的真实数据；
//   仅在「加载失败且 slug 命中示例」时用 buildDemoProject 兜底，保证示例链接永远可逛。
// 安全边界：示例产物 HTML 只作为 source_code 字符串交给 SandboxFrame，经 srcdoc 渲染在
//   null-origin 的沙盒 iframe 中（不授予同源权限，也不指向远程沙盒域名）；
//   示例数据不含任何真实用户信息或密钥。

import { DEMO_SOLAR_V1_HTML, DEMO_SOLAR_V2_HTML } from './demoSolar'

export interface PublicProjectNode {
  id: string
  parent_id?: string
  branch_label?: string
  role: string
  content: string
  reasoning?: string
  model_provider?: string
  model_name?: string
  model_filing_no?: string
  token_in?: number
  token_out?: number
  cost_credits?: number
  est_cost_cny?: number
  ttft_ms?: number
  latency_ms?: number
  artifact_id?: string
  eval_scores?: Record<string, unknown> | null
  created_at?: string
}

export interface PublicArtifact {
  id: string
  artifact_type: string
  title?: string
  source_code?: string
  oss_url?: string
  meta?: Record<string, unknown> | null
  safety_checked?: boolean
  created_at?: string
  sandbox_url?: string
}

export interface ModelFiling {
  model_name: string
  model_filing_no?: string
}

export interface ModelAttribution {
  model_name: string
  provider?: string
  filing_no?: string
}

export interface PublicProject {
  id: string
  slug: string
  title: string
  summary: string
  category: string
  tags?: string[]
  visibility: string
  audit_status?: string
  is_verified?: boolean
  cover_image_url?: string
  default_node_id?: string
  default_artifact_id?: string
  view_count?: number
  fork_count?: number
  is_owner?: boolean
  owner_id?: string
  owner_nickname?: string
  created_at?: string
  updated_at?: string
  nodes?: PublicProjectNode[]
  conversation_nodes?: PublicProjectNode[]
  artifacts?: PublicArtifact[]
  model_filings?: ModelFiling[]
  model_attributions?: ModelAttribution[]
  forked_from?: { slug: string; title: string } | null
}

// 按 slug 构造示例作品；未命中返回 null（详情页据此展示真实 404）。
// 节点 / 产物 id 刻意使用 demo- 前缀而非 UUID，配合页面 UUID_RE 拦截一切真实写操作。
export function buildDemoProject(targetSlug: string): PublicProject | null {
  if (targetSlug === 'solar-system-3d') {
    return {
      id: 'demo-solar-system',
      slug: 'solar-system-3d',
      title: '3D 交互太阳系网页',
      summary: '保留行星轨道动画、拖拽缩放与星尘背景，单文件直接在线运行，可回看两版生成产物。',
      category: 'html_app',
      visibility: 'public',
      audit_status: 'approved',
      is_verified: true,
      cover_image_url: '/covers/solar-system.svg',
      default_node_id: 'demo-n4',
      default_artifact_id: 'demo-solar-v2',
      view_count: 1840,
      fork_count: 126,
      is_owner: false,
      created_at: '2026-12-28T09:00:00Z',
      updated_at: '2026-12-28T09:05:40Z',
      conversation_nodes: [
        {
          id: 'demo-n1',
          branch_label: '主分支',
          role: 'user',
          content:
            '请用单文件 HTML + Canvas 制作一个可拖拽缩放的 3D 太阳系网页，包含太阳与行星公转轨道、悬停标签和深空星尘背景。',
          created_at: '2026-12-28T09:00:00Z'
        },
        {
          id: 'demo-n2',
          branch_label: '主分支',
          role: 'assistant',
          content:
            '已完成初版：搭建 Canvas 渲染循环，绘制太阳、行星轨道与深空背景，并加入基础拖拽旋转与滚轮缩放。',
          reasoning:
            '先确定等距投影的轨道椭圆参数，再按公转周期分配角速度，最后用离屏画布生成星尘纹理降低每帧开销。',
          model_provider: '硅基流动（SiliconFlow）',
          model_name: 'deepseek-ai/DeepSeek-V3',
          model_filing_no: '已完成生成式人工智能服务备案',
          token_in: 420,
          token_out: 1280,
          est_cost_cny: 0.011,
          ttft_ms: 380,
          latency_ms: 5400,
          artifact_id: 'demo-solar-v1',
          eval_scores: {
            model_name: 'deepseek-ai/DeepSeek-V3',
            overall_score: 7.6,
            dimensions: {
              instruction_following: 8.5,
              visual_or_structure_quality: 7.5,
              completeness_and_edge_cases: 6.5,
              conciseness: 8.0,
              cost_efficiency: 7.5
            },
            verdict: '初版轨道渲染完整、代码简洁，但缺少移动端手势与粒子背景，边界场景覆盖不足。'
          },
          created_at: '2026-12-28T09:00:35Z'
        },
        {
          id: 'demo-n3',
          branch_label: '主分支',
          role: 'user',
          content: '再把行星轨道改为可拖拽旋转，并加上星尘粒子背景，手机上也要流畅。',
          created_at: '2026-12-28T09:05:00Z'
        },
        {
          id: 'demo-n4',
          branch_label: '主分支',
          role: 'assistant',
          content:
            '已更新终版：加入惯性拖拽旋转、星尘粒子背景与移动端手指缩放适配，同时限制像素比避免手机掉帧。',
          reasoning:
            '把交互事件统一到 Pointer Events，粒子数量按屏幕宽度分档，渲染时按设备像素比上限 2 缩放。',
          model_provider: '阿里云百炼（Bailian）',
          model_name: 'qwen-max',
          model_filing_no: '已完成生成式人工智能服务备案',
          token_in: 360,
          token_out: 1420,
          est_cost_cny: 0.006,
          ttft_ms: 320,
          latency_ms: 4200,
          artifact_id: 'demo-solar-v2',
          eval_scores: {
            model_name: 'qwen-max',
            overall_score: 8.8,
            dimensions: {
              instruction_following: 9.5,
              visual_or_structure_quality: 9.0,
              completeness_and_edge_cases: 8.5,
              conciseness: 7.5,
              cost_efficiency: 9.5
            },
            verdict: '终版补齐惯性拖拽、星尘粒子与移动端缩放，像素比上限控制到位，成本更低，综合表现最佳。'
          },
          created_at: '2026-12-28T09:05:40Z'
        }
      ],
      artifacts: [
        {
          id: 'demo-solar-v1',
          artifact_type: 'html',
          title: '初版 · 八大行星轨道',
          source_code: DEMO_SOLAR_V1_HTML,
          safety_checked: true,
          created_at: '2026-12-28T09:00:35Z'
        },
        {
          id: 'demo-solar-v2',
          artifact_type: 'html',
          title: '终版 · 拖拽交互与星尘背景',
          source_code: DEMO_SOLAR_V2_HTML,
          safety_checked: true,
          created_at: '2026-12-28T09:05:40Z'
        }
      ],
      model_attributions: [
        {
          model_name: 'deepseek-ai/DeepSeek-V3',
          provider: '硅基流动（SiliconFlow）',
          filing_no: '已完成生成式人工智能服务备案'
        },
        {
          model_name: 'qwen-max',
          provider: '阿里云百炼（Bailian）',
          filing_no: '已完成生成式人工智能服务备案'
        }
      ]
    }
  }

  if (targetSlug === 'sea-ev-market-report') {
    return {
      id: 'demo-sea-ev-report',
      slug: 'sea-ev-market-report',
      title: '新能源出海商业研报',
      summary: '含关键财务指标对比表与区域渗透率分析，支持一键切换历史版本，完整排版便于直接阅读与引用。',
      category: 'doc_report',
      visibility: 'public',
      audit_status: 'approved',
      is_verified: true,
      cover_image_url: '',
      default_node_id: 'demo-report-n2',
      default_artifact_id: 'demo-report-md',
      view_count: 1120,
      fork_count: 53,
      is_owner: false,
      created_at: '2026-12-26T14:20:00Z',
      updated_at: '2026-12-26T14:21:10Z',
      conversation_nodes: [
        {
          id: 'demo-report-n1',
          branch_label: '主分支',
          role: 'user',
          content:
            '请整理一份 2026 年东南亚新能源出海商业研报，包含区域渗透率对比表、主要市场进入策略与关键风险提示，语言简洁面向业务团队。',
          created_at: '2026-12-26T14:20:00Z'
        },
        {
          id: 'demo-report-n2',
          branch_label: '主分支',
          role: 'assistant',
          content:
            '已完成研报正文：覆盖泰国、印尼、马来西亚与越南四个重点市场的渗透率对比、进入模式建议与供应链风险提示。',
          reasoning:
            '先对齐各国最新渗透率与关税政策口径，再用对比表格呈现差异，最后按短期与中期拆解可执行策略。',
          model_provider: '月之暗面（Moonshot AI）',
          model_name: 'moonshot-v1-32k',
          model_filing_no: '已完成生成式人工智能服务备案',
          token_in: 560,
          token_out: 2380,
          est_cost_cny: 0.031,
          ttft_ms: 410,
          latency_ms: 6800,
          artifact_id: 'demo-report-md',
          eval_scores: {
            model_name: 'moonshot-v1-32k',
            overall_score: 8.4,
            dimensions: {
              instruction_following: 9.0,
              visual_or_structure_quality: 8.5,
              completeness_and_edge_cases: 8.0,
              conciseness: 8.5,
              cost_efficiency: 8.0
            },
            verdict: '结构清晰、表格对比到位，策略可执行性强；风险提示略偏宏观，数据口径已对齐。'
          },
          created_at: '2026-12-26T14:21:10Z'
        }
      ],
      artifacts: [
        {
          id: 'demo-report-md',
          artifact_type: 'markdown',
          title: '2026 东南亚新能源出海研报',
          source_code: [
            '# 2026 东南亚新能源出海研报',
            '',
            '> 核心结论：本地化组装与渠道合作并行的品牌，在关税与物流成本上拥有更稳健的结构优势。',
            '',
            '## 一、市场渗透率对比',
            '',
            '| 市场 | 乘用车渗透率 | 增长驱动 | 进入建议 |',
            '| --- | --- | --- | --- |',
            '| 泰国 | 24% | 本地补贴与皮卡需求 | 优先本地组装 |',
            '| 印尼 | 15% | 镍矿供应链与低价车型 | 绑定本地经销商 |',
            '| 马来西亚 | 19% | 中产换购与充电网络 | 合作建充电站 |',
            '| 越南 | 12% | 城市限摩政策 | 先以进口试水 |',
            '',
            '## 二、关键进入策略',
            '',
            '1. **本地化组装优先**：在泰国与印尼优先落地 CKD 组装，降低整车进口关税影响。',
            '2. **渠道合作先行**：与本地大型经销商集团共建售后网络，缩短用户信任建立周期。',
            '3. **金融方案配套**：联合本地银行推出低首付分期方案，提升首次购车转化率。',
            '',
            '## 三、风险提示',
            '',
            '- 区域补贴政策存在年度调整风险，需保留多国并行布局弹性。',
            '- 充电基础设施密度不均衡，海外售后备件周转周期需提前规划。',
            '',
            '## 四、结论',
            '',
            '建议以泰国和印尼作为首站，用本地化组装与渠道合作建立样板市场，再向周边区域复制。'
          ].join('\n'),
          safety_checked: true,
          created_at: '2026-12-26T14:21:10Z'
        }
      ],
      model_attributions: [
        {
          model_name: 'moonshot-v1-32k',
          provider: '月之暗面（Moonshot AI）',
          filing_no: '已完成生成式人工智能服务备案'
        },
        {
          model_name: 'deepseek-ai/DeepSeek-V3',
          provider: '硅基流动（SiliconFlow）',
          filing_no: '已完成生成式人工智能服务备案'
        }
      ]
    }
  }

  return null
}
