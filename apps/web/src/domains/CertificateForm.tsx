import { useState, type FormEvent } from 'react'
import type { Certificate } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError, TextAreaField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'

const fields = ['chain', 'key'] as const

interface FormProps {
  /** The certificate to replace. Without it, the form adds one. */
  certificate?: Certificate
  onClose: () => void
  onDone: () => void
}

/** Brings a certificate that somebody else signed. */
export function CertificateForm({ certificate, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const toast = useToast()
  const [chain, setChain] = useState('')
  const [key, setKey] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const save = async (event: FormEvent) => {
    event.preventDefault()
    // The server answers that an empty one is too short.
    const missing = Object.fromEntries(Object.entries({ chain, key }).flatMap(([name, text]) => (text.trim() === '' ? [[name, i18n.fieldProblem(name, 'required')]] : [])))
    if (Object.keys(missing).length > 0) {
      setErrors({ form: undefined, fields: missing })
      return
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      await (certificate ? call('certificatesUpdate', { path: { id: certificate.id }, body: { chain, key } }) : call('certificatesCreate', { body: { chain, key } }))
      toast.success(t(certificate ? 'domains.certificates.replaced' : 'domains.certificates.added'))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, fields, i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <TextAreaField
          label={t('domains.certificates.chain')}
          name="chain"
          value={chain}
          onChange={(event) => setChain(event.target.value)}
          error={errors.fields.chain}
          help={t('domains.certificates.chainHelp')}
          placeholder="-----BEGIN CERTIFICATE-----"
          data-autofocus
        />
        <TextAreaField
          label={t('domains.certificates.key')}
          name="key"
          value={key}
          onChange={(event) => setKey(event.target.value)}
          error={errors.fields.key}
          help={t('domains.certificates.keyHelp')}
          placeholder="-----BEGIN PRIVATE KEY-----"
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'common.saving' : certificate ? 'domains.certificates.replace' : 'domains.certificates.addSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
