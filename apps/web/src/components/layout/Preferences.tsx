import { call } from '../../api/client.ts'
import type { AccountUpdate } from '../../api/schema.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { localeNames, locales } from '../../i18n/messages.ts'
import { useSession } from '../../session/SessionProvider.tsx'
import { useTheme } from '../../theme/ThemeProvider.tsx'
import { themeChoices, type ThemeChoice } from '../../theme/theme.ts'
import { GlobeIcon, MonitorIcon, MoonIcon, SunIcon } from '../icons.tsx'
import { ChoiceMenu } from '../ui/Menu.tsx'
import { useToast } from '../ui/Toast.tsx'

export const themeIcons: Record<ThemeChoice, typeof SunIcon> = { light: SunIcon, dark: MoonIcon, system: MonitorIcon }

/**
 * Returns a function that stores a preference in the account of the user,
 * so it follows the user to other browsers. Without a session, the
 * preference only stays in this browser.
 */
export function useRememberPreference(): (change: AccountUpdate) => void {
  const { phase, update } = useSession()
  const toast = useToast()
  return (change) => {
    if (phase === 'signedIn') {
      call('accountUpdate', { body: change }).then(update, toast.failure)
    }
  }
}

/** The language and the theme, as two small menus. */
export function Preferences() {
  const { t, locale, setLocale } = useI18n()
  const { choice, theme, setChoice } = useTheme()
  const remember = useRememberPreference()
  const CurrentTheme = theme === 'dark' ? MoonIcon : SunIcon
  return (
    <div className="flex items-center gap-1">
      <ChoiceMenu
        label={t('language.label')}
        icon={<GlobeIcon />}
        value={locale}
        onChange={(value) => {
          setLocale(value)
          remember({ locale: value })
        }}
        options={locales.map((value) => ({ value, label: localeNames[value] }))}
      />
      <ChoiceMenu
        label={t('theme.label')}
        icon={<CurrentTheme />}
        value={choice}
        onChange={(value) => {
          setChoice(value)
          remember({ theme: value })
        }}
        options={themeChoices.map((value) => {
          const Icon = themeIcons[value]
          return { value, label: t(`theme.${value}`), icon: <Icon className="size-4" /> }
        })}
      />
    </div>
  )
}
