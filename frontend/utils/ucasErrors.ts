// 模块职责：/v1/import/ucas 服务端校验错误的中文化——message 文案映射与字段路径定位
//   （形如 nodes[2].artifacts[0].source_code → “第 3 个对话节点的第 1 个产物源码”）。
// 渲染模式：纯函数模块（SSR / SPA / vitest 通用），无浏览器 / Vue 依赖。
// 关键数据流：Go 返回 40001 + data.errors（英文 message + 字段路径）→
//   useUcasSubmit / import.vue 调用 translateMessage / describeField 生成用户可读的中文提示。
// 安全边界：只做字符串映射，未知 message 原样透传（后端新增校验时不丢信息），不做任何 HTML 拼接。

export interface FieldErrorItem {
  field: string
  message: string
}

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

export function translateMessage(message: string): string {
  return fieldMessageMap[message] || message || '内容格式不正确，请检查后重试'
}

export function describeField(field: string): string {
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