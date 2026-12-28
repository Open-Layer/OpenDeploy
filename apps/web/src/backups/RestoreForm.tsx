import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { BackupRestore, BackupRun } from '../api/schema.ts'
import { AlertIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { formatDateTime } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'

interface FormProps {
  run: BackupRun
  onClose: () => void
  onDone: () => void
}

/** Brings a copy back. */
export function RestoreForm(props: FormProps) {
  const { call } = useServer()
  const { data, error, reload } = useQuery(
    useCallback(async () => {
      const [volumes, stacks] = await Promise.all([call('volumesList'), call('stacksList')])
      return { volumes: volumes.map((volume) => volume.name), stacks: stacks.map((stack) => stack.name) }
    }, [call]),
  )
  if (!data) {
    return <ModalBody>{error ? <LoadError error={error} onRetry={reload} /> : <CardSkeleton />}</ModalBody>
  }
  return <Fields {...props} {...data} />
}

function Fields({ run, volumes, stacks, onClose, onDone }: FormProps & { volumes: readonly string[]; stacks: readonly string[] }) {
  const i18n = useI18n()
  const { t, locale } = i18n
  const { call, can } = useServer()
  const toast = useToast()
  const access = can('host.access')
  const allowed = run.volumes.filter((volume) => access || !volume.protected)
  const missing = run.stacks.filter((name) => !stacks.includes(name))
  const [chosen, setChosen] = useState<string[]>(allowed.map((volume) => volume.name))
  const [apart, setApart] = useState(false)
  const [suffix, setSuffix] = useState('-restored')
  const [stack, setStack] = useState(missing.length === 1 && run.kind === 'stack' ? (missing[0] ?? '') : '')
  const [trusted, setTrusted] = useState(false)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  // Whoever writes in the place could have changed the file of the stack.
  const asks = run.origin === 'search' && stack !== '' && access
  const replaced = apart ? [] : chosen.filter((name) => volumes.includes(name))

  const restore = async (event: FormEvent) => {
    event.preventDefault()
    const body: BackupRestore = {
      volumes: chosen.map((volume) => ({ volume, ...(apart && { as: volume + suffix.trim() }) })),
      ...(stack !== '' && { stack }),
      ...(asks && trusted && { allowHostAccess: true }),
    }
    setBusy(true)
    setErrors(noErrors)
    try {
      await call('backupRunsRestore', { path: { id: run.id }, body })
      toast.success(t('backups.restore.started'))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, [], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void restore(event)} noValidate>
      <ModalBody>
        <p className="text-sm text-muted">{t('backups.restore.from', { place: run.placeName, when: formatDateTime(locale, run.createdAt) })}</p>
        <FormError message={errors.form} detail={errors.detail} />
        {run.volumes.length > 0 && (
          <fieldset className="flex flex-col gap-1.5">
            <legend className="mb-1.5 text-[13px] font-medium text-ink">{t('backups.restore.volumes')}</legend>
            <ul className="max-h-56 divide-y divide-line overflow-y-auto rounded-lg border border-line-strong">
              {run.volumes.map(({ name, protected: closed }) => (
                <li key={name}>
                  <label className="flex cursor-pointer items-center gap-3 px-3 py-2 text-sm text-ink hover:bg-raised">
                    <input
                      type="checkbox"
                      checked={chosen.includes(name)}
                      disabled={closed && !access}
                      onChange={(event) => setChosen(event.target.checked ? [...chosen, name] : chosen.filter((other) => other !== name))}
                      className="size-4 shrink-0 cursor-pointer accent-accent"
                    />
                    <span className="min-w-0 flex-1 break-all">{name}</span>
                    {closed && !access && <span className="shrink-0 text-xs text-muted">{t('backups.restore.administrator')}</span>}
                  </label>
                </li>
              ))}
            </ul>
          </fieldset>
        )}
        {chosen.length > 0 && <CheckField label={t('backups.restore.apart')} help={t('backups.restore.apartHelp')} checked={apart} onChange={(event) => setApart(event.target.checked)} />}
        {chosen.length > 0 && apart && (
          <TextField
            label={t('backups.restore.suffix')}
            name="suffix"
            value={suffix}
            onChange={(event) => setSuffix(event.target.value)}
            help={t('backups.restore.suffixHelp', { name: (chosen[0] ?? '') + suffix.trim() })}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
          />
        )}
        {missing.length > 0 && (
          <SelectField
            label={t('backups.restore.stack')}
            value={stack}
            onChange={setStack}
            options={[{ value: '', label: t('backups.restore.noStack') }, ...missing.map((value) => ({ value, label: value }))]}
            help={t('backups.restore.stackHelp')}
          />
        )}
        {asks && <CheckField label={t('backups.restore.trust')} help={t('backups.restore.trustHelp')} checked={trusted} onChange={(event) => setTrusted(event.target.checked)} />}
        {run.fromGit.some((name) => !stacks.includes(name)) && <p className="text-[13px] text-muted">{t('backups.restore.fromGit', { names: run.fromGit.filter((name) => !stacks.includes(name)).join(', ') })}</p>}
        {replaced.length > 0 && (
          <p className="flex items-start gap-2 rounded-lg bg-warn-soft px-3 py-2.5 text-[13px] text-warn">
            <AlertIcon className="mt-px size-4 shrink-0" />
            <span className="min-w-0">{t('backups.restore.replaces', { names: replaced.join(', ') })}</span>
          </p>
        )}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant={replaced.length > 0 ? 'danger' : 'primary'} disabled={busy || (chosen.length === 0 && stack === '')}>
          {t(busy ? 'backups.restore.starting' : 'backups.restore.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
