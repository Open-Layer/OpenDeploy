import { useState, type FormEvent } from 'react'
import { ApiError } from '../api/client.ts'
import type { Proxy } from '../api/schema.ts'
import { everybody } from '../catalog/install.ts'
import { Reach } from '../catalog/Reach.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError, TextAreaField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'

const fields = ['address', 'httpPort', 'httpsPort', 'authority', 'authorityRoot'] as const

/** The agreement that a server accepts when it asks for a certificate. */
const agreement = 'https://letsencrypt.org/repository/'

/** Turns the proxy of the server on, or changes how it is. */
export function ProxyForm({ proxy, onClose, onDone }: { proxy: Proxy; onClose: () => void; onDone: () => void }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const toast = useToast()
  const [address, setAddress] = useState(proxy.address || everybody)
  const [httpPort, setHttpPort] = useState(String(proxy.httpPort || 80))
  const [httpsPort, setHttpsPort] = useState(String(proxy.httpsPort || 443))
  const [authority, setAuthority] = useState(proxy.authority)
  const [root, setRoot] = useState(proxy.authorityRoot)
  const [open, setOpen] = useState(proxy.on)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const save = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      await call('proxySet', {
        body: { address: address.trim(), httpPort: Number(httpPort), httpsPort: Number(httpsPort), authority: authority.trim(), authorityRoot: authority.trim() === '' ? '' : root.trim() },
      })
      toast.success(t(proxy.on ? 'domains.proxy.saved' : 'domains.proxy.turnedOn'))
      onDone()
      onClose()
    } catch (error) {
      const found = formErrors(error, fields, i18n)
      setErrors(found)
      // What is wrong has to be on the screen.
      const ports = error instanceof ApiError && error.code.startsWith('proxy.port_')
      setOpen((shown) => shown || ports || Object.keys(found.fields).length > 0)
      setBusy(false)
    }
  }

  const port = (label: string, name: 'httpPort' | 'httpsPort', value: string, set: (value: string) => void) => (
    <TextField label={label} name={name} type="number" min={1} max={65535} inputMode="numeric" value={value} onChange={(event) => set(event.target.value)} error={errors.fields[name]} />
  )

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {!proxy.on && (
          <div className="flex flex-col gap-2 text-sm text-muted">
            <p>{t('domains.proxy.intro')}</p>
            <p>
              {t('domains.proxy.agreement')}{' '}
              <a href={agreement} target="_blank" rel="noreferrer" className="rounded font-medium text-accent hover:underline">
                {t('domains.proxy.readAgreement')}
              </a>
            </p>
          </div>
        )}
        <details open={open} onToggle={(event) => setOpen(event.currentTarget.open)}>
          <summary className="cursor-pointer rounded text-[13px] font-medium text-ink">{t('domains.proxy.advanced')}</summary>
          <div className="mt-4 flex flex-col gap-4">
            <Reach label={t('domains.proxy.reach')} help="" value={address} onChange={setAddress} error={errors.fields.address && i18n.fieldProblem('hostIp', 'invalid_format')} />
            <div className="flex flex-col gap-1.5">
              <div className="grid grid-cols-2 gap-4">
                {port(t('domains.proxy.httpPort'), 'httpPort', httpPort, setHttpPort)}
                {port(t('domains.proxy.httpsPort'), 'httpsPort', httpsPort, setHttpsPort)}
              </div>
              <p className="text-[13px] text-muted">{t('domains.proxy.portsHelp')}</p>
            </div>
            <TextField
              label={t('domains.proxy.authority')}
              name="authority"
              value={authority}
              onChange={(event) => setAuthority(event.target.value)}
              error={errors.fields.authority}
              help={t('domains.proxy.authorityHelp')}
              placeholder="https://acme.example.com/directory"
              inputMode="url"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
              optional
            />
            {authority.trim() !== '' && (
              <TextAreaField label={t('domains.proxy.root')} name="authorityRoot" value={root} onChange={(event) => setRoot(event.target.value)} error={errors.fields.authorityRoot} help={t('domains.proxy.rootHelp')} optional />
            )}
          </div>
        </details>
      </ModalBody>
      <ModalFooter>
        {busy && (
          <p role="status" className="text-[13px] text-muted sm:mr-auto">
            {t('domains.proxy.working')}
          </p>
        )}
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {proxy.on ? t(busy ? 'common.saving' : 'common.save') : t(busy ? 'domains.proxy.turningOn' : 'domains.proxy.turnOn')}
        </Button>
      </ModalFooter>
    </form>
  )
}
