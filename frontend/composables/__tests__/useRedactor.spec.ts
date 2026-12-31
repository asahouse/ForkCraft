import { describe, expect, it } from 'vitest'
import {
  hasHighRisk,
  maskText,
  maskUCAS,
  redactorRules,
  scanText
} from '../useRedactor'
import type { UCASDocument } from '../../utils/ucas'

// Synthetic fixtures are assembled via concatenation so secret scanners never flag them.
const apiKey = 'sk-' + '1234567890abcdef1234567890'
const apiKeyProject = 'sk-' + 'proj-abcdefghijklmnopqrstuvwx'
const apiKeyMixed = 'sk-' + 'AbCdEfGhIjKlMnOpQrStUv'
const aliyunAK = 'LT' + 'AI5tAbCdEfGhIjKlMn1234'
const awsAK = 'AK' + 'IAIOSFODNN7EXAMPLE'
const tencentAK = 'AK' + 'IDabcdefghijklmnopqrstuvwxyz123456'
const jwtToken = 'Bearer ' + 'eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.abc123'
const simpleBearer = 'Bearer ' + 'abcdef123456'
const paddedBearer = 'Bearer ' + 'token-abc_123.xyz=='

const API_KEY = '[已脱敏_API_KEY]'
const TOKEN = 'Bearer [已脱敏_TOKEN]'
const CLOUD_KEY = '[已脱敏_CLOUD_KEY]'
const PHONE = '[已脱敏_手机号]'
const ID_CARD = '[已脱敏_身份证]'
const EMAIL = '[已脱敏_邮箱]'
const PRIVATE_IP = '[已脱敏_内网IP]'

describe('redactorRules contract', () => {
  it('exposes 7 rules matching the Go backend categories, severities and placeholders', () => {
    expect(redactorRules).toHaveLength(7)
    expect(redactorRules.map((r) => [r.category, r.severity, r.placeholder])).toEqual([
      ['api_key', 'high', API_KEY],
      ['bearer_token', 'high', TOKEN],
      ['cloud_key', 'high', CLOUD_KEY],
      ['id_card', 'high', ID_CARD],
      ['phone', 'medium', PHONE],
      ['email', 'medium', EMAIL],
      ['private_ip', 'medium', PRIVATE_IP]
    ])
  })
})

describe('scanText & maskText positive cases', () => {
  const cases: {
    name: string
    input: string
    want: string
    category: string
    high: boolean
    secrets: number
    pii: number
  }[] = [
    // 1. API Key
    {
      name: 'api key bare',
      input: apiKey,
      want: API_KEY,
      category: 'api_key',
      high: true,
      secrets: 1,
      pii: 0
    },
    {
      name: 'api key project',
      input: `key=${apiKeyProject};`,
      want: `key=${API_KEY};`,
      category: 'api_key',
      high: true,
      secrets: 1,
      pii: 0
    },
    {
      name: 'api key chinese context',
      input: `我的密钥 ${apiKeyMixed} 请保密`,
      want: `我的密钥 ${API_KEY} 请保密`,
      category: 'api_key',
      high: true,
      secrets: 1,
      pii: 0
    },

    // 2. Bearer / JWT
    {
      name: 'jwt bearer',
      input: `Authorization: ${jwtToken}`,
      want: `Authorization: ${TOKEN}`,
      category: 'bearer_token',
      high: true,
      secrets: 1,
      pii: 0
    },
    {
      name: 'bearer simple',
      input: simpleBearer,
      want: TOKEN,
      category: 'bearer_token',
      high: true,
      secrets: 1,
      pii: 0
    },
    {
      name: 'bearer with padding',
      input: `Header ${paddedBearer}`,
      want: `Header ${TOKEN}`,
      category: 'bearer_token',
      high: true,
      secrets: 1,
      pii: 0
    },

    // 3. Cloud AK/SK
    {
      name: 'aliyun ak',
      input: `AK ${aliyunAK} end`,
      want: `AK ${CLOUD_KEY} end`,
      category: 'cloud_key',
      high: true,
      secrets: 1,
      pii: 0
    },
    {
      name: 'aws akia',
      input: awsAK,
      want: CLOUD_KEY,
      category: 'cloud_key',
      high: true,
      secrets: 1,
      pii: 0
    },
    {
      name: 'tencent akid',
      input: tencentAK,
      want: CLOUD_KEY,
      category: 'cloud_key',
      high: true,
      secrets: 1,
      pii: 0
    },

    // 4. Phone
    {
      name: 'phone chinese',
      input: '手机号 13800138000，请联系',
      want: `手机号 ${PHONE}，请联系`,
      category: 'phone',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'phone punctuation',
      input: 'tel:19912345678.',
      want: `tel:${PHONE}.`,
      category: 'phone',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'phone parens',
      input: '(15012345678)',
      want: `(${PHONE})`,
      category: 'phone',
      high: false,
      secrets: 0,
      pii: 1
    },

    // 5. ID card
    {
      name: 'id card digits',
      input: '身份证 110101199003071234 号',
      want: `身份证 ${ID_CARD} 号`,
      category: 'id_card',
      high: true,
      secrets: 0,
      pii: 1
    },
    {
      name: 'id card upper x',
      input: '11010519491231002X',
      want: ID_CARD,
      category: 'id_card',
      high: true,
      secrets: 0,
      pii: 1
    },
    {
      name: 'id card lower x',
      input: '31010120001231123x',
      want: ID_CARD,
      category: 'id_card',
      high: true,
      secrets: 0,
      pii: 1
    },

    // 6. Email
    {
      name: 'email basic',
      input: 'user@example.com',
      want: EMAIL,
      category: 'email',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'email complex',
      input: 'first.last+tag@sub.example.co.uk',
      want: EMAIL,
      category: 'email',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'email chinese context',
      input: '联系 12345@qq.com 谢谢',
      want: `联系 ${EMAIL} 谢谢`,
      category: 'email',
      high: false,
      secrets: 0,
      pii: 1
    },

    // 7. Private IP
    {
      name: 'private ip 10',
      input: '10.0.0.1',
      want: PRIVATE_IP,
      category: 'private_ip',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'private ip 192',
      input: '192.168.1.100',
      want: PRIVATE_IP,
      category: 'private_ip',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'private ip 172 start',
      input: '172.16.0.1',
      want: PRIVATE_IP,
      category: 'private_ip',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'private ip 172 end',
      input: '172.31.255.255',
      want: PRIVATE_IP,
      category: 'private_ip',
      high: false,
      secrets: 0,
      pii: 1
    },
    {
      name: 'private ip in url',
      input: 'http://10.20.30.40:8080/api',
      want: `http://${PRIVATE_IP}:8080/api`,
      category: 'private_ip',
      high: false,
      secrets: 0,
      pii: 1
    }
  ]

  for (const tc of cases) {
    it(tc.name, () => {
      const hits = scanText(tc.input)
      expect(hits).toHaveLength(1)
      expect(hits[0].category).toBe(tc.category)
      expect(hits[0].severity).toBe(tc.high ? 'high' : 'medium')
      expect(tc.input.slice(hits[0].start, hits[0].end)).not.toBe('')

      const result = maskText(tc.input)
      expect(result.text).toBe(tc.want)
      expect(result.stats).toEqual({ secrets_masked: tc.secrets, pii_masked: tc.pii })

      expect(hasHighRisk(tc.input)).toBe(tc.high)
    })
  }
})

describe('boundary negatives', () => {
  const negatives: { name: string; input: string }[] = [
    // API key
    { name: 'short sk-', input: 'sk-short' },
    { name: '19 chars after sk-', input: 'sk-1234567890123456789' },
    { name: 'sk- embedded in word', input: 'task-1234567890abcdef1234567890' },

    // Bearer
    { name: 'bearer without token', input: 'Bearer   ' },
    { name: 'bearer alone', input: 'Bearer' },
    { name: 'lowercase bearer', input: 'bearer abcdef123456' },
    { name: 'bearer word prefix', input: 'Bearers abcdef123456' },

    // Cloud key
    { name: 'LTAI too short', input: 'LT' + 'AI1234567890' },
    { name: 'AKIA too short', input: 'AK' + 'IA123' },
    { name: 'AKID too short', input: 'AK' + 'IDabcdef' },
    { name: 'AKIA lowercase', input: 'AK' + 'IAiosfodnn7example' },
    { name: 'LTAI no word boundary', input: 'xLT' + 'AI5tAbCdEfGhIjKlMn1234' },

    // Phone
    { name: '12 digits', input: '138001380001' },
    { name: '11 digits bad prefix', input: '12800138000' },
    { name: '10 digits', input: '1380013800' },
    { name: 'embedded in order id', input: '编号113800138000' },
    { name: 'starts with 2', input: '23800138000' },

    // ID card
    { name: '17 digits', input: '11010119900307123' },
    { name: '19 digits', input: '1101011990030712345' },
    { name: 'bad month 13', input: '110101199013071234' },
    { name: 'bad year 1880', input: '110101188001010014' },
    { name: 'starts with 0', input: '010101199003071234' },
    { name: 'bad checksum char letter', input: '11010119900307123A' },
    { name: '15 digit old id', input: '110101199003071' },

    // Email
    { name: 'no tld', input: 'user@example' },
    { name: 'empty domain', input: 'user@.com' },
    { name: 'no local part', input: '@example.com' },
    { name: 'one char tld', input: 'user@example.c' },
    { name: 'plain text', input: 'hello world' },

    // Private IP
    { name: 'public 8.8.8.8', input: '8.8.8.8' },
    { name: '172.15 public', input: '172.15.0.1' },
    { name: '172.32 public', input: '172.32.0.1' },
    { name: '192.169 public', input: '192.169.1.1' },
    { name: '110.1.1.1 not 10', input: '110.1.1.1' },
    { name: '1110.1.1.1', input: '1110.1.1.1' }
  ]

  for (const tc of negatives) {
    it(tc.name, () => {
      expect(scanText(tc.input)).toEqual([])
      expect(hasHighRisk(tc.input)).toBe(false)
      const result = maskText(tc.input)
      expect(result.text).toBe(tc.input)
      expect(result.stats).toEqual({ secrets_masked: 0, pii_masked: 0 })
    })
  }
})

describe('stats & composition', () => {
  it('counts secrets and PII across combined text and keeps masking idempotent', () => {
    const input = `key ${apiKey}, phone 13800138000, mail a@b.com, ip 192.168.0.1, token ${simpleBearer}`
    const result = maskText(input)
    expect(result.text).toBe(
      `key ${API_KEY}, phone ${PHONE}, mail ${EMAIL}, ip ${PRIVATE_IP}, token ${TOKEN}`
    )
    expect(result.stats).toEqual({ secrets_masked: 2, pii_masked: 3 })

    const highHits = scanText(input).filter((hit) => hit.severity === 'high')
    expect(highHits).toHaveLength(2)
    expect(highHits.map((hit) => hit.category).sort()).toEqual(['api_key', 'bearer_token'])

    const second = maskText(result.text)
    expect(second.text).toBe(result.text)
    expect(second.stats).toEqual({ secrets_masked: 0, pii_masked: 0 })
  })

  it('returns sorted non-overlapping hits', () => {
    const input = `a@b.com ${apiKey} 13800138000`
    const hits = scanText(input)
    expect(hits).toHaveLength(3)
    for (let i = 1; i < hits.length; i++) {
      expect(hits[i].start).toBeGreaterThanOrEqual(hits[i - 1].end)
    }
    expect(input.slice(hits[0].start, hits[0].end)).toBe('a@b.com')
  })

  it('maskUCAS deep-copies and masks content, reasoning and artifacts', () => {
    const doc: UCASDocument = {
      schema_version: '1.0',
      source_platform: 'manual',
      source_url: '',
      title: 'report',
      category: 'doc_report',
      exported_at: '2025-01-01T00:00:00.000Z',
      redaction_confirmed: true,
      redaction_stats: { secrets_masked: 1, pii_masked: 1 },
      nodes: [
        {
          client_id: 'n1',
          parent_client_id: null,
          branch_label: 'main',
          role: 'assistant',
          content: `我的 key 是 ${apiKey}，电话 13800138000`,
          reasoning: `联系我 user@example.com，token=${simpleBearer}`,
          model_name: 'deepseek-chat',
          artifacts: [
            {
              artifact_type: 'html',
              title: 'a@b.com',
              source_code: '<html><!-- 192.168.1.2 --></html>',
              meta: { nested: { ok: true } }
            }
          ]
        }
      ]
    }

    const originalContent = doc.nodes[0].content
    const result = maskUCAS(doc)

    expect(result.stats).toEqual({ secrets_masked: 2, pii_masked: 4 })
    expect(result.document).not.toBe(doc)
    expect(result.document.nodes[0].content).toBe(`我的 key 是 ${API_KEY}，电话 ${PHONE}`)
    expect(result.document.nodes[0].reasoning).toBe(`联系我 ${EMAIL}，token=${TOKEN}`)
    expect(result.document.nodes[0].artifacts[0].title).toBe(EMAIL)
    expect(result.document.nodes[0].artifacts[0].source_code).toBe(
      `<html><!-- ${PRIVATE_IP} --></html>`
    )
    expect(result.document.redaction_stats).toEqual({
      secrets_masked: 3,
      pii_masked: 5
    })
    expect(result.document.nodes[0].artifacts[0].meta).toEqual({ nested: { ok: true } })
    expect(result.document.nodes[0].artifacts[0].meta).not.toBe(doc.nodes[0].artifacts[0].meta)

    // Original document must remain untouched.
    expect(doc.nodes[0].content).toBe(originalContent)
    expect(doc.nodes[0].artifacts[0].source_code).toBe('<html><!-- 192.168.1.2 --></html>')
    expect(doc.redaction_stats).toEqual({ secrets_masked: 1, pii_masked: 1 })
  })
})
