import { Link, useParams, useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ArrowLeft, ExternalLink, Github, Info, KeyRound, Loader2 } from 'lucide-react'
import type { McpServerDetail, McpSetupInput } from '@/api/types'
import { CredentialBadge, HostableBadge, TransportBadge, useHostableReasonText } from '@/features/mcp/mcp-badges'
import { McpInstallPanel } from '@/features/mcp/mcp-install-panel'
import { useMcpDetail } from '@/features/mcp/use-mcp-queries'
import { EmptyState } from '@/shared/components/empty-state'
import { Button } from '@/shared/ui/button'
import { Card } from '@/shared/ui/card'
import { Tabs, TabsList, TabsTrigger, TabsContent } from '@/shared/ui/tabs'

const CATALOG_SEARCH = { q: '', label: '', page: 0 }

/**
 * MCP 详情页。
 *
 * 版式与技能详情页一致：左侧主栏承载标题、标签与分页内容，右侧边栏承载概览与配置项。
 */
export function McpDetailPage() {
  const { t } = useTranslation()
  const navigate = useNavigate()
  const { name } = useParams({ from: '/mcp/$name' })
  const decodedName = decodeURIComponent(name)
  const { data, isLoading, error } = useMcpDetail(decodedName)

  if (isLoading) {
    return (
      <div className="mx-auto max-w-6xl animate-fade-up">
        <div className="flex items-center justify-center gap-2 py-24 text-sm text-muted-foreground">
          <Loader2 className="h-4 w-4 animate-spin" />
          {t('mcp.detail.loading')}
        </div>
      </div>
    )
  }

  if (error || !data) {
    return (
      <div className="mx-auto max-w-6xl animate-fade-up">
        <EmptyState
          title={t('mcp.detail.notFound')}
          description={decodedName}
          action={<Button onClick={() => navigate({ to: '/mcp', search: CATALOG_SEARCH })}>{t('mcp.detail.backToCatalog')}</Button>}
        />
      </div>
    )
  }

  return (
    <div className="mx-auto flex max-w-6xl flex-col gap-8 animate-fade-up lg:flex-row">
      {/* 主栏 */}
      <div className="min-w-0 flex-1 space-y-8">
        <div className="space-y-3">
          <Button
            variant="ghost"
            size="sm"
            className="gap-2 px-0 text-muted-foreground hover:text-foreground"
            onClick={() => navigate({ to: '/mcp', search: CATALOG_SEARCH })}
          >
            <ArrowLeft className="h-4 w-4" />
            {t('mcp.detail.backToCatalog')}
          </Button>

          <div className="mb-1 flex flex-wrap items-center gap-3">
            <HostableBadge server={data} />
            <CredentialBadge server={data} />
            <TransportBadge transport={data.transport} />
          </div>

          {/* 源码仓库入口紧跟标题，与技能详情页的作者信息位置对应 */}
          <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
            <h1 className="text-balance font-heading text-4xl font-bold text-foreground">{data.title}</h1>
            {data.repositoryUrl && (
              <a
                href={data.repositoryUrl}
                target="_blank"
                rel="noreferrer noopener"
                className="inline-flex items-center gap-2 rounded-full border border-border/60 bg-background/85 px-3 py-1.5 text-sm text-muted-foreground shadow-sm backdrop-blur-sm transition-colors hover:border-primary/30 hover:text-foreground"
              >
                <Github className="h-3.5 w-3.5" aria-hidden="true" />
                {t('mcp.detail.repository')}
              </a>
            )}
          </div>

          <p className="break-all font-mono text-sm text-muted-foreground">
            {data.name} · v{data.latestVersion}
          </p>

          {data.description && (
            <p className="text-lg leading-relaxed text-muted-foreground">{data.description}</p>
          )}

          {data.labels.length > 0 && (
            <div className="flex flex-wrap gap-2">
              {data.labels.map((label) => (
                <Link
                  key={label}
                  to="/mcp"
                  search={{ ...CATALOG_SEARCH, label }}
                  className="inline-flex items-center rounded-full border border-slate-300 bg-slate-100 px-3 py-1 text-xs font-medium text-slate-800 transition-colors hover:bg-slate-200/80 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-primary/70 focus-visible:ring-offset-2"
                >
                  {t(`mcp.labels.${label}`)}
                </Link>
              ))}
            </div>
          )}

          <HostingNotice server={data} />
        </div>

        {/* 安装配置默认展开：访客点进详情最先要拿的就是能直接粘贴的配置。 */}
        <Tabs defaultValue="install">
          <TabsList>
            <TabsTrigger value="install">{t('mcp.detail.tabInstall')}</TabsTrigger>
            <TabsTrigger value="raw">{t('mcp.detail.tabRaw')}</TabsTrigger>
            <TabsTrigger value="tools">{t('mcp.detail.tabTools')}</TabsTrigger>
          </TabsList>

          <TabsContent value="install" className="mt-6">
            <Card className="p-8">
              <McpInstallPanel server={data} />
            </Card>
          </TabsContent>

          <TabsContent value="raw" className="mt-6">
            <Card className="overflow-hidden">
              <pre className="overflow-x-auto p-6 text-xs leading-relaxed">
                <code>{JSON.stringify(data.serverJson, null, 2)}</code>
              </pre>
            </Card>
          </TabsContent>

          <TabsContent value="tools" className="mt-6">
            {data.tools.length > 0 ? (
              <Card className="divide-y overflow-hidden" style={{ borderColor: 'hsl(var(--border-card))' }}>
                {data.tools.map((tool) => (
                  <div key={tool.name} className="flex flex-wrap items-baseline gap-x-3 gap-y-1 px-6 py-3.5">
                    <code className="font-mono text-sm text-foreground">{tool.name}</code>
                    <span className="text-sm text-muted-foreground">{tool.description}</span>
                  </div>
                ))}
              </Card>
            ) : (
              <Card className="p-8">
                <p className="text-sm leading-relaxed text-muted-foreground">{t('mcp.detail.toolsUnknown')}</p>
              </Card>
            )}
          </TabsContent>
        </Tabs>
      </div>

      {/* 边栏 */}
      <aside className="w-full flex-shrink-0 space-y-5 lg:w-80">
        <Card className="space-y-4 p-5">
          <div className="flex items-center gap-2">
            <Info className="h-4 w-4 text-muted-foreground" />
            <span className="font-heading text-sm font-semibold text-foreground">{t('mcp.detail.overviewTitle')}</span>
          </div>
          <dl className="space-y-2.5 text-sm">
            <OverviewRow label={t('mcp.detail.fieldTransport')} value={data.transport} mono />
            <OverviewRow label={t('mcp.detail.fieldAuth')} value={data.authHint} mono />
            <OverviewRow
              label={t('mcp.detail.fieldCredentialMode')}
              value={data.credentialModeHint === 'per_member' ? t('mcp.credential.perMember') : t('mcp.credential.shared')}
            />
            <OverviewRow label={t('mcp.detail.fieldTools')} value={data.toolCount > 0 ? String(data.toolCount) : '—'} />
            <OverviewRow label={t('mcp.detail.fieldSource')} value={data.source} />
            <OverviewRow
              label={t('mcp.detail.versionsTitle')}
              value={data.versions.map((item) => `v${item.version}`).join(', ')}
            />
          </dl>
        </Card>

        {(data.setupInputs.length > 0 || data.urlVariables.length > 0) && (
          <Card className="space-y-4 p-5">
            <div className="flex items-center gap-2">
              <KeyRound className="h-4 w-4 text-muted-foreground" />
              <span className="font-heading text-sm font-semibold text-foreground">{t('mcp.detail.setupTitle')}</span>
            </div>
            <div className="space-y-3">
              {data.urlVariables.map((variable) => (
                <SetupItem
                  key={`var-${variable.name}`}
                  name={variable.name}
                  placement={t('mcp.detail.placementUrlVariable')}
                  description={variable.description}
                  required={variable.isRequired}
                  secret={false}
                />
              ))}
              {data.setupInputs.map((input) => (
                <SetupItem
                  key={`input-${input.in}-${input.name}`}
                  name={input.name}
                  placement={placementLabel(input, t)}
                  description={input.description}
                  required={input.isRequired}
                  secret={input.isSecret}
                />
              ))}
            </div>
            <p className="text-xs leading-relaxed text-muted-foreground">{t('mcp.detail.setupHint')}</p>
          </Card>
        )}

        {data.websiteUrl && (
          <a href={data.websiteUrl} target="_blank" rel="noreferrer noopener" className="block">
            <Button className="w-full" variant="outline" size="lg">
              <ExternalLink className="mr-2 h-4 w-4" />
              {t('mcp.detail.website')}
            </Button>
          </a>
        )}
      </aside>
    </div>
  )
}

