import type { ReactNode } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { buildPath } from '../../router/match.ts'
import { Link } from '../../router/router.tsx'
import { useServer } from '../../servers/ServersProvider.tsx'
import { MoreIcon } from '../icons.tsx'
import { Card } from './Card.tsx'
import { ActionMenu, type Action } from './Menu.tsx'

interface ResourceCardProps {
  /** The name of the resource. */
  name: string
  /** What goes under the name, as the driver of a network. */
  detail: ReactNode
  /** Its states. */
  badges?: ReactNode
  actions: readonly Action[]
  /** Opens its description. */
  onOpen: () => void
  children?: ReactNode
}

/** An image, a volume or a network in a list. */
export function ResourceCard({ name, detail, badges, actions, onOpen, children }: ResourceCardProps) {
  const { t } = useI18n()
  return (
    <Card role="group" aria-label={name} className="opens flex h-full flex-col gap-3 pt-4 pr-3 pb-4 pl-5 transition-colors hover:border-line-strong">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1 pt-1">
          <h2 className="text-sm font-semibold text-ink">
            <button data-opens type="button" onClick={onOpen} title={name} className="block max-w-full cursor-pointer truncate rounded text-left hover:text-accent">
              {name}
            </button>
          </h2>
          <div className="mt-0.5 truncate text-xs text-muted">{detail}</div>
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      {badges && <div className="flex flex-wrap items-center gap-1.5 pr-2">{badges}</div>}
      {children && <div className="mt-auto flex flex-col gap-1.5 pr-2 text-sm text-muted">{children}</div>}
    </Card>
  )
}

/** The containers that use a resource, with a link to each one. */
export function UsedBy({ names, limit = 3 }: { names: readonly string[]; limit?: number }) {
  const { t } = useI18n()
  const { to } = useServer()
  if (names.length === 0) {
    return <p>{t('common.unused')}</p>
  }
  return (
    <p className="min-w-0 break-words">
      {t('common.usedBy')}{' '}
      {names.slice(0, limit).map((name, index) => (
        <span key={name}>
          {index > 0 && ', '}
          <Link to={to(buildPath('/containers/:name', { name }))} className="font-medium text-ink hover:text-accent">
            {name}
          </Link>
        </span>
      ))}
      {names.length > limit && ` +${names.length - limit}`}
    </p>
  )
}

/** What a person sees in the place of a value that could be a password. */
export const hiddenValue = '••••••'

/**
 * The names and values of a resource, as its labels. The server sends an empty
 * value in the place of one that the role of the person cannot see.
 */
export function Pairs({ values, empty }: { values: Record<string, string>; empty: string }) {
  const { can } = useServer()
  const entries = Object.entries(values)
  if (entries.length === 0) {
    return <p className="text-sm text-muted">{empty}</p>
  }
  return (
    <ul className="divide-y divide-line">
      {entries.map(([name, value]) => (
        <li key={name} className="grid gap-x-4 gap-y-0.5 py-1.5 font-mono text-xs sm:grid-cols-2">
          <span className="min-w-0 break-all text-ink">{name}</span>
          <span className="min-w-0 break-all text-muted">{value === '' && !can('secrets.read') ? hiddenValue : value}</span>
        </li>
      ))}
    </ul>
  )
}
