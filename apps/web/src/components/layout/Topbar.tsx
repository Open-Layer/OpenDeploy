import { useEffect, useRef } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { navigate, usePathname } from '../../router/router.tsx'
import { useSession } from '../../session/SessionProvider.tsx'
import { ChevronDownIcon, CloseIcon, LogoutIcon, MenuIcon, SettingsIcon } from '../icons.tsx'
import { Avatar } from '../ui/Avatar.tsx'
import { IconButton } from '../ui/Button.tsx'
import { ActionMenu } from '../ui/Menu.tsx'
import { Preferences } from './Preferences.tsx'
import { Brand, SectionMenu, Version } from './Sidebar.tsx'

/**
 * The menu of the sections on a narrow screen: a drawer that covers the page.
 * It is a dialog of the browser, which keeps the focus inside and closes
 * with Escape.
 */
function Drawer() {
  const { t } = useI18n()
  const pathname = usePathname()
  const dialog = useRef<HTMLDialogElement>(null)

  // Going to another page closes the drawer.
  useEffect(() => {
    dialog.current?.close()
  }, [pathname])

  return (
    <>
      <IconButton label={t('nav.open')} className="lg:hidden" onClick={() => dialog.current?.showModal()}>
        <MenuIcon />
      </IconButton>
      <dialog
        ref={dialog}
        aria-label={t('nav.label')}
        onClick={(event) => {
          // A click on the dialog itself is a click on what is behind it.
          if (event.target === dialog.current) {
            dialog.current.close()
          }
        }}
        className="fixed inset-y-0 left-0 m-0 h-dvh max-h-none w-72 max-w-[85vw] border-r border-line bg-surface p-0 text-ink backdrop:bg-overlay"
      >
        <div className="flex h-full flex-col gap-6 overflow-y-auto px-3 py-4">
          <div className="flex items-center justify-between pl-2">
            <div className="flex min-w-0 items-center gap-3">
              <Brand />
              <Version />
            </div>
            <IconButton label={t('nav.close')} onClick={() => dialog.current?.close()}>
              <CloseIcon />
            </IconButton>
          </div>
          <SectionMenu onNavigate={() => dialog.current?.close()} />
        </div>
      </dialog>
    </>
  )
}

/** Who is logged in, with the way to its settings and out of the panel. */
function AccountMenu() {
  const { t } = useI18n()
  const { session, logout } = useSession()
  if (!session) {
    return null
  }
  const { user } = session
  const name = user.displayName || user.email
  return (
    <ActionMenu
      label={t('session.menu', { name })}
      className="flex h-9 cursor-pointer items-center gap-2 rounded-lg pr-1.5 pl-1 text-sm text-ink transition-colors hover:bg-raised"
      actions={[
        { label: t('session.settings'), icon: <SettingsIcon className="size-4" />, onSelect: () => navigate('/settings') },
        { label: t('session.logout'), icon: <LogoutIcon className="size-4" />, onSelect: () => void logout() },
      ]}
    >
      <Avatar displayName={user.displayName} email={user.email} className="size-7 text-xs" />
      <span className="hidden max-w-40 truncate font-medium sm:block">{name}</span>
      <ChevronDownIcon className="size-4 text-faint" />
    </ActionMenu>
  )
}

/** The bar above the page. On a narrow screen it also opens the menu. */
export function Topbar() {
  return (
    <header className="sticky top-0 z-10 flex h-14 items-center gap-2 border-b border-line bg-surface/90 px-3 backdrop-blur sm:px-5 lg:px-8">
      <Drawer />
      <div className="lg:hidden">
        <Brand inBar />
      </div>
      <div className="flex-1" />
      <Preferences />
      <span aria-hidden="true" className="mx-1 h-5 w-px bg-line" />
      <AccountMenu />
    </header>
  )
}
