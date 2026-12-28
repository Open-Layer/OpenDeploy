import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { isWithin } from '../../router/match.ts'
import { Link, usePathname } from '../../router/router.tsx'
import { useSession } from '../../session/SessionProvider.tsx'
import { Logo } from '../icons.tsx'
import { navigation } from './navigation.ts'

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

/** The menu of the sections. The wide layout and the drawer of a phone show the same one. */
export function SectionMenu({ onNavigate }: { onNavigate?: () => void }) {
  const { t } = useI18n()
  const { can } = useSession()
  const pathname = usePathname()
  // A section that the role of the user does not include is not in the menu.
  const groups = navigation
    .map((group) => ({ ...group, sections: group.sections.filter((section) => !section.permission || can(section.permission)) }))
    .filter((group) => group.sections.length > 0)
  return (
    <nav aria-label={t('nav.label')} className="flex flex-col gap-6">
      {groups.map((group) => (
        <div key={group.label}>
          <p className="px-3 pb-1.5 text-xs font-medium text-faint">{t(group.label)}</p>
          <ul className="flex flex-col gap-0.5">
            {group.sections.map(({ path, label, icon: Icon }) => {
              const current = isWithin(path, pathname)
              return (
                <li key={path}>
                  <Link
                    to={path}
                    onClick={onNavigate}
                    aria-current={current ? 'page' : undefined}
                    className={cx(
                      'flex h-9 items-center gap-3 rounded-lg px-3 text-sm transition-colors',
                      current ? 'bg-accent-soft font-medium text-accent' : 'text-muted hover:bg-raised hover:text-ink',
                    )}
                  >
                    <Icon className="size-[18px] shrink-0" />
                    {t(label)}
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
