import { describe, expect, it } from 'vitest'
import { generateQrMatrix, gfMultiply, rsGeneratorPoly, rsRemainder } from '../qrcode'
import type { QrEccLevel } from '../qrcode'

function expectSquareMatrix(matrix: boolean[][], expectedSize: number) {
  expect(matrix).toHaveLength(expectedSize)
  for (const row of matrix) {
    expect(row).toHaveLength(expectedSize)
    for (const cell of row) {
      expect(typeof cell).toBe('boolean')
    }
  }
}

/** 校验 7×7 定位图形：深色外环 + 浅色内环 + 3×3 深色中心。 */
function expectFinderPattern(matrix: boolean[][], top: number, left: number) {
  for (let r = 0; r < 7; r += 1) {
    for (let c = 0; c < 7; c += 1) {
      const ring = r === 0 || r === 6 || c === 0 || c === 6
      const center = r >= 2 && r <= 4 && c >= 2 && c <= 4
      expect(matrix[top + r][left + c], `finder(${top},${left}) at (${r},${c})`).toBe(ring || center)
    }
  }
}

function expectFinderIntegrity(matrix: boolean[][]) {
  const size = matrix.length
  expectFinderPattern(matrix, 0, 0)
  expectFinderPattern(matrix, 0, size - 7)
  expectFinderPattern(matrix, size - 7, 0)
  // 分隔带必须为浅色
  for (let i = 0; i < 8; i += 1) {
    expect(matrix[7][i]).toBe(false)
    expect(matrix[i][7]).toBe(false)
    expect(matrix[7][size - 1 - i]).toBe(false)
    expect(matrix[i][size - 8]).toBe(false)
    expect(matrix[size - 8][i]).toBe(false)
    expect(matrix[size - 1 - i][7]).toBe(false)
  }
}

function expectTimingPatterns(matrix: boolean[][]) {
  const size = matrix.length
  for (let i = 8; i < size - 8; i += 1) {
    expect(matrix[6][i], `timing row at ${i}`).toBe(i % 2 === 0)
    expect(matrix[i][6], `timing col at ${i}`).toBe(i % 2 === 0)
  }
}

/** 读取左上角格式信息第一份拷贝的 15 位。 */
function readFormatBits(matrix: boolean[][]): number {
  let bits = 0
  const set = (index: number, dark: boolean) => {
    if (dark) bits |= 1 << index
  }
  for (let i = 0; i <= 5; i += 1) set(i, matrix[i][8])
  set(6, matrix[7][8])
  set(7, matrix[8][8])
  set(8, matrix[8][7])
  for (let i = 9; i < 15; i += 1) set(i, matrix[8][14 - i])
  return bits
}

/** (15,5) BCH 校验：格式信息码字 syndrome 必须为 0。 */
function bch15Syndrome(value: number): number {
  let v = value
  for (let i = 14; i >= 10; i -= 1) {
    if ((v >>> i) & 1) v ^= 0x537 << (i - 10)
  }
  return v
}

/** (18,6) BCH 校验：版本信息码字 syndrome 必须为 0。 */
function bch18Syndrome(value: number): number {
  let v = value
  for (let i = 17; i >= 12; i -= 1) {
    if ((v >>> i) & 1) v ^= 0x1f25 << (i - 12)
  }
  return v
}

function readVersionBits(matrix: boolean[][]): number {
  const size = matrix.length
  let bits = 0
  for (let i = 0; i < 18; i += 1) {
    const a = size - 11 + (i % 3)
    const b = Math.floor(i / 3)
    if (matrix[b][a]) bits |= 1 << i
  }
  return bits
}

const URLS = [
  'https://forkcraft.cn/p/solar-system-3d',
  'http://localhost/p/ai-u96ndk',
  'https://forkcraft.cn',
  'https://forkcraft.cn/p/a-very-long-project-slug-for-version-selection-check-0123456789'
]

describe('qrcode — GF(256) 与 Reed-Solomon', () => {
  it('GF(256) 乘法满足基本恒等式与约简', () => {
    for (let x = 0; x < 256; x += 17) {
      expect(gfMultiply(x, 0)).toBe(0)
      expect(gfMultiply(0, x)).toBe(0)
      expect(gfMultiply(x, 1)).toBe(x)
    }
    // x * x^7 = x^8 ≡ x^4+x^3+x^2+1 = 0x1D (mod 0x11D)
    expect(gfMultiply(2, 128)).toBe(0x1d)
    // 乘法交换律抽样
    expect(gfMultiply(0x53, 0xca)).toBe(gfMultiply(0xca, 0x53))
  })

  it('生成多项式与 ISO 已知系数一致', () => {
    expect(rsGeneratorPoly(2)).toEqual([3, 2])
    expect(rsGeneratorPoly(7)).toEqual([127, 122, 154, 164, 11, 68, 117])
    expect(rsGeneratorPoly(10)).toEqual([216, 194, 159, 111, 199, 94, 95, 113, 157, 193])
  })

  it('数据 + 纠错码字的 syndrome 恒为零（自洽校验）', () => {
    const data = [32, 91, 11, 120, 209, 114, 220, 77, 67, 64, 236, 17, 236, 17, 236, 17]
    for (const degree of [7, 10, 13, 18, 26]) {
      const divisor = rsGeneratorPoly(degree)
      const ecc = rsRemainder(data, divisor)
      expect(ecc).toHaveLength(degree)
      const syndrome = rsRemainder(data.concat(ecc), divisor)
      expect(syndrome.every((byte) => byte === 0)).toBe(true)
    }
  })
})

