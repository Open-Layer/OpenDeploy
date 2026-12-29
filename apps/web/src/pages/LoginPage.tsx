import { useState, type FormEvent } from 'react'
import { CodeField } from '../access/CodeField.tsx'
import { ApiError, call } from '../api/client.ts'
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
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  // The panel asks for a code only when the password is correct.
  const [asksCode, setAsksCode] = useState(false)
  const [code, setCode] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      start(await call('authLogin', { body: { email, password, ...(asksCode ? { code } : {}) } }))
    } catch (error) {
      setBusy(false)
      const problem = error instanceof ApiError ? error.code : ''
      if (problem === 'auth.code_required') {
        setAsksCode(true)
        // Without a code, the second answer of the panel is the same as the first one.
        setErrors(asksCode ? { form: undefined, fields: { code: i18n.fieldProblem('code', 'required') } } : noErrors)
        return
      }
      if (problem === 'auth.code_wrong') {
        setErrors({ form: undefined, fields: { code: i18n.problem(problem) } })
        return
      }
      if (problem === 'auth.invalid_credentials') {
        back()
      }
      setErrors(formErrors(error, ['email', 'password'], i18n))
    }
  }
  const back = () => {
    setAsksCode(false)
    setCode('')
    setErrors(noErrors)
  }

  if (asksCode) {
    return (
      <AuthLayout title={t('login.codeTitle')} subtitle={t('login.codeSubtitle')}>
        <form key="code" onSubmit={submit} noValidate className="flex flex-col gap-4">
          <FormError message={errors.form} />
          <CodeField label={t('login.code')} help={t('login.codeHelp')} value={code} onChange={setCode} error={errors.fields.code} autoFocus />
          <Button type="submit" variant="primary" disabled={busy} className="mt-1 h-10">
            {busy ? t('login.submitting') : t('login.submit')}
          </Button>
          <Button variant="ghost" onClick={back} className="h-10">
            {t('login.back')}
          </Button>
        </form>
      </AuthLayout>
    )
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
          label={t('login.email')}
          name="email"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={errors.fields.email}
          autoComplete="username"
          inputMode="email"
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
