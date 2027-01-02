// 静态 SFC 编译检查：解析并编译所有 .vue 文件的 script/template，不启动任何开发服务器。
import { readFileSync, readdirSync, statSync } from 'node:fs'
import { join, relative } from 'node:path'
import { parse, compileScript, compileTemplate } from '@vue/compiler-sfc'

const root = process.cwd()
const skipDirs = new Set(['node_modules', '.nuxt', '.output', 'dist'])

function collectVueFiles(dir) {
  const out = []
  for (const name of readdirSync(dir)) {
    if (skipDirs.has(name)) continue
    const full = join(dir, name)
    const st = statSync(full)
    if (st.isDirectory()) out.push(...collectVueFiles(full))
    else if (name.endsWith('.vue')) out.push(full)
  }
  return out
}

let failures = 0
const files = collectVueFiles(root)
for (const file of files) {
  const source = readFileSync(file, 'utf8')
  const { descriptor, errors } = parse(source, { filename: file })
  const problems = [...errors]
  const id = relative(root, file).replace(/[\\/]/g, '_')
  if (descriptor.script || descriptor.scriptSetup) {
    try {
      compileScript(descriptor, { id })
    } catch (err) {
      problems.push(err)
    }
  }
  if (descriptor.template) {
    const result = compileTemplate({
      id,
      filename: file,
      source: descriptor.template.content,
      compilerOptions: { scopeId: `data-v-${id}` }
    })
    problems.push(...result.errors)
  }
  if (problems.length) {
    failures += 1
    console.error(`FAIL ${relative(root, file)}`)
    for (const p of problems) console.error('  ', p.message || String(p))
  }
}
console.log(`Checked ${files.length} SFC files, ${failures} failed.`)
process.exit(failures ? 1 : 0)