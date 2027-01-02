// 零依赖纯 TS QR Code 生成器（ISO/IEC 18004）。
// 支持 Byte 模式（UTF-8）、版本 1–8、纠错等级 L / M，输出可被手机真实扫描的确定性布尔矩阵。
// 算法结构参考 Nayuki QR Code generator（MIT License）的标准实现思路，独立实现并附中文注释。
// 渲染模式：SSR / SPA 通用（纯函数，仅依赖标准 TextEncoder，无任何外部依赖）。
// 关键数据流：分享链接文本 → UTF-8 字节 → 数据码字 + RS 纠错交错 → 功能图形 + 之字形放置 → 罚分选掩码 → 布尔矩阵供 SVG 渲染。

// ==================== 1. 容量与纠错参数表（ISO 标准数值） ====================
export type QrEccLevel = 'L' | 'M'

// 每块纠错码字数（索引 = 版本 - 1，仅版本 1–8）
const ECC_CODEWORDS_PER_BLOCK: Record<QrEccLevel, readonly number[]> = {
  L: [7, 10, 15, 20, 26, 18, 20, 24],
  M: [10, 16, 26, 18, 24, 16, 18, 22]
}

// 纠错块数量（索引 = 版本 - 1，仅版本 1–8）
const NUM_ECC_BLOCKS: Record<QrEccLevel, readonly number[]> = {
  L: [1, 1, 1, 1, 1, 2, 2, 2],
  M: [1, 1, 1, 2, 2, 4, 4, 4]
}

// 格式信息中的纠错等级指示位（L=01，M=00）
const FORMAT_ECC_BITS: Record<QrEccLevel, number> = { L: 1, M: 0 }

const MIN_VERSION = 1
const MAX_VERSION = 8

function getBit(value: number, index: number): boolean {
  return ((value >>> index) & 1) !== 0
}

// ==================== 2. GF(256) 运算与 Reed-Solomon 纠错 ====================
/** GF(256) 乘法，约简多项式 x^8 + x^4 + x^3 + x^2 + 1（0x11D）。导出供单元测试使用。 */
export function gfMultiply(x: number, y: number): number {
  let z = 0
  for (let i = 7; i >= 0; i -= 1) {
    z = (z << 1) ^ ((z >>> 7) * 0x11d)
    z ^= ((y >>> i) & 1) * x
  }
  return z & 0xff
}

/** Reed-Solomon 生成多项式（degree 次，首一，返回除首项外的系数）。导出供单元测试使用。 */
export function rsGeneratorPoly(degree: number): number[] {
  const result: number[] = new Array(degree).fill(0)
  result[degree - 1] = 1
  let root = 1
  for (let i = 0; i < degree; i += 1) {
    for (let j = 0; j < degree; j += 1) {
      result[j] = gfMultiply(result[j], root)
      if (j + 1 < degree) result[j] ^= result[j + 1]
    }
    root = gfMultiply(root, 2)
  }
  return result
}

/** Reed-Solomon 余式（数据多项式 mod 生成多项式）。导出供单元测试使用。 */
export function rsRemainder(data: readonly number[], divisor: readonly number[]): number[] {
  const result: number[] = new Array(divisor.length).fill(0)
  for (const byte of data) {
    const factor = byte ^ (result.shift() as number)
    result.push(0)
    for (let i = 0; i < divisor.length; i += 1) {
      result[i] ^= gfMultiply(divisor[i], factor)
    }
  }
  return result
}

// ==================== 3. 版本容量与码字组织 ====================
/** 版本对应的原始数据模块位数（不含功能图形的可用位）。 */
function getNumRawDataModules(version: number): number {
  let result = (16 * version + 128) * version + 64
  if (version >= 2) {
    const numAlign = Math.floor(version / 7) + 2
    result -= (25 * numAlign - 10) * numAlign - 55
    if (version >= 7) result -= 36
  }
  return result
}

/** 版本 + 纠错等级下可用于承载数据的码字数。 */
function getNumDataCodewords(version: number, ecl: QrEccLevel): number {
  return (
    Math.floor(getNumRawDataModules(version) / 8) -
    ECC_CODEWORDS_PER_BLOCK[ecl][version - 1] * NUM_ECC_BLOCKS[ecl][version - 1]
  )
}

/** 对齐图形中心坐标（版本 1 无对齐图形）。 */
function getAlignmentPatternPositions(version: number): number[] {
  if (version === 1) return []
  const numAlign = Math.floor(version / 7) + 2
  const step = Math.ceil((version * 4 + 4) / (numAlign * 2 - 2)) * 2
  const size = version * 4 + 17
  const result: number[] = [6]
  for (let pos = size - 7; result.length < numAlign; pos -= step) {
    result.splice(1, 0, pos)
  }
  return result
}

