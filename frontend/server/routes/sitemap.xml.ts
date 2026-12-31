import { defineEventHandler, getRequestHeaders, getRequestURL, setResponseHeader } from 'h3'

interface SitemapItem {
  slug?: string
}

interface ExploreEnvelope {
  code?: number
  data?: {
    items?: SitemapItem[]
    total?: number
    page_size?: number
  }
}

function escapeXml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;')
    .replace(/'/g, '&apos;')
}

function resolveOrigin(event: Parameters<typeof getRequestHeaders>[0]): string {
  const headers = getRequestHeaders(event)
  const url = getRequestURL(event)
  const forwardedProto = headers['x-forwarded-proto']?.split(',')[0]?.trim()
  const forwardedHost = headers['x-forwarded-host']?.split(',')[0]?.trim()
  const host = forwardedHost || headers.host || url.host
  const proto = forwardedProto || url.protocol.replace(/:$/, '') || 'https'
  if (!host) return 'https://forkcraft.ai'
  return `${proto}://${host}`
}

async function fetchPublicSlugs(apiBase: string): Promise<string[]> {
  const slugs: string[] = []
  const seen = new Set<string>()
  const pageSize = 100
  const maxPages = 5
  const base = apiBase.replace(/\/+$/, '')

  for (let page = 1; page <= maxPages; page += 1) {
    const controller = new AbortController()
    const timer = setTimeout(() => controller.abort(), 3000)
    try {
      const response = await fetch(`${base}/api/v1/public/explore?page=${page}&page_size=${pageSize}`, {
        headers: { Accept: 'application/json' },
        signal: controller.signal
      })
      if (!response.ok) break
      const body = (await response.json()) as ExploreEnvelope
      if (body.code !== 0 || !body.data || !Array.isArray(body.data.items)) break
      for (const item of body.data.items) {
        const slug = typeof item.slug === 'string' ? item.slug.trim() : ''
        if (!slug || !/^[A-Za-z0-9_-]{1,128}$/.test(slug) || seen.has(slug)) continue
        seen.add(slug)
        slugs.push(slug)
      }
      if (body.data.items.length < pageSize) break
      const total = body.data.total ?? 0
      if (total > 0 && page * pageSize >= total) break
    } catch {
      break
    } finally {
      clearTimeout(timer)
    }
  }

  return slugs
}

export default defineEventHandler(async (event) => {
  const config = useRuntimeConfig(event)
  const internalApiBase =
    String((config as { internalApiBase?: string }).internalApiBase || '').trim() || 'http://go-api:8080'
  const origin = resolveOrigin(event).replace(/\/+$/, '')

  let slugs: string[] = []
  try {
    slugs = await fetchPublicSlugs(internalApiBase)
  } catch {
    slugs = []
  }

  const urls: string[] = [
    `  <url>\n    <loc>${escapeXml(`${origin}/`)}</loc>\n    <changefreq>daily</changefreq>\n    <priority>1.0</priority>\n  </url>`
  ]

  for (const slug of slugs) {
    urls.push(
      `  <url>\n    <loc>${escapeXml(`${origin}/p/${encodeURIComponent(slug)}`)}</loc>\n    <changefreq>weekly</changefreq>\n    <priority>0.8</priority>\n  </url>`
    )
  }

  const xml = [
    '<?xml version="1.0" encoding="UTF-8"?>',
    '<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">',
    ...urls,
    '</urlset>',
    ''
  ].join('\n')

  setResponseHeader(event, 'Content-Type', 'application/xml; charset=utf-8')
  setResponseHeader(event, 'Cache-Control', 'public, max-age=600, s-maxage=600')
  return xml
})
