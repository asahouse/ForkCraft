// 兜底数据本地筛选 / 排序纯函数的回归测试：语义必须与远端 /v1/public/explore 对齐。
import { describe, expect, it } from 'vitest'
import {
  EXPLORE_FALLBACK_PROJECTS,
  filterAndSortExploreProjects,
  type ExploreFilterState,
  type ExploreProject
} from '../exploreFallback'

const baseFilters: ExploreFilterState = {
  category: 'all',
  model: 'all',
  tag: '',
  query: '',
  sort: 'hot'
}

const sample: ExploreProject[] = [
  {
    id: 'a',
    slug: 'a',
    title: '太阳系动画',
    summary: 'Canvas 交互网页',
    category: 'html_app',
    models: ['DeepSeek-V3'],
    tags: ['单文件HTML'],
    view_count: 10,
    fork_count: 5,
    is_verified: false,
    created_at: '2026-12-01T00:00:00Z'
  },
  {
    id: 'b',
    slug: 'b',
    title: '出海研报',
    summary: '东南亚市场分析',
    category: 'doc_report',
    models: ['glm-4-plus'],
    tags: ['商业研报'],
    view_count: 10,
    fork_count: 9,
    is_verified: true,
    created_at: '2026-12-02T00:00:00Z'
  },
  {
    id: 'c',
    slug: 'c',
    title: '待办清单',
    summary: '效率工具',
    category: 'html_app',
    models: ['qwen-max'],
    tags: ['效率工具'],
    view_count: 99,
    fork_count: 1,
    created_at: '2026-11-30T00:00:00Z'
  }
]

describe('filterAndSortExploreProjects', () => {
  it('按类型筛选', () => {
    const result = filterAndSortExploreProjects(sample, { ...baseFilters, category: 'doc_report' })
    expect(result.map((item) => item.id)).toEqual(['b'])
  })

  it('模型品牌 key 能匹配到前缀不同的模型名（zhipu → glm）', () => {
    const result = filterAndSortExploreProjects(sample, { ...baseFilters, model: 'zhipu' })
    expect(result.map((item) => item.id)).toEqual(['b'])
  })

  it('标签与关键词都匹配标题 / 摘要 / 标签合集', () => {
    expect(filterAndSortExploreProjects(sample, { ...baseFilters, tag: '商业研报' }).map((i) => i.id)).toEqual(['b'])
    expect(filterAndSortExploreProjects(sample, { ...baseFilters, query: 'canvas' }).map((i) => i.id)).toEqual(['a'])
  })

  it('hot 排序：浏览量优先，同浏览量时已实测优先', () => {
    const result = filterAndSortExploreProjects(sample, baseFilters)
    expect(result.map((item) => item.id)).toEqual(['c', 'b', 'a'])
  })

  it('forks 与 new 排序各自生效', () => {
    expect(filterAndSortExploreProjects(sample, { ...baseFilters, sort: 'forks' }).map((i) => i.id)).toEqual(['b', 'a', 'c'])
    expect(filterAndSortExploreProjects(sample, { ...baseFilters, sort: 'new' }).map((i) => i.id)).toEqual(['b', 'a', 'c'])
  })

  it('内置兜底数据在默认筛选下可完整渲染且按 hot 排序', () => {
    const result = filterAndSortExploreProjects(EXPLORE_FALLBACK_PROJECTS, baseFilters)
    expect(result.length).toBe(EXPLORE_FALLBACK_PROJECTS.length)
    expect(result[0].view_count).toBeGreaterThanOrEqual(result[result.length - 1].view_count || 0)
  })
})