/** 追加纠错码并按 ISO 规则交错数据块与纠错块。 */
function addEccAndInterleave(data: readonly number[], version: number, ecl: QrEccLevel): number[] {
  const numBlocks = NUM_ECC_BLOCKS[ecl][version - 1]
  const blockEccLen = ECC_CODEWORDS_PER_BLOCK[ecl][version - 1]
  const rawCodewords = Math.floor(getNumRawDataModules(version) / 8)
  const shortBlockLen = Math.floor(rawCodewords / numBlocks)
  const numShortBlocks = numBlocks - (rawCodewords % numBlocks)
  const divisor = rsGeneratorPoly(blockEccLen)

  const blocks: number[][] = []
  for (let i = 0, k = 0; i < numBlocks; i += 1) {
    const dataLen = shortBlockLen - blockEccLen + (i < numShortBlocks ? 0 : 1)
    const dat = data.slice(k, k + dataLen)
    k += dataLen
    const ecc = rsRemainder(dat, divisor)
    if (i < numShortBlocks) dat.push(0) // 占位，交错时跳过
    blocks.push(dat.concat(ecc))
  }

  const result: number[] = []
  for (let i = 0; i < blocks[0].length; i += 1) {
    for (let j = 0; j < blocks.length; j += 1) {
      if (i !== shortBlockLen - blockEccLen || j >= numShortBlocks) {
        result.push(blocks[j][i])
      }
    }
  }
  return result
}

/** 构造 Byte 模式位流：模式指示 0100 + 8 位字符计数 + 数据 + 终止符 + 填充字节。 */
function buildDataCodewords(bytes: Uint8Array, version: number, ecl: QrEccLevel): number[] {
  const capacityBits = getNumDataCodewords(version, ecl) * 8
  const bits: number[] = []
  const appendBits = (value: number, length: number) => {
    for (let i = length - 1; i >= 0; i -= 1) bits.push((value >>> i) & 1)
  }
  appendBits(0b0100, 4) // Byte 模式
  appendBits(bytes.length, 8) // 版本 1–9 的 Byte 模式字符计数为 8 位
  for (const byte of bytes) appendBits(byte, 8)
  // 终止符（最多 4 个 0）
  appendBits(0, Math.min(4, capacityBits - bits.length))
  // 补齐到字节边界
  appendBits(0, (8 - (bits.length % 8)) % 8)
  // 交替填充字节 0xEC / 0x11
  for (let pad = 0xec; bits.length < capacityBits; pad ^= 0xec ^ 0x11) {
    appendBits(pad, 8)
  }
  const codewords: number[] = []
  for (let i = 0; i < bits.length; i += 8) {
    let byte = 0
    for (let j = 0; j < 8; j += 1) byte = (byte << 1) | bits[i + j]
    codewords.push(byte)
  }
  return codewords
}

// ==================== 4. 主流程：矩阵生成与掩码选择 ====================
/**
 * 生成标准 QR Code 布尔矩阵（true = 深色模块）。
 * 不含静区；渲染方需自行保留至少 4 个模块宽度的空白边距。
 * @throws RangeError 文本 UTF-8 字节数超出版本 8 容量时抛出。
 */
