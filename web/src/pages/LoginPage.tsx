import { useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { AuthLayout } from '../components/layout/AuthLayout.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError, PasswordField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useSession } from '../session/SessionProvider.tsx'

export function LoginPage() {
  const i18n = useI18n()
  const { t } = i18n
  const { start, expired } = useSession()
  const [username, setUsername] = useState('')
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      start(await call('authLogin', { body: { username, password } }))
    } catch (error) {
      setErrors(formErrors(error, ['username', 'password'], i18n))
      setBusy(false)
    }
  }

  return (
    <AuthLayout title={t('login.title')} subtitle={t('login.subtitle')}>
      <form onSubmit={submit} noValidate className="flex flex-col gap-4">
        {expired && !errors.form && (
          <p role="status" className="rounded-lg bg-info-soft px-3 py-2.5 text-[13px] text-info">
            {t('login.expired')}
          </p>
        )}
        <FormError message={errors.form} />
        <TextField
          label={t('login.username')}
          name="username"
          value={username}
          onChange={(event) => setUsername(event.target.value)}
          error={errors.fields.username}
          autoComplete="username"
          autoCapitalize="none"
          spellCheck={false}
          autoFocus
        />
        <PasswordField
          label={t('login.password')}
          name="password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={errors.fields.password}
          autoComplete="current-password"
        />
        <Button type="submit" variant="primary" disabled={busy} className="mt-1 h-10">
          {busy ? t('login.submitting') : t('login.submit')}
        </Button>
      </form>
    </AuthLayout>
  )
}
