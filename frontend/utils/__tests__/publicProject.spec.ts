import { describe, expect, it } from 'vitest'
import {
  buildVersionArtifacts,
  pickInitialArtifactId,
  pickLatestArtifactId
} from '../publicProject'
import type { PublicArtifact, PublicProject, PublicProjectNode } from '../demoProject'

function artifact(id: string, createdAt: string, type = 'html'): PublicArtifact {
  return { id, artifact_type: type, created_at: createdAt }
}

function project(overrides: Partial<PublicProject>): PublicProject {
  return {
    id: 'p-1',
    slug: 'test-project',
    title: '测试作品',
    summary: '',
    category: 'html_app',
    visibility: 'public',
    ...overrides
  }
}

const V1 = artifact('a-v1', '2026-12-01T00:00:00Z')
const V2 = artifact('a-v2', '2026-12-02T00:00:00Z')
const V3 = artifact('a-v3', '2026-12-03T00:00:00Z')

describe('publicProject — pickInitialArtifactId 默认版本优先级', () => {
  it('非最新的 default_artifact_id 必须优先于最新版本', () => {
    const p = project({
      artifacts: [V1, V2, V3],
      default_artifact_id: 'a-v1'
    })
    expect(pickInitialArtifactId(p)).toBe('a-v1')
    expect(pickLatestArtifactId(p)).toBe('a-v3')
  })

  it('default_artifact_id 缺失时回退 default_node_id 对应轮次的产物', () => {
    const nodes: PublicProjectNode[] = [
      { id: 'n-1', role: 'user', content: 'prompt' },
      { id: 'n-2', role: 'assistant', content: 'v1', artifact_id: 'a-v1' },
      { id: 'n-3', role: 'assistant', content: 'v3', artifact_id: 'a-v3' }
    ]
    const p = project({
      artifacts: [V1, V2, V3],
      conversation_nodes: nodes,
      default_node_id: 'n-2'
    })
    expect(pickInitialArtifactId(p)).toBe('a-v1')
  })

  it('default_artifact_id 优先于 default_node_id', () => {
    const nodes: PublicProjectNode[] = [
      { id: 'n-2', role: 'assistant', content: 'v1', artifact_id: 'a-v1' }
    ]
    const p = project({
      artifacts: [V1, V2, V3],
      conversation_nodes: nodes,
      default_artifact_id: 'a-v2',
      default_node_id: 'n-2'
    })
    expect(pickInitialArtifactId(p)).toBe('a-v2')
  })

  it('default_artifact_id 不在候选列表时忽略，回退 default_node_id 再回退最新', () => {
    const p = project({
      artifacts: [V1, V2, V3],
      default_artifact_id: 'not-in-list',
      default_node_id: 'missing-node'
    })
    expect(pickInitialArtifactId(p)).toBe('a-v3')
  })

  it('两个默认字段都缺失时取最新版本', () => {
    const p = project({ artifacts: [V3, V1, V2] })
    expect(pickInitialArtifactId(p)).toBe('a-v3')
  })

  it('null 项目与空产物列表返回空串 / default_artifact_id 兜底', () => {
    expect(pickInitialArtifactId(null)).toBe('')
    expect(pickInitialArtifactId(project({ artifacts: [] }))).toBe('')
    expect(
      pickInitialArtifactId(project({ artifacts: [], default_artifact_id: 'a-x' }))
    ).toBe('a-x')
  })

  it('doc_report 只在 markdown 产物内选择默认版本', () => {
    const md1 = artifact('md-1', '2026-12-01T00:00:00Z', 'markdown')
    const md2 = artifact('md-2', '2026-12-02T00:00:00Z', 'markdown')
    const p = project({
      category: 'doc_report',
      artifacts: [md1, V3, md2],
      default_artifact_id: 'md-1'
    })
    expect(buildVersionArtifacts(p).map((a) => a.id)).toEqual(['md-1', 'md-2'])
    expect(pickInitialArtifactId(p)).toBe('md-1')
  })

  it('html_app 无可运行产物时退回全部产物并遵守默认版本', () => {
    const img = artifact('img-1', '2026-12-01T00:00:00Z', 'image')
    const md = artifact('md-1', '2026-12-02T00:00:00Z', 'markdown')
    const p = project({ artifacts: [img, md], default_artifact_id: 'img-1' })
    expect(pickInitialArtifactId(p)).toBe('img-1')
    expect(pickLatestArtifactId(p)).toBe('md-1')
  })
})