export function generateQrMatrix(text: string, ecl: QrEccLevel = 'M'): boolean[][] {
  const bytes = new TextEncoder().encode(text)

  // 选择能容纳数据的最小版本
  let version = 0
  for (let v = MIN_VERSION; v <= MAX_VERSION; v += 1) {
    if (getNumDataCodewords(v, ecl) * 8 >= 4 + 8 + bytes.length * 8) {
      version = v
      break
    }
  }
  if (version === 0) {
    throw new RangeError('QR 内容过长：超出版本 8（纠错等级 ' + ecl + '）的最大容量')
  }

  const dataCodewords = buildDataCodewords(bytes, version, ecl)
  const allCodewords = addEccAndInterleave(dataCodewords, version, ecl)

  const size = version * 4 + 17
  const modules: boolean[][] = Array.from({ length: size }, () => new Array<boolean>(size).fill(false))
  const isFunction: boolean[][] = Array.from({ length: size }, () => new Array<boolean>(size).fill(false))

  const setFunctionModule = (x: number, y: number, dark: boolean) => {
    modules[y][x] = dark
    isFunction[y][x] = true
  }

  // ---- 功能图形 ----

  const drawFinderPattern = (cx: number, cy: number) => {
    for (let dy = -4; dy <= 4; dy += 1) {
      for (let dx = -4; dx <= 4; dx += 1) {
        const x = cx + dx
        const y = cy + dy
        if (x < 0 || x >= size || y < 0 || y >= size) continue
        const dist = Math.max(Math.abs(dx), Math.abs(dy))
        setFunctionModule(x, y, dist !== 2 && dist !== 4)
      }
    }
  }

  const drawAlignmentPattern = (cx: number, cy: number) => {
    for (let dy = -2; dy <= 2; dy += 1) {
      for (let dx = -2; dx <= 2; dx += 1) {
        setFunctionModule(cx + dx, cy + dy, Math.max(Math.abs(dx), Math.abs(dy)) !== 1)
      }
    }
  }

  const drawFormatBits = (mask: number) => {
    const data = (FORMAT_ECC_BITS[ecl] << 3) | mask
    // 格式信息 = BCH(15,5) 码（生成多项式 0x537），再异或 0x5412 掩码避免全零格式串
    let rem = data
    for (let i = 0; i < 10; i += 1) rem = (rem << 1) ^ ((rem >>> 9) * 0x537)
    const bits = ((data << 10) | rem) ^ 0x5412
    // 第一份（左上角周边）
    for (let i = 0; i <= 5; i += 1) setFunctionModule(8, i, getBit(bits, i))
    setFunctionModule(8, 7, getBit(bits, 6))
    setFunctionModule(8, 8, getBit(bits, 7))
    setFunctionModule(7, 8, getBit(bits, 8))
    for (let i = 9; i < 15; i += 1) setFunctionModule(14 - i, 8, getBit(bits, i))
    // 第二份（右上 / 左下）
    for (let i = 0; i < 8; i += 1) setFunctionModule(size - 1 - i, 8, getBit(bits, i))
    for (let i = 8; i < 15; i += 1) setFunctionModule(8, size - 15 + i, getBit(bits, i))
    setFunctionModule(8, size - 8, true) // 固定深色模块
  }

  const drawVersionBits = () => {
    // 版本信息仅版本 ≥ 7 存在：BCH(18,6) 码，生成多项式 0x1F25，对称存放两处
    if (version < 7) return
    let rem = version
    for (let i = 0; i < 12; i += 1) rem = (rem << 1) ^ ((rem >>> 11) * 0x1f25)
    const bits = (version << 12) | rem
    for (let i = 0; i < 18; i += 1) {
      const bit = getBit(bits, i)
      const a = size - 11 + (i % 3)
      const b = Math.floor(i / 3)
      setFunctionModule(a, b, bit)
      setFunctionModule(b, a, bit)
    }
  }

  const drawFunctionPatterns = () => {
    // 时序图形
    for (let i = 0; i < size; i += 1) {
      setFunctionModule(6, i, i % 2 === 0)
      setFunctionModule(i, 6, i % 2 === 0)
    }
    // 三个定位图形（含分隔带）
    drawFinderPattern(3, 3)
    drawFinderPattern(size - 4, 3)
    drawFinderPattern(3, size - 4)
    // 对齐图形（跳过与定位图形重叠的三个角）
    const positions = getAlignmentPatternPositions(version)
    const count = positions.length
    for (let i = 0; i < count; i += 1) {
      for (let j = 0; j < count; j += 1) {
        const skip =
          (i === 0 && j === 0) ||
          (i === 0 && j === count - 1) ||
          (i === count - 1 && j === 0)
        if (!skip) drawAlignmentPattern(positions[i], positions[j])
      }
    }
    drawFormatBits(0) // 先占位，选定掩码后重绘
    drawVersionBits()
  }

  // ---- 数据码字螺旋放置 ----

  const drawCodewords = (data: readonly number[]) => {
    let i = 0
    for (let right = size - 1; right >= 1; right -= 2) {
      // 第 6 列是纵向时序图形（功能图形），之字形路径需整列跳过
      if (right === 6) right = 5
      for (let vert = 0; vert < size; vert += 1) {
        for (let j = 0; j < 2; j += 1) {
          const x = right - j
          // 相邻两列为一组，逐组交替向上 / 向下扫描，即 ISO 规定的之字形放置顺序
          const upward = ((right + 1) & 2) === 0
          const y = upward ? size - 1 - vert : vert
          if (!isFunction[y][x] && i < data.length * 8) {
            modules[y][x] = getBit(data[i >>> 3], 7 - (i & 7))
            i += 1
          }
        }
      }
    }
  }

  // ---- 掩码 ----

  const maskCondition = (mask: number, x: number, y: number): boolean => {
    switch (mask) {
      case 0: return (x + y) % 2 === 0
      case 1: return y % 2 === 0
      case 2: return x % 3 === 0
      case 3: return (x + y) % 3 === 0
      case 4: return (Math.floor(x / 3) + Math.floor(y / 2)) % 2 === 0
      case 5: return ((x * y) % 2) + ((x * y) % 3) === 0
      case 6: return (((x * y) % 2) + ((x * y) % 3)) % 2 === 0
      case 7: return (((x + y) % 2) + ((x * y) % 3)) % 2 === 0
      default: throw new RangeError('掩码编号必须在 0–7 之间')
    }
  }

  const applyMask = (mask: number) => {
    for (let y = 0; y < size; y += 1) {
      for (let x = 0; x < size; x += 1) {
        if (!isFunction[y][x] && maskCondition(mask, x, y)) {
          modules[y][x] = !modules[y][x]
        }
      }
    }
  }

  // ---- 掩码罚分（ISO 四项规则的确定性实现） ----

  // 罚分规则 3：类定位图形每处 +40，在下方行 / 列扫描中分别调用计入
  const finderLikePenalty = (line: readonly boolean[]): number => {
    // 检测 1011101 且任一侧紧邻 4 个浅色模块的类定位图形；边界外视为浅色。
    const seq = [false, false, false, false, ...line, false, false, false, false].map((v) => (v ? 1 : 0))
    const patA = [1, 0, 1, 1, 1, 0, 1, 0, 0, 0, 0]
    const patB = [0, 0, 0, 0, 1, 0, 1, 1, 1, 0, 1]
    let count = 0
    for (let i = 0; i + 11 <= seq.length; i += 1) {
      let matchA = true
      let matchB = true
      for (let j = 0; j < 11; j += 1) {
        if (seq[i + j] !== patA[j]) matchA = false
        if (seq[i + j] !== patB[j]) matchB = false
        if (!matchA && !matchB) break
      }
      if (matchA || matchB) count += 1
    }
    return count * 40
  }

  const getPenaltyScore = (): number => {
    let result = 0
    // 规则 1：行 / 列连续同色 >= 5
    for (let y = 0; y < size; y += 1) {
      let run = 1
      for (let x = 1; x < size; x += 1) {
        if (modules[y][x] === modules[y][x - 1]) {
          run += 1
          if (run === 5) result += 3
          else if (run > 5) result += 1
        } else {
          run = 1
        }
      }
      result += finderLikePenalty(modules[y])
    }
    for (let x = 0; x < size; x += 1) {
      const column: boolean[] = []
      let run = 1
      for (let y = 0; y < size; y += 1) {
        column.push(modules[y][x])
        if (y > 0) {
          if (modules[y][x] === modules[y - 1][x]) {
            run += 1
            if (run === 5) result += 3
            else if (run > 5) result += 1
          } else {
            run = 1
          }
        }
      }
      result += finderLikePenalty(column)
    }
    // 规则 2：2x2 同色块
    for (let y = 0; y < size - 1; y += 1) {
      for (let x = 0; x < size - 1; x += 1) {
        const color = modules[y][x]
        if (
          color === modules[y][x + 1] &&
          color === modules[y + 1][x] &&
          color === modules[y + 1][x + 1]
        ) {
          result += 3
        }
      }
    }
    // 规则 4：深浅比例偏离 50%
    let dark = 0
    for (const row of modules) {
      for (const cell of row) {
        if (cell) dark += 1
      }
    }
    const total = size * size
    // k = 深色占比偏离 50% 的「5% 档位」数，每档 +10 分
    const k = Math.ceil(Math.abs(dark * 20 - total * 10) / total) - 1
    result += k * 10
    return result
  }

  // ---- 组装 ----

  drawFunctionPatterns()
  drawCodewords(allCodewords)

  // 穷举 8 种掩码：利用 XOR 自逆特性施加后再撤销，最终只保留罚分最低的一种
  let bestMask = 0
  let bestPenalty = Infinity
  for (let mask = 0; mask < 8; mask += 1) {
    applyMask(mask)
    drawFormatBits(mask)
    const penalty = getPenaltyScore()
    if (penalty < bestPenalty) {
      bestPenalty = penalty
      bestMask = mask
    }
    applyMask(mask) // XOR 自逆，撤销掩码
  }
  applyMask(bestMask)
  drawFormatBits(bestMask)

  return modules
}