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
  const [email, setEmail] = useState('')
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
      start(await call('setupCreate', { body: { email, displayName, password } }))
    } catch (error) {
      setErrors(formErrors(error, ['email', 'displayName', 'password'], i18n))
      setBusy(false)
    }
  }

  return (
    <AuthLayout title={t('setup.title')} subtitle={t('setup.subtitle')}>
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        <FormError message={errors.form} />
        <TextField
          label={t('setup.displayName')}
          name="displayName"
          value={displayName}
          onChange={(event) => setDisplayName(event.target.value)}
          error={errors.fields.displayName}
          help={t('setup.displayNameHelp')}
          autoComplete="name"
          optional
          autoFocus
        />
        <TextField
          label={t('setup.email')}
          name="email"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={errors.fields.email}
          autoComplete="username"
          inputMode="email"
          autoCapitalize="none"
          spellCheck={false}
          placeholder="ana@example.com"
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
        <Button type="submit" variant="primary" disabled={busy} className="h-10">
          {busy ? t('setup.submitting') : t('setup.submit')}
        </Button>
      </form>
    </AuthLayout>
  )
}