describe('qrcode — 矩阵结构（ISO/IEC 18004）', () => {
  it('短文本选择版本 1（21×21）', () => {
    const matrix = generateQrMatrix('HELLO')
    expectSquareMatrix(matrix, 21)
    expectFinderIntegrity(matrix)
    expectTimingPatterns(matrix)
    expect(matrix[21 - 8][8]).toBe(true) // 固定深色模块
  })

  it('典型分享 URL 生成有效方阵且功能图形完整', () => {
    for (const url of URLS) {
      for (const ecl of ['L', 'M'] as QrEccLevel[]) {
        const matrix = generateQrMatrix(url, ecl)
        const size = matrix.length
        expect(size % 4).toBe(1) // size = 17 + 4v
        expect(size).toBeGreaterThanOrEqual(21)
        expect(size).toBeLessThanOrEqual(49)
        expectSquareMatrix(matrix, size)
        expectFinderIntegrity(matrix)
        expectTimingPatterns(matrix)
        expect(matrix[size - 8][8]).toBe(true)
      }
    }
  })

  it('https://forkcraft.cn/p/solar-system-3d（37 字节）在 M 级选择版本 3（29×29）', () => {
    const matrix = generateQrMatrix('https://forkcraft.cn/p/solar-system-3d', 'M')
    expectSquareMatrix(matrix, 29)
  })

  it('http://localhost/p/ai-u96ndk（27 字节）L 级版本 2（25×25）、M 级版本 3（29×29）', () => {
    expectSquareMatrix(generateQrMatrix('http://localhost/p/ai-u96ndk', 'L'), 25)
    expectSquareMatrix(generateQrMatrix('http://localhost/p/ai-u96ndk', 'M'), 29)
  })

  it('容量边界驱动版本升级：v1→v2、v6→v7、v7→v8', () => {
    expect(generateQrMatrix('a'.repeat(17), 'L')).toHaveLength(21) // v1 L 容量 17 字节
    expect(generateQrMatrix('a'.repeat(18), 'L')).toHaveLength(25)
    expect(generateQrMatrix('a'.repeat(106), 'M')).toHaveLength(41) // v6 M 容量 106
    expect(generateQrMatrix('a'.repeat(107), 'M')).toHaveLength(45) // v7
    expect(generateQrMatrix('a'.repeat(122), 'M')).toHaveLength(45) // v7 M 容量 122
    expect(generateQrMatrix('a'.repeat(123), 'M')).toHaveLength(49) // v8
    expect(generateQrMatrix('a'.repeat(192), 'L')).toHaveLength(49) // v8 L 容量 192
  })

  it('UTF-8 多字节文本按字节容量选择版本', () => {
    const text = '复刻工坊'.repeat(3) // 12 字符 × 3 字节 = 36 字节
    const matrix = generateQrMatrix(text, 'M')
    expectSquareMatrix(matrix, 29) // v3 M 容量 42 字节
    expectFinderIntegrity(matrix)
  })

  it('超出版本 8 容量时抛出 RangeError', () => {
    expect(() => generateQrMatrix('a'.repeat(153), 'M')).toThrow(RangeError)
    expect(() => generateQrMatrix('a'.repeat(193), 'L')).toThrow(RangeError)
  })

  it('格式信息为有效 BCH 码字且纠错等级指示位正确', () => {
    const cases: Array<{ text: string; ecl: QrEccLevel; eccBits: number }> = [
      { text: 'HELLO', ecl: 'L', eccBits: 0b01 },
      { text: 'HELLO', ecl: 'M', eccBits: 0b00 },
      { text: 'https://forkcraft.cn/p/solar-system-3d', ecl: 'M', eccBits: 0b00 },
      { text: 'a'.repeat(130), ecl: 'M', eccBits: 0b00 }
    ]
    for (const { text, ecl, eccBits } of cases) {
      const matrix = generateQrMatrix(text, ecl)
      const raw = readFormatBits(matrix)
      const unmasked = raw ^ 0x5412
      expect(bch15Syndrome(unmasked), `format BCH for ${text.slice(0, 24)}/${ecl}`).toBe(0)
      expect(unmasked >>> 13).toBe(eccBits)
      const mask = (unmasked >>> 10) & 0b111
      expect(mask).toBeGreaterThanOrEqual(0)
      expect(mask).toBeLessThanOrEqual(7)
    }
  })

  it('版本 >= 7 时版本信息为有效 BCH 码字且版本号正确', () => {
    const v7 = generateQrMatrix('a'.repeat(110), 'M')
    expectSquareMatrix(v7, 45)
    const bits7 = readVersionBits(v7)
    expect(bch18Syndrome(bits7)).toBe(0)
    expect(bits7 >>> 12).toBe(7)

    const v8 = generateQrMatrix('a'.repeat(130), 'M')
    expectSquareMatrix(v8, 49)
    const bits8 = readVersionBits(v8)
    expect(bch18Syndrome(bits8)).toBe(0)
    expect(bits8 >>> 12).toBe(8)
  })

  it('输出确定：同一输入多次生成矩阵完全一致，不同输入矩阵不同', () => {
    const a = generateQrMatrix('https://forkcraft.cn/p/solar-system-3d')
    const b = generateQrMatrix('https://forkcraft.cn/p/solar-system-3d')
    expect(a).toEqual(b)
    const c = generateQrMatrix('http://localhost/p/ai-u96ndk')
    expect(a).not.toEqual(c)
  })

  it('深浅模块比例处于可扫描范围（30%–70%）', () => {
    for (const url of URLS) {
      const matrix = generateQrMatrix(url)
      const total = matrix.length * matrix.length
      const dark = matrix.flat().filter(Boolean).length
      const ratio = dark / total
      expect(ratio).toBeGreaterThan(0.3)
      expect(ratio).toBeLessThan(0.7)
    }
  })
})