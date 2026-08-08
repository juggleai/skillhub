import { describe, expect, it } from 'vitest'
import en from '@/i18n/locales/en.json'
import zh from '@/i18n/locales/zh.json'

/**
 * 目录页面上每一个 hostable 原因码、分类 slug 都会被渲染成文案。
 * 少一条 key 就会在页面上直接暴露成原始 slug，因此中英两份必须成对存在。
 */
const HOSTABLE_REASONS = ['stdioOnly', 'legacySse', 'multiSecret', 'notHttps', 'noTransport', 'urlVariable']

const CATALOG_LABELS = [
  'dev-tools', 'databases', 'web-services', 'knowledge-base', 'productivity',
  'finance', 'media-creation', 'analytics', 'messaging', 'system-tools',
  'ai-systems', 'security', 'maps-location',
]

describe('mcp locale coverage', () => {
  it('defines every hostable reason in both locales', () => {
    for (const reason of HOSTABLE_REASONS) {
      expect(zh.mcp.reason, `zh 缺少 ${reason}`).toHaveProperty(reason)
      expect(en.mcp.reason, `en 缺少 ${reason}`).toHaveProperty(reason)
    }
  })

  it('defines every catalog label in both locales', () => {
    for (const label of CATALOG_LABELS) {
      expect(zh.mcp.labels, `zh 缺少 ${label}`).toHaveProperty(label)
      expect(en.mcp.labels, `en 缺少 ${label}`).toHaveProperty(label)
    }
  })

  it('keeps zh and en detail keys in sync', () => {
    expect(Object.keys(zh.mcp.detail).sort()).toEqual(Object.keys(en.mcp.detail).sort())
  })

  it('registers the catalog nav entry', () => {
    expect(zh.nav).toHaveProperty('mcp')
    expect(en.nav).toHaveProperty('mcp')
  })

  it('keeps the catalog top-level keys in sync across locales', () => {
    expect(Object.keys(zh.mcp).sort()).toEqual(Object.keys(en.mcp).sort())
    expect(Object.keys(zh.mcp.filter).sort()).toEqual(Object.keys(en.mcp.filter).sort())
  })
})
