import { useTranslation } from 'react-i18next'
import { Globe, KeyRound, Laptop, Lock, ShieldCheck, Terminal, Unlock, UserCheck } from 'lucide-react'
import type { McpServerSummary } from '@/api/types'
import { cn } from '@/shared/lib/utils'

const BADGE_BASE = 'inline-flex items-center gap-1 rounded-full px-2.5 py-1 text-xs font-medium whitespace-nowrap'

/**
 * 可托管性徽标。
 *
 * TIPS：这个徽标是选品页最关键的信息——它在列表阶段就告诉管理员
 * 「这条能不能配给组织」，而不是等到配置到一半才失败。
 */
export function HostableBadge({ server, className }: { server: McpServerSummary, className?: string }) {
  const { t } = useTranslation()

  if (server.hostable === 'desktop_only') {
    return (
      <span className={cn(BADGE_BASE, 'bg-secondary text-muted-foreground', className)}>
        <Laptop className="h-3 w-3" />
        {t('mcp.hostable.desktopOnly')}
      </span>
    )
  }
  if (server.hostable === 'needs_input') {
    return (
      <span className={cn(BADGE_BASE, 'bg-amber-500/10 text-amber-600 dark:text-amber-400', className)}>
        <KeyRound className="h-3 w-3" />
        {t('mcp.hostable.needsInput')}
      </span>
    )
  }
  return (
    <span className={cn(BADGE_BASE, 'bg-emerald-500/10 text-emerald-600 dark:text-emerald-400', className)}>
      <ShieldCheck className="h-3 w-3" />
      {t('mcp.hostable.yes')}
    </span>
  )
}

/** 凭据形态徽标：区分「一把 Key 全组织共用」与「每人授权自己的账号」。 */
export function CredentialBadge({ server, className }: { server: McpServerSummary, className?: string }) {
  const { t } = useTranslation()

  if (!server.requiresSecret) {
    return (
      <span className={cn(BADGE_BASE, 'bg-secondary text-muted-foreground', className)}>
        <Unlock className="h-3 w-3" />
        {t('mcp.credential.none')}
      </span>
    )
  }
  if (server.credentialModeHint === 'per_member') {
    return (
      <span className={cn(BADGE_BASE, 'bg-violet-500/10 text-violet-600 dark:text-violet-400', className)}>
        <UserCheck className="h-3 w-3" />
        {t('mcp.credential.perMember')}
      </span>
    )
  }
  return (
    <span className={cn(BADGE_BASE, 'bg-sky-500/10 text-sky-600 dark:text-sky-400', className)}>
      <Lock className="h-3 w-3" />
      {t('mcp.credential.shared')}
    </span>
  )
}

/** 传输形态徽标。 */
export function TransportBadge({ transport, className }: { transport: McpServerSummary['transport'], className?: string }) {
  const { t } = useTranslation()
  const isLocal = transport === 'stdio'

  return (
    <span className={cn(BADGE_BASE, 'bg-secondary text-muted-foreground', className)}>
      {isLocal ? <Terminal className="h-3 w-3" /> : <Globe className="h-3 w-3" />}
      {isLocal ? t('mcp.transport.local') : transport}
    </span>
  )
}

/** 把不可托管的原因码转成用户能看懂的一句话。 */
export function useHostableReasonText() {
  const { t } = useTranslation()

  return (reason: string): string => {
    switch (reason) {
      case 'STDIO_ONLY':
        return t('mcp.reason.stdioOnly')
      case 'LEGACY_SSE':
        return t('mcp.reason.legacySse')
      case 'MULTI_SECRET':
        return t('mcp.reason.multiSecret')
      case 'NOT_HTTPS':
        return t('mcp.reason.notHttps')
      case 'NO_TRANSPORT':
        return t('mcp.reason.noTransport')
      case 'URL_VARIABLE':
        return t('mcp.reason.urlVariable')
      default:
        return ''
    }
  }
}
