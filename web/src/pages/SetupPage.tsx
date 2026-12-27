import { useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { AuthLayout } from '../components/layout/AuthLayout.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError, PasswordField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useSession } from '../session/SessionProvider.tsx'

/** Creates the first administrator of a panel that has no users. */
export function SetupPage() {
  const i18n = useI18n()
  const { t } = i18n
  const { start } = useSession()
  const [token, setToken] = useState('')
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [confirm, setConfirm] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    if (password !== confirm) {
      setErrors({ form: undefined, fields: { confirm: t('setup.mismatch') } })
      return
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      start(await call('setupCreate', { body: { token, username, displayName, password } }))
    } catch (error) {
      setErrors(formErrors(error, ['token', 'username', 'displayName', 'password'], i18n))
      setBusy(false)
    }
  }

  return (
    <AuthLayout title={t('setup.title')} subtitle={t('setup.subtitle')}>
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        <FormError message={errors.form} />
        <TextField
          label={t('setup.token')}
          name="token"
          value={token}
          onChange={(event) => setToken(event.target.value)}
          error={errors.fields.token}
          help={
            <>
              {t('setup.tokenHelp')}
              <code className="mt-1.5 block rounded-md bg-raised px-2 py-1.5 font-mono text-xs break-all text-ink">
                {t('setup.tokenCommand')}
              </code>
            </>
          }
          placeholder="XXXXX-XXXXX-XXXXX-XXXXX"
          autoComplete="off"
          autoCapitalize="characters"
          spellCheck={false}
          className="font-mono"
          autoFocus
        />
        <TextField
          label={t('setup.username')}
          name="username"
          value={username}
          onChange={(event) => setUsername(event.target.value)}
          error={errors.fields.username}
          help={t('setup.usernameHelp')}
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
        />
        <TextField
          label={t('setup.displayName')}
          name="displayName"
          value={displayName}
          onChange={(event) => setDisplayName(event.target.value)}
          error={errors.fields.displayName}
          help={t('setup.displayNameHelp')}
          autoComplete="name"
          optional
        />
        <PasswordField
          label={t('setup.password')}
          name="password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={errors.fields.password}
          help={t('setup.passwordHelp')}
          autoComplete="new-password"
        />
        <PasswordField
          label={t('setup.confirm')}
          name="confirm"
          value={confirm}
          onChange={(event) => setConfirm(event.target.value)}
          error={errors.fields.confirm}
          autoComplete="new-password"
        />
        <p className="rounded-lg bg-warn-soft px-3 py-2.5 text-[13px] text-warn">{t('setup.warning')}</p>
        <Button type="submit" variant="primary" disabled={busy} className="h-10">
          {busy ? t('setup.submitting') : t('setup.submit')}
        </Button>
      </form>
    </AuthLayout>
  )
}
