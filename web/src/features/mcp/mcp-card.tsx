import { useTranslation } from 'react-i18next'
import { Info, Wrench } from 'lucide-react'
import type { McpServerSummary } from '@/api/types'
import { Card, CardContent } from '@/shared/ui/card'
import { cn } from '@/shared/lib/utils'
import { CredentialBadge, HostableBadge, TransportBadge, useHostableReasonText } from './mcp-badges'

/**
 * MCP 目录卡片。
 *
 * @param server 目录条目
 * @param onClick 点击卡片时的回调，通常跳转详情页
 */
export function McpCard({ server, onClick }: { server: McpServerSummary, onClick: () => void }) {
  const { t } = useTranslation()
  const reasonText = useHostableReasonText()
  const isDesktopOnly = server.hostable === 'desktop_only'

  return (
    <Card
      role="button"
      tabIndex={0}
      onClick={onClick}
      onKeyDown={(event) => {
        if (event.key === 'Enter' || event.key === ' ') {
          event.preventDefault()
          onClick()
        }
      }}
      className={cn(
        'h-full cursor-pointer focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
        isDesktopOnly && 'bg-secondary/40',
      )}
    >
      <CardContent className="flex h-full flex-col gap-3 p-5">
        <div className="flex items-start justify-between gap-3">
          <div className="min-w-0 flex-1">
            <h3 className="truncate font-heading text-base font-semibold text-foreground">{server.title}</h3>
            <p className="mt-0.5 truncate text-xs text-muted-foreground">{server.name}</p>
          </div>
          <span className="shrink-0 rounded-md bg-secondary px-2 py-0.5 text-xs text-muted-foreground">
            v{server.latestVersion}
          </span>
        </div>

        <p className="line-clamp-2 min-h-[2.5rem] text-sm leading-relaxed text-muted-foreground">
          {server.summary || t('mcp.card.noSummary')}
        </p>

        <div className="flex flex-wrap items-center gap-1.5">
          <HostableBadge server={server} />
          <CredentialBadge server={server} />
          <TransportBadge transport={server.transport} />
        </div>

        {isDesktopOnly && (
          <p className="flex items-start gap-1.5 rounded-lg bg-secondary/70 px-2.5 py-2 text-xs leading-relaxed text-muted-foreground">
            <Info className="mt-0.5 h-3.5 w-3.5 shrink-0" />
            <span>{reasonText(server.hostableReason)}</span>
          </p>
        )}

        <div className="mt-auto flex items-center justify-between pt-1 text-xs text-muted-foreground">
          <span className="flex items-center gap-1">
            <Wrench className="h-3.5 w-3.5" />
            {server.toolCount > 0 ? t('mcp.card.tools', { count: server.toolCount }) : t('mcp.card.toolsUnknown')}
          </span>
          <span className="truncate">{server.labels.map((label) => t(`mcp.labels.${label}`)).join(' · ')}</span>
        </div>
      </CardContent>
    </Card>
  )
}
