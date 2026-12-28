import { useState, type FormEvent, type ReactNode } from 'react'
import { call } from '../api/client.ts'
import type { Session } from '../api/schema.ts'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { useRememberPreference } from '../components/layout/Preferences.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { localeNames, locales, type Locale } from '../i18n/messages.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { RoleBadges } from '../servers/Access.tsx'
import { useSession } from '../session/SessionProvider.tsx'
import { useTheme } from '../theme/ThemeProvider.tsx'
import { themeChoices } from '../theme/theme.ts'

function Section({ title, help, children }: { title: string; help?: string; children: ReactNode }) {
  return (
    <Card className="p-5">
      <h2 className="text-[15px] font-semibold tracking-tight text-ink">{title}</h2>
      {help && <p className="mt-1 text-[13px] text-muted">{help}</p>}
      <div className="mt-4 flex flex-col gap-4">{children}</div>
    </Card>
  )
}

function Profile({ session }: { session: Session }) {
  const i18n = useI18n()
  const { t } = i18n
  const { update } = useSession()
  const toast = useToast()
  const [displayName, setDisplayName] = useState(session.user.displayName)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      update(await call('accountUpdate', { body: { displayName } }))
      toast.success(t('settings.profileSaved'))
    } catch (error) {
      setErrors(formErrors(error, ['displayName'], i18n))
    }
    setBusy(false)
  }

  return (
    <Section title={t('settings.profile')}>
      <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-2 text-sm">
        <dt className="text-muted">{t('settings.username')}</dt>
        <dd className="font-mono text-[13px] text-ink">{session.user.username}</dd>
        <dt className="text-muted">{t('settings.role')}</dt>
        <dd className="flex flex-wrap gap-1.5">
          <RoleBadges user={session.user} tone="info" />
        </dd>
      </dl>
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        <FormError message={errors.form} />
        <TextField
          label={t('settings.displayName')}
          name="displayName"
          value={displayName}
          onChange={(event) => setDisplayName(event.target.value)}
          error={errors.fields.displayName}
          help={t('settings.displayNameHelp')}
          autoComplete="name"
          optional
        />
        <div>
          <Button type="submit" variant="primary" disabled={busy || displayName === session.user.displayName}>
            {busy ? t('common.saving') : t('common.save')}
          </Button>
        </div>
      </form>
    </Section>
  )
}

function Appearance({ session }: { session: Session }) {
  const { t, setLocale, followBrowser } = useI18n()
  const { choice, setChoice } = useTheme()
  const remember = useRememberPreference()

  const chooseLocale = (value: Locale | '') => {
    if (value === '') {
      followBrowser()
    } else {
      setLocale(value)
    }
    remember({ locale: value })
  }

  return (
    <Section title={t('settings.appearance')} help={t('settings.appearanceHelp')}>
      <SelectField
        label={t('language.label')}
        value={session.locale}
        onChange={chooseLocale}
        options={[{ value: '' as const, label: t('language.browser') }, ...locales.map((value) => ({ value, label: localeNames[value] }))]}
      />
      <SelectField
        label={t('theme.label')}
        value={choice}
        onChange={(value) => {
          setChoice(value)
          remember({ theme: value })
        }}
        options={themeChoices.map((value) => ({ value, label: t(`theme.${value}`) }))}
      />
    </Section>
  )
}

function Password({ session }: { session: Session }) {
  const { start } = useSession()
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const [currentPassword, setCurrentPassword] = useState('')
  const [newPassword, setNewPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (newPassword !== confirm) {
      setErrors({ form: undefined, fields: { confirm: t('settings.mismatch') } })
      return
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      // It ends every session of the user, and starts a new one here.
      start(await call('accountChangePassword', { body: { currentPassword, newPassword } }))
      setCurrentPassword('')
      setNewPassword('')
      setConfirm('')
      toast.success(t('settings.passwordChanged'))
    } catch (error) {
      setErrors(formErrors(error, ['currentPassword', 'newPassword'], i18n))
    }
    setBusy(false)
  }

  return (
    <Section title={t('settings.password')}>
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        {/* It tells the password manager of the browser whose password this is. */}
        <input type="text" name="username" value={session.user.username} autoComplete="username" readOnly hidden />
        <FormError message={errors.form} />
        <PasswordField
          label={t('settings.currentPassword')}
          name="currentPassword"
          value={currentPassword}
          onChange={(event) => setCurrentPassword(event.target.value)}
          error={errors.fields.currentPassword}
          autoComplete="current-password"
        />
        <PasswordField
          label={t('settings.newPassword')}
          name="newPassword"
          value={newPassword}
          onChange={(event) => setNewPassword(event.target.value)}
          error={errors.fields.newPassword}
          help={t('settings.newPasswordHelp')}
          autoComplete="new-password"
        />
        <PasswordField
          label={t('settings.confirmPassword')}
          name="confirm"
          value={confirm}
          onChange={(event) => setConfirm(event.target.value)}
          error={errors.fields.confirm}
          autoComplete="new-password"
        />
        <div>
          <Button type="submit" variant="primary" disabled={busy}>
            {busy ? t('common.saving') : t('settings.changePassword')}
          </Button>
        </div>
      </form>
    </Section>
  )
}

/** The account of the user: its name, how the panel looks, and its password. */
export function SettingsPage() {
  const { t } = useI18n()
  const { session } = useSession()
  usePageTitle(t('settings.title'))
  if (!session) {
    return null
  }
  return (
    <>
      <PageHeader title={t('settings.title')} subtitle={t('settings.subtitle')} />
      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
        <div className="flex flex-col gap-4">
          <Profile session={session} />
          <Appearance session={session} />
        </div>
        <Password session={session} />
      </div>
    </>
  )
}
