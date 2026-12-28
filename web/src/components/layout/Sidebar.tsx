import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { alertsPath, useOpenAlerts } from '../../monitoring/OpenAlerts.tsx'
import { isWithin } from '../../router/match.ts'
import { Link, navigate, usePathname } from '../../router/router.tsx'
import { addressOf, placeOf, sectionOf } from '../../servers/address.ts'
import { useServers } from '../../servers/ServersProvider.tsx'
import { engineName } from '../../servers/engine.ts'
import { StateDot } from '../../servers/State.tsx'
import { useSession } from '../../session/SessionProvider.tsx'
import { ChevronDownIcon, Logo } from '../icons.tsx'
import { ChoiceMenu } from '../ui/Menu.tsx'
import { menuOf } from './navigation.ts'

/**
 * The name of the panel with its mark. It leads to the dashboard. In the bar
 * of a very narrow screen, or of a page made much bigger, only the mark fits.
 */
export function Brand({ inBar = false }: { inBar?: boolean }) {
  const { t } = useI18n()
  return (
    <Link to="/" className="flex items-center gap-2.5 rounded-lg text-[15px] font-semibold tracking-tight text-ink">
      <Logo />
      <span className={cx(inBar && 'max-[23rem]:sr-only')}>{t('app.name')}</span>
    </Link>
  )
}

/** Chooses the server that the menu and the pages are about. */
function ServerSwitch() {
  const { t } = useI18n()
  const { list, current, nameOf } = useServers()
  const { path } = placeOf(usePathname())
  if (!current) {
    return null
  }
  const name = nameOf(current)
  return (
    <ChoiceMenu
      label={t('servers.current', { name })}
      options={list.map((server) => ({ value: String(server.id), label: nameOf(server), icon: <StateDot server={server} /> }))}
      value={String(current.id)}
      // The other server has the same sections, and not the same resources.
      onChange={(id) => navigate(addressOf(Number(id), sectionOf(path) ?? '/', true))}
      button={{
        className:
          'mb-1.5 flex h-10 w-full cursor-pointer items-center gap-2.5 rounded-lg border border-line px-3 text-sm font-medium text-ink transition-colors hover:bg-raised',
        content: (
          <>
            <StateDot server={current} />
            <span className="min-w-0 flex-1 truncate text-left">{name}</span>
            <ChevronDownIcon className="size-4 shrink-0 text-faint" />
          </>
        ),
      }}
    />
  )
}

/** The menu of the sections. The wide layout and the drawer of a phone show the same one. */
export function SectionMenu({ onNavigate }: { onNavigate?: () => void }) {
  const { t } = useI18n()
  const session = useSession()
  const { several, current } = useServers()
  const pathname = usePathname()
  const place = placeOf(pathname)
  // Who silenced a problem knows about it.
  const problems = useOpenAlerts().open.filter(({ silencedBy }) => silencedBy === '').length
  const hasDocker = !(current?.state === 'connected' && current.engineState === 'missing')
  // A section that the role of the user does not include is not in the menu.
  // What a user can do on a server is not what it can do on another one.
  const groups = menuOf(several, hasDocker ? (current?.engine ?? '') : undefined)
    .filter((group) => !group.ofServer || current)
    .map((group) => ({
      ...group,
      sections: group.sections.filter(({ path, permission }) => {
        const ofPanel = sectionOf(path) === undefined
        return !permission || (ofPanel ? session.can(permission) : current?.permissions.includes(permission))
      }),
    }))
    .filter((group) => group.sections.length > 0)
  return (
    <nav aria-label={t('nav.label')} className="flex flex-col gap-6">
      {groups.map((group) => (
        <div key={group.sections[0]?.path}>
          {group.label ? <p className="px-3 pb-1.5 text-xs font-medium text-faint">{t(group.label, { engine: engineName(current?.engine ?? '') })}</p> : <ServerSwitch />}
          <ul className="flex flex-col gap-0.5">
            {group.sections.map(({ path, label, icon: Icon }) => {
              const ofPanel = sectionOf(path) === undefined
              const open = ofPanel ? place.server === undefined && isWithin(path, pathname) : isWithin(path, place.path)
              return (
                <li key={path}>
                  <Link
                    to={ofPanel || !current ? path : addressOf(current.id, path, several)}
                    onClick={onNavigate}
                    aria-current={open ? 'page' : undefined}
                    className={cx(
                      'flex h-9 items-center gap-3 rounded-lg px-3 text-sm transition-colors',
                      open ? 'bg-accent-soft font-medium text-accent' : 'text-muted hover:bg-raised hover:text-ink',
                    )}
                  >
                    <Icon className="size-[18px] shrink-0" />
                    {t(label)}
                    {path === alertsPath && problems > 0 && (
                      <span className="ml-auto min-w-5 rounded-full bg-danger-soft px-1.5 py-0.5 text-center text-xs font-medium text-danger tabular-nums">
                        <span aria-hidden="true">{problems}</span>
                        <span className="sr-only">{t('alerts.count', { count: problems })}</span>
                      </span>
                    )}
                  </Link>
                </li>
              )
            })}
          </ul>
        </div>
      ))}
    </nav>
  )
}

/** The side menu of the wide layout. */
export function Sidebar() {
  return (
    <aside className="sticky top-0 hidden h-dvh flex-col gap-6 overflow-y-auto border-r border-line bg-surface px-3 py-4 lg:flex">
      <div className="px-2">
        <Brand />
      </div>
      <SectionMenu />
    </aside>
  )
}