/**
 * 可托管性提示条。
 *
 * TIPS：desktop_only 必须给出具体原因而非只说「不支持」——
 * 用户据此判断是换一个 MCP，还是在桌面端自行安装。
 */
function HostingNotice({ server }: { server: McpServerDetail }) {
  const { t } = useTranslation()
  const reasonText = useHostableReasonText()

  if (server.hostable === 'yes') {
    return null
  }
  const isDesktopOnly = server.hostable === 'desktop_only'

  return (
    <Card
      className={
        isDesktopOnly
          ? 'border-border/60 bg-secondary/40 p-4 text-sm text-muted-foreground'
          : 'border-amber-500/30 bg-amber-500/5 p-4 text-sm text-muted-foreground'
      }
    >
      <div className="font-medium text-foreground">
        {isDesktopOnly ? t('mcp.detail.noticeDesktopOnly') : t('mcp.detail.noticeNeedsInput')}
      </div>
      <p className="mt-1 leading-relaxed">{reasonText(server.hostableReason)}</p>
    </Card>
  )
}

function OverviewRow({ label, value, mono = false }: { label: string, value: string, mono?: boolean }) {
  return (
    <div className="flex items-baseline justify-between gap-3">
      <dt className="shrink-0 text-muted-foreground">{label}</dt>
      <dd className={`min-w-0 truncate text-right text-foreground ${mono ? 'font-mono text-xs' : ''}`}>
        {value || '—'}
      </dd>
    </div>
  )
}

