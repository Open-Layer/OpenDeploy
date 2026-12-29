import { useState, type FormEvent } from 'react'
import { SecondFactorSection } from '../access/SecondFactor.tsx'
import { TokensSection } from '../access/Tokens.tsx'
import { call } from '../api/client.ts'
import type { Session } from '../api/schema.ts'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { useRememberPreference } from '../components/layout/Preferences.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Section } from '../components/ui/Card.tsx'
import { FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { localeNames, locales, type Locale } from '../i18n/messages.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { PanelSection } from '../panel/PanelSection.tsx'
import { RoleBadges } from '../servers/Access.tsx'
import { useSession } from '../session/SessionProvider.tsx'
import { useTheme } from '../theme/ThemeProvider.tsx'
import { themeChoices } from '../theme/theme.ts'

function Profile({ session }: { session: Session }) {
  const i18n = useI18n()
  const { t } = i18n
  const { update } = useSession()
  const toast = useToast()
  const [displayName, setDisplayName] = useState(session.user.displayName)
  const [changing, setChanging] = useState(false)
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
      {!session.user.email.includes('@') && <p className="rounded-lg bg-warn-soft px-4 py-3 text-[13px] text-warn">{t('settings.noEmail')}</p>}
      <dl className="grid grid-cols-[auto_1fr] items-center gap-x-6 gap-y-2 text-sm">
        <dt className="text-muted">{t('settings.email')}</dt>
        <dd className="flex min-w-0 flex-wrap items-center gap-2">
          <span className="min-w-0 font-mono text-[13px] break-all text-ink">{session.user.email}</span>
          <Button size="sm" onClick={() => setChanging(true)}>
            {t('settings.changeEmail')}
          </Button>
        </dd>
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
      <Modal ofPanel open={changing} onClose={() => setChanging(false)} title={t('settings.emailTitle')}>
        <EmailForm session={session} onClose={() => setChanging(false)} />
      </Modal>
    </Section>
  )
}

/** Changes the address that the user logs in with. */
function EmailForm({ session, onClose }: { session: Session; onClose: () => void }) {
  const i18n = useI18n()
  const { t } = i18n
  const { update } = useSession()
  const toast = useToast()
  const [email, setEmail] = useState(session.user.email.includes('@') ? session.user.email : '')
  const [currentPassword, setCurrentPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      const user = await call('accountChangeEmail', { body: { email, currentPassword } })
      update({ ...session, user })
      toast.success(t('settings.emailChanged', { email: user.email }))
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['email', 'currentPassword'], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} />
        <TextField
          label={t('settings.newEmail')}
          name="email"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={errors.fields.email}
          help={t('settings.newEmailHelp')}
          placeholder="ana@example.com"
          autoComplete="email"
          inputMode="email"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
        <PasswordField
          label={t('settings.currentPassword')}
          name="currentPassword"
          value={currentPassword}
          onChange={(event) => setCurrentPassword(event.target.value)}
          error={errors.fields.currentPassword}
          autoComplete="current-password"
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('common.saving') : t('settings.emailSubmit')}
        </Button>
      </ModalFooter>
    </form>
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
        <input type="text" name="username" value={session.user.email} autoComplete="username" readOnly hidden />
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

/** The account of the user: its name, how the panel looks, and how it enters. */
export function SettingsPage() {
  const { t } = useI18n()
  const { session, can } = useSession()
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
          {can('settings.manage') && <PanelSection />}
        </div>
        <div className="flex flex-col gap-4">
          <Password session={session} />
          <SecondFactorSection session={session} />
        </div>
        <div className="lg:col-span-2">
          <TokensSection />
        </div>
      </div>
    </>
  )
}
