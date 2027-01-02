import { existsSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, it } from 'vitest'
import { findModelBrand, getModelIconUrl } from '../models'

const BANNER_FALLBACK_PLATFORMS = [
  { platform: 'deepseek', label: 'DeepSeek', icon: 'deepseek' },
  { platform: 'doubao', label: '豆包', icon: 'doubao' },
  { platform: 'kimi', label: 'Kimi', icon: 'kimi' },
  { platform: 'qwen', label: '通义千问', icon: 'qwen' },
  { platform: 'chatgpt', label: 'ChatGPT', icon: 'openai' },
  { platform: 'claude', label: 'Claude', icon: 'claude' }
] as const

describe('ImportExtensionBanner — platform icon contract', () => {
  it('maps all six fallback platforms to distinct official icons', () => {
    const urls = BANNER_FALLBACK_PLATFORMS.map((item) => getModelIconUrl(item.platform))
    expect(urls).toEqual(
      BANNER_FALLBACK_PLATFORMS.map((item) => `/icons/models/${item.icon}.svg`)
    )
    expect(new Set(urls).size).toBe(6)
  })

  it('resolves chatgpt to openai.svg, not the deepseek default fallback', () => {
    expect(findModelBrand('chatgpt')?.key).toBe('openai')
    expect(getModelIconUrl('chatgpt')).toBe('/icons/models/openai.svg')
  })

  it('every platform resolves to a real brand (no silent default fallback)', () => {
    for (const item of BANNER_FALLBACK_PLATFORMS) {
      expect(findModelBrand(item.platform), item.platform).not.toBeNull()
    }
  })

  it('all referenced icon assets exist under public/icons/models', () => {
    for (const item of BANNER_FALLBACK_PLATFORMS) {
      const file = resolve(__dirname, '../../public/icons/models', `${item.icon}.svg`)
      expect(existsSync(file), `${item.icon}.svg`).toBe(true)
    }
  })
})