function SetupItem({
  name,
  placement,
  description,
  required,
  secret,
}: {
  name: string
  placement: string
  description: string
  required: boolean
  secret: boolean
}) {
  const { t } = useTranslation()

  return (
    <div className="space-y-1.5">
      <div className="flex flex-wrap items-center gap-1.5">
        <code className="font-mono text-sm text-foreground">{name}</code>
        <span className="rounded bg-secondary px-1.5 py-0.5 text-xs text-muted-foreground">{placement}</span>
        {secret && (
          <span className="inline-flex items-center gap-1 rounded bg-amber-500/10 px-1.5 py-0.5 text-xs text-amber-600 dark:text-amber-400">
            <KeyRound className="h-3 w-3" />
            {t('mcp.detail.secret')}
          </span>
        )}
        {required && <span className="text-xs text-destructive">{t('mcp.detail.required')}</span>}
      </div>
      {description && <p className="text-xs leading-relaxed text-muted-foreground">{description}</p>}
    </div>
  )
}

function placementLabel(input: McpSetupInput, t: (key: string) => string): string {
  switch (input.in) {
    case 'header':
      return t('mcp.detail.placementHeader')
    case 'query':
      return t('mcp.detail.placementQuery')
    case 'path':
      return t('mcp.detail.placementPath')
    case 'env':
      return t('mcp.detail.placementEnv')
    default:
      return input.in
  }
}
