import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { AlertTriangle, Loader2 } from 'lucide-react'
import type { McpInstallClient, McpServerDetail } from '@/api/types'
import { mcpApi } from '@/api/client'
import { CopyButton } from '@/shared/components/copy-button'
import { Button } from '@/shared/ui/button'
import { getI18nCacheKey } from '@/shared/hooks/query-keys'

// 面向终端用户的客户端方言。
//
// TIPS：服务端还支持 jugglework-connection（组织连接草稿），但那是
// jugglework-server 选品时服务端到服务端调用的产物，不是访客能直接粘贴的配置，
// 因此不在公共目录里暴露。
const CLIENTS: Array<{ value: McpInstallClient, label: string }> = [
  { value: 'claude-code', label: 'Claude Code' },
  { value: 'opencode', label: 'JuggleWork Desktop' },
  { value: 'mcphub', label: 'MCPHub' },
]

/**
 * 安装配置面板。
 *
 * @param server MCP 目录详情
 *
 * TIPS：变体（remote / local）由服务端按可用传输兜底，但这里仍显式暴露切换——
 * 同时提供两种形态的 MCP，本地形态要执行进程，远程形态不用，用户需要自己选。
 */
export function McpInstallPanel({ server }: { server: McpServerDetail }) {
  const { t } = useTranslation()
  const hasRemote = server.transport !== 'stdio'
  const hasLocal = server.transport === 'stdio' || server.setupInputs.some((input) => input.in === 'env')

  const [client, setClient] = useState<McpInstallClient>('claude-code')
  const [variant, setVariant] = useState<'remote' | 'local'>(hasRemote ? 'remote' : 'local')

  const { data, isLoading, error } = useQuery({
    queryKey: ['mcp', 'install-config', server.name, client, variant, getI18nCacheKey()],
    queryFn: () => mcpApi.installConfig(server.name, client, variant),
    retry: false,
  })

  const configText = data ? JSON.stringify(data.config, null, 2) : ''

  return (
    <section className="space-y-4">
      {/* 客户端与形态都是同层级的选择项，统一用胶囊按钮，
          避免与详情页的一级 Tab 出现两条外观相同的标签栏。 */}
      <div className="flex flex-wrap items-center gap-2">
        <span className="shrink-0 text-sm font-medium text-muted-foreground">{t('mcp.detail.clientLabel')}</span>
        {CLIENTS.map((item) => (
          <Button
            key={item.value}
            variant={client === item.value ? 'default' : 'outline'}
            size="sm"
            onClick={() => setClient(item.value)}
          >
            {item.label}
          </Button>
        ))}
      </div>

      {hasRemote && hasLocal && (
        <div className="flex flex-wrap items-center gap-2">
          <span className="shrink-0 text-sm font-medium text-muted-foreground">{t('mcp.detail.variantLabel')}</span>
          <Button variant={variant === 'remote' ? 'default' : 'outline'} size="sm" onClick={() => setVariant('remote')}>
            {t('mcp.detail.variantRemote')}
          </Button>
          <Button variant={variant === 'local' ? 'default' : 'outline'} size="sm" onClick={() => setVariant('local')}>
            {t('mcp.detail.variantLocal')}
          </Button>
        </div>
      )}

      {isLoading ? (
        <div className="flex items-center gap-2 rounded-xl border bg-card p-6 text-sm text-muted-foreground" style={{ borderColor: 'hsl(var(--border-card))' }}>
          <Loader2 className="h-4 w-4 animate-spin" />
          {t('mcp.detail.installLoading')}
        </div>
      ) : error || !data ? (
        <p className="flex items-start gap-2 rounded-xl bg-amber-500/10 px-4 py-3 text-sm text-amber-700 dark:text-amber-400">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" />
          <span>{t('mcp.detail.installUnavailable')}</span>
        </p>
      ) : (
        <div className="space-y-3">
          <div className="relative">
            <pre className="overflow-x-auto rounded-xl border bg-secondary/40 p-4 text-xs leading-relaxed" style={{ borderColor: 'hsl(var(--border-card))' }}>
              <code>{configText}</code>
            </pre>
            <CopyButton
              text={configText}
              className="absolute right-3 top-3"
              ariaLabel={t('mcp.detail.copyConfig')}
            />
          </div>
          {data.notes.map((note) => (
            <p key={note} className="flex items-start gap-2 text-xs leading-relaxed text-muted-foreground">
              <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0" />
              <span>{note}</span>
            </p>
          ))}
        </div>
      )}
    </section>
  )
}
