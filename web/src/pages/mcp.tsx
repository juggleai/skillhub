import { startTransition, useEffect, useState } from 'react'
import { useNavigate, useSearch } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Loader2 } from 'lucide-react'
import { McpCard } from '@/features/mcp/mcp-card'
import { useMcpCatalog, useMcpLabels } from '@/features/mcp/use-mcp-queries'
import { SearchBar } from '@/features/search/search-bar'
import { EmptyState } from '@/shared/components/empty-state'
import { Pagination } from '@/shared/components/pagination'
import { SkeletonList } from '@/shared/components/skeleton-loader'
import { Button } from '@/shared/ui/button'
import { APP_SHELL_PAGE_CLASS_NAME } from '@/app/page-shell-style'

const PAGE_SIZE = 12

/**
 * MCP 目录页。
 *
 * 关键词、分类与分页同步进 URL，页面状态可分享可回退。
 *
 * TIPS：可托管性与传输形态只作为卡片徽标呈现，不做筛选维度。
 * 它们是组织选品时才需要的判断（见 jugglework-server 的选品抽屉），
 * 公共目录的访客要找的是「有哪些 MCP、能做什么」。
 */
export function McpCatalogPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const searchParams = useSearch({ from: '/mcp' })

  const q = searchParams.q ?? ''
  const label = searchParams.label ?? ''
  const page = searchParams.page ?? 0

  const [queryInput, setQueryInput] = useState(q)
  useEffect(() => setQueryInput(q), [q])

  const { data, isLoading, isFetching } = useMcpCatalog({ q, label, page, size: PAGE_SIZE })
  const { data: labels } = useMcpLabels()

  const applySearch = (next: Partial<{ q: string, label: string, page: number }>) => {
    startTransition(() => {
      navigate({
        to: '/mcp',
        search: { q, label, page: 0, ...next },
        replace: next.q !== undefined,
      })
    })
  }

  // 输入停顿 250ms 才写回 URL，避免每次击键都产生一条历史记录。
  useEffect(() => {
    if (queryInput === q) {
      return
    }
    const timeoutId = window.setTimeout(() => applySearch({ q: queryInput }), 250)
    return () => window.clearTimeout(timeoutId)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [queryInput, q])

  const totalPages = data ? Math.ceil(data.total / data.size) : 0
  const isUpdating = isFetching && !isLoading

  return (
    <div className={APP_SHELL_PAGE_CLASS_NAME}>
      <div className="mx-auto max-w-3xl">
        <SearchBar
          value={queryInput}
          placeholder={t('mcp.searchPlaceholder')}
          isSearching={isUpdating}
          onChange={setQueryInput}
          onSearch={(value) => applySearch({ q: value })}
        />
      </div>

      {/* 筛选与结果计数，版式与技能搜索页保持一致 */}
      <div className="space-y-4">
        <div className="flex flex-wrap items-center justify-between gap-4">
          <div className="flex flex-wrap items-center gap-2">
            <span className="shrink-0 text-sm font-medium text-muted-foreground">{t('mcp.filter.labelLabel')}</span>
            {labels?.map((item) => (
              <Button
                key={item.slug}
                variant={label === item.slug ? 'default' : 'outline'}
                size="sm"
                onClick={() => applySearch({ label: label === item.slug ? '' : item.slug })}
              >
                {t(`mcp.labels.${item.slug}`)}
                <span className="ml-1.5 opacity-60">{item.count}</span>
              </Button>
            ))}
          </div>

          {data && data.total > 0 && (
            <div className="text-sm text-muted-foreground">{t('mcp.results', { count: data.total })}</div>
          )}
        </div>

        {isUpdating ? (
          <div className="flex items-center gap-2 text-sm text-muted-foreground">
            <Loader2 className="h-4 w-4 animate-spin" />
            <span>{t('mcp.loadingMore')}</span>
          </div>
        ) : null}
      </div>

      {isLoading ? (
        <SkeletonList count={PAGE_SIZE} />
      ) : data && data.items.length > 0 ? (
        <>
          <div className="grid grid-cols-1 gap-5 md:grid-cols-2 lg:grid-cols-3">
            {data.items.map((server, index) => (
              <div key={server.name} className={`h-full animate-fade-up delay-${Math.min((index % 6) + 1, 6)}`}>
                <McpCard
                  server={server}
                  onClick={() => navigate({ to: '/mcp/$name', params: { name: encodeURIComponent(server.name) } })}
                />
              </div>
            ))}
          </div>
          {totalPages > 1 && (
            <Pagination page={page} totalPages={totalPages} onPageChange={(next) => applySearch({ page: next })} />
          )}
        </>
      ) : (
        <EmptyState
          title={t('mcp.empty.title')}
          description={q ? t('mcp.empty.descriptionFor', { q }) : t('mcp.empty.description')}
        />
      )}
    </div>
  )
}

