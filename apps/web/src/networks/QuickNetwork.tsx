import { useState } from 'react'
import { PlusIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { Cell } from '../components/ui/Rows.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** Creates a network with only its name, inside of another form. */
export function QuickNetwork({ onDone }: { onDone: (name: string) => void }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const [name, setName] = useState<string>()
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  if (name === undefined) {
    return (
      <Button size="sm" className="self-start" onClick={() => setName('')}>
        <PlusIcon className="size-4" />
        {t('networks.quick.open')}
      </Button>
    )
  }
  const create = async () => {
    setBusy(true)
    setErrors(noErrors)
    try {
      const network = await call('networksCreate', { body: { name: name.trim() } })
      setName(undefined)
      onDone(network.name)
    } catch (error) {
      setErrors(formErrors(error, ['name'], i18n))
    }
    setBusy(false)
  }
  return (
    <div
      role="group"
      aria-label={t('networks.createTitle')}
      className="flex flex-col gap-3 rounded-lg border border-line p-3"
      onKeyDown={(event) => {
        // The form around this one is not ready to be sent.
        if (event.key === 'Enter' && event.target instanceof HTMLInputElement) {
          event.preventDefault()
          void create()
        }
      }}
    >
      <FormError message={errors.form} detail={errors.detail} />
      <div className="flex flex-wrap items-start gap-2">
        <Cell className="flex-1 basis-52" label={t('networks.quick.name')} value={name} onChange={setName} error={errors.fields.name} autoFocus />
        <div className="mt-5 flex gap-2">
          <Button onClick={() => setName(undefined)}>{t('common.cancel')}</Button>
          <Button variant="primary" disabled={busy || name.trim() === ''} onClick={() => void create()}>
            {t(busy ? 'common.saving' : 'networks.quick.submit')}
          </Button>
        </div>
      </div>
    </div>
  )
}
