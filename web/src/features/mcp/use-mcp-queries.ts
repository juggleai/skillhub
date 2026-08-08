import { useQuery } from '@tanstack/react-query'
import type { McpSearchParams } from '@/api/types'
import { mcpApi } from '@/api/client'
import { getI18nCacheKey } from '@/shared/hooks/query-keys'

export function getMcpCatalogQueryKey(params: McpSearchParams) {
  return [
    'mcp',
    'catalog',
    params.q ?? '',
    params.label ?? '',
    params.hostable ?? '',
    params.transport ?? '',
    params.page ?? 0,
    params.size ?? 12,
    getI18nCacheKey(),
  ] as const
}

export function getMcpDetailQueryKey(name: string) {
  return ['mcp', 'detail', name, getI18nCacheKey()] as const
}

export function getMcpLabelsQueryKey() {
  return ['mcp', 'labels', getI18nCacheKey()] as const
}

export function useMcpCatalog(params: McpSearchParams) {
  return useQuery({
    queryKey: getMcpCatalogQueryKey(params),
    queryFn: () => mcpApi.search(params),
    placeholderData: (previous) => previous,
  })
}

export function useMcpLabels() {
  return useQuery({
    queryKey: getMcpLabelsQueryKey(),
    queryFn: () => mcpApi.listLabels(),
  })
}

export function useMcpDetail(name: string) {
  return useQuery({
    queryKey: getMcpDetailQueryKey(name),
    queryFn: () => mcpApi.detail(name),
    enabled: !!name,
  })
}
