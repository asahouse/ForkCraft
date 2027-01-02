// 导入校验错误中文化的回归测试：message 映射透传与字段路径定位。
import { describe, expect, it } from 'vitest'
import { describeField, translateMessage } from '../ucasErrors'

describe('translateMessage', () => {
  it('已知英文 message 映射为中文', () => {
    expect(translateMessage('title must not be empty')).toBe('作品标题不能为空')
    expect(translateMessage('redaction_confirmed must be true')).toBe('请先勾选“我已确认完成隐私脱敏检查”')
  })

  it('未知 message 原样透传，空串回退通用文案', () => {
    expect(translateMessage('brand new backend rule')).toBe('brand new backend rule')
    expect(translateMessage('')).toBe('内容格式不正确，请检查后重试')
  })
})

describe('describeField', () => {
  it('顶层字段映射为中文名称', () => {
    expect(describeField('source_platform')).toBe('来源平台')
    expect(describeField('redaction_confirmed')).toBe('脱敏确认')
  })

  it('节点路径定位到第几轮（1 基）', () => {
    expect(describeField('nodes[2].content')).toBe('第 3 个对话节点的内容')
    expect(describeField('nodes[0]')).toBe('第 1 个对话节点')
  })

  it('产物嵌套路径定位到第几个产物的哪个字段', () => {
    expect(describeField('nodes[2].artifacts[0].source_code')).toBe('第 3 个对话节点的第 1 个产物源码')
    expect(describeField('nodes[1].artifacts[1]')).toBe('第 2 个对话节点的第 2 个产物')
  })

  it('无法识别的路径回退为「内容」', () => {
    expect(describeField('unknown.path')).toBe('内容')
  })
})