import { describe, expect, it } from 'vitest'
import {
  getMcpCatalogQueryKey,
  getMcpDetailQueryKey,
  getMcpLabelsQueryKey,
  useMcpCatalog,
  useMcpDetail,
  useMcpLabels,
} from './use-mcp-queries'

describe('mcp query keys', () => {
  it('normalizes missing filters so cache keys stay stable', () => {
    expect(getMcpCatalogQueryKey({})).toEqual(['mcp', 'catalog', '', '', '', '', 0, 12, 'en'])
  })

  it('separates cache entries per filter combination', () => {
    const hostable = getMcpCatalogQueryKey({ hostable: 'yes' })
    const desktopOnly = getMcpCatalogQueryKey({ hostable: 'desktop_only' })
    expect(hostable).not.toEqual(desktopOnly)
  })

  it('keys detail and label queries by name and locale', () => {
    expect(getMcpDetailQueryKey('com.amap/amap-maps')).toEqual(['mcp', 'detail', 'com.amap/amap-maps', 'en'])
    expect(getMcpLabelsQueryKey()).toEqual(['mcp', 'labels', 'en'])
  })
})

describe('mcp query hooks', () => {
  it('exposes catalog, labels and detail hooks', () => {
    expect(useMcpCatalog).toBeTypeOf('function')
    expect(useMcpLabels).toBeTypeOf('function')
    expect(useMcpDetail).toBeTypeOf('function')
  })
})
