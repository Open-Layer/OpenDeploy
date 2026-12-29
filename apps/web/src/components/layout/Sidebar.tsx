import { useCallback, useId, useState } from 'react'
import { call } from '../../api/client.ts'
import { useQuery } from '../../api/query.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { readStored, writeStored } from '../../lib/storage.ts'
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

/** The groups of the menu that somebody closed in this browser. */
const closedKey = 'opendeploy.menu.closed'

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

/** The version of the panel, beside its name. Who can update it sees there that there is another one. */
export function Version() {
  const { can } = useSession()
  return can('settings.manage') ? <NewerVersion /> : <CurrentVersion />
}

function NewerVersion() {
  const { t } = useI18n()
  const { data } = useQuery(useCallback(() => call('panelVersion'), []))
  if (!data?.newer) {
    return <CurrentVersion />
  }
  return (
    <Link
      to="/settings"
      aria-label={t('panel.update', { version: data.latest })}
      title={t('panel.available', { version: data.latest })}
      className="min-w-0 truncate rounded-full bg-accent-soft px-2 py-0.5 text-xs font-medium text-accent hover:underline"
    >
      {t('panel.submit')}
    </Link>
  )
}

function CurrentVersion() {
  const { t } = useI18n()
  const { data } = useQuery(useCallback(() => call('metaVersion'), []))
  return (
    data && (
      <span aria-label={t('app.version', { version: data.version })} role="note" className="min-w-0 truncate rounded-full border border-line px-2 py-0.5 text-xs text-muted tabular-nums">
        {/^\d/.test(data.version) ? `v${data.version}` : data.version}
      </span>
    )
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
  const [closed, setClosed] = useState(() => readStored(closedKey)?.split(' ') ?? [])
  const listId = useId()
  const toggle = (group: string) => {
    const next = closed.includes(group) ? closed.filter((one) => one !== group) : [...closed, group]
    setClosed(next)
    writeStored(closedKey, next.join(' '))
  }
  const isOpen = (path: string) =>
    sectionOf(path) === undefined ? place.server === undefined && isWithin(path, pathname) : isWithin(path, place.path)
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
    <nav aria-label={t('nav.label')} className="flex flex-col gap-4">
      {groups.map(({ id, label, ofServer, sections }, index) => {
        const isClosed = label !== undefined && closed.includes(id)
        // A closed group still says where the person is.
        const shown = isClosed ? sections.filter(({ path }) => isOpen(path)) : sections
        // With several servers, a line ends what is about the one of the list.
        const endsServer = several && !ofServer && groups[index - 1]?.ofServer
        return (
          <div key={id} className={cx(endsServer && 'border-t border-line pt-4')}>
            {id === 'server' && <ServerSwitch />}
            {label && (
              <button
                type="button"
                aria-expanded={!isClosed}
                aria-controls={`${listId}-${id}`}
                onClick={() => toggle(id)}
                className="mb-0.5 flex h-7 w-full cursor-pointer items-center justify-between rounded-lg px-3 text-xs font-medium text-faint transition-colors hover:text-ink"
              >
                {t(label, { engine: engineName(current?.engine ?? '') })}
                <ChevronDownIcon className={cx('size-3.5 shrink-0 transition-transform', isClosed && '-rotate-90')} />
              </button>
            )}
            <ul id={`${listId}-${id}`} className="flex flex-col gap-0.5">
              {shown.map(({ path, label: name, icon: Icon }) => (
                <li key={path}>
                  <Link
                    to={sectionOf(path) === undefined || !current ? path : addressOf(current.id, path, several)}
                    onClick={onNavigate}
                    aria-current={isOpen(path) ? 'page' : undefined}
                    className={cx(
                      'flex h-9 items-center gap-3 rounded-lg px-3 text-sm transition-colors lg:h-8',
                      isOpen(path) ? 'bg-accent-soft font-medium text-accent' : 'text-muted hover:bg-raised hover:text-ink',
                    )}
                  >
                    <Icon className="size-[18px] shrink-0" />
                    {t(name)}
                    {path === alertsPath && problems > 0 && (
                      <span className="ml-auto min-w-5 rounded-full bg-danger-soft px-1.5 py-0.5 text-center text-xs font-medium text-danger tabular-nums">
                        <span aria-hidden="true">{problems}</span>
                        <span className="sr-only">{t('alerts.count', { count: problems })}</span>
                      </span>
                    )}
                  </Link>
                </li>
              ))}
            </ul>
          </div>
        )
      })}
    </nav>
  )
}

/** The side menu of the wide layout. */
export function Sidebar() {
  return (
    <aside className="sticky top-0 hidden h-dvh flex-col gap-6 overflow-y-auto border-r border-line bg-surface px-3 py-4 lg:flex">
      <div className="flex items-center justify-between gap-2 px-2">
        <Brand />
        <Version />
      </div>
      <SectionMenu />
    </aside>
  )
}
