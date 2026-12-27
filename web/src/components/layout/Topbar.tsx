import { useEffect, useRef } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { localeNames, locales } from '../../i18n/messages.ts'
import { usePathname } from '../../router/router.tsx'
import { useTheme } from '../../theme/ThemeProvider.tsx'
import { themeChoices, type ThemeChoice } from '../../theme/theme.ts'
import { CloseIcon, GlobeIcon, MenuIcon, MonitorIcon, MoonIcon, SunIcon } from '../icons.tsx'
import { IconButton } from '../ui/Button.tsx'
import { ChoiceMenu } from '../ui/Menu.tsx'
import { Brand, SectionMenu } from './Sidebar.tsx'

const themeIcons: Record<ThemeChoice, typeof SunIcon> = { light: SunIcon, dark: MoonIcon, system: MonitorIcon }

/** The choices of this browser: the language and the theme. */
function Preferences() {
  const { t, locale, setLocale } = useI18n()
  const { choice, theme, setChoice } = useTheme()
  const CurrentTheme = theme === 'dark' ? MoonIcon : SunIcon
  return (
    <div className="flex items-center gap-1">
      <ChoiceMenu
        label={t('language.label')}
        icon={<GlobeIcon />}
        value={locale}
        onChange={setLocale}
        options={locales.map((value) => ({ value, label: localeNames[value] }))}
      />
      <ChoiceMenu
        label={t('theme.label')}
        icon={<CurrentTheme />}
        value={choice}
        onChange={setChoice}
        options={themeChoices.map((value) => {
          const Icon = themeIcons[value]
          return { value, label: t(`theme.${value}`), icon: <Icon className="size-4" /> }
        })}
      />
    </div>
  )
}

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
            <Brand />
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

/** The bar above the page. On a narrow screen it also opens the menu. */
export function Topbar() {
  return (
    <header className="sticky top-0 z-10 flex h-14 items-center gap-2 border-b border-line bg-surface/90 px-3 backdrop-blur sm:px-5 lg:px-8">
      <Drawer />
      <div className="lg:hidden">
        <Brand />
      </div>
      <div className="flex-1" />
      <Preferences />
    </header>
  )
}
