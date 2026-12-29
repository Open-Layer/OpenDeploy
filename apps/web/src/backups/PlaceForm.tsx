import { useCallback, useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { BackupPlace, BackupPlaceFields, BackupPlaceFound } from '../api/schema.ts'
import { CheckIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Code } from '../components/ui/Facts.tsx'
import { CheckField, FormError, PasswordField, SelectField, TextAreaField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { Line } from '../servers/Trouble.tsx'

type Kind = BackupPlace['kind']

const kinds: readonly Kind[] = ['ssh', 'rsync', 'folder', 's3']
const fields = ['name', 'address', 'port', 'username', 'area', 'region', 'path', 'secret', 'key', 'flags'] as const

interface FormProps {
  /** The place to change. Without it, the form adds one. */
  place?: BackupPlace
  onClose: () => void
  onDone: () => void
}

/** The line that the other server needs. A new place has a key of its own. */
function NewKey({ line, failed }: { line: string | undefined; failed: string | undefined }) {
  const { t, problem } = useI18n()
  return (
    <div role="group" aria-label={t('backups.places.key')} className="flex flex-col gap-1.5">
      <p className="text-[13px] font-medium text-ink">{t('backups.places.key')}</p>
      {line !== undefined ? (
        <Line text={line} label={t('servers.key.copy')} />
      ) : failed ? (
        <p className="text-[13px] text-danger">{problem(failed)}</p>
      ) : (
        <div aria-hidden="true" className="h-14 animate-pulse rounded-lg bg-raised" />
      )}
      <p className="text-[13px] text-muted">{t('backups.places.keyHelp')}</p>
    </div>
  )
}

/** Adds a place for the copies, or changes one. */
export function PlaceForm({ place, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const { id: server, several, name: serverName } = useServer()
  const [kind, setKind] = useState<Kind>(place?.kind ?? 'ssh')
  const [name, setName] = useState(place?.name ?? '')
  const [address, setAddress] = useState(place?.address ?? '')
  const [port, setPort] = useState(place && place.port > 0 ? String(place.port) : '')
  const [username, setUsername] = useState(place?.username ?? '')
  const [area, setArea] = useState(place?.area ?? '')
  const [region, setRegion] = useState(place?.region ?? '')
  const [path, setPath] = useState(place?.path ?? '')
  const [secret, setSecret] = useState('')
  const [flags, setFlags] = useState((place?.flags ?? []).join('\n'))
  const [only, setOnly] = useState((place?.server ?? 0) !== 0)
  const [found, setFound] = useState<BackupPlaceFound>()
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const needsKey = kind === 'ssh' && !place
  const key = useQuery(useCallback(async () => (needsKey ? call('backupPlacesCreateKey') : undefined), [needsKey]))

  // What was tried is not what the form has anymore.
  const change = (set: (value: string) => void) => (event: { target: { value: string } }) => {
    set(event.target.value)
    setFound(undefined)
  }
  const plain = { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } as const
  const remote = kind === 'ssh' || kind === 'rsync'
  // The person looks at the fingerprint before the panel trusts it.
  const looks = kind === 'ssh' && !found

  const body: BackupPlaceFields = {
    name: name.trim(),
    kind,
    server: kind === 'folder' || only ? (place && place.server !== 0 ? place.server : server) : 0,
    ...(kind !== 'folder' && { address: address.trim(), username: username.trim() }),
    ...(remote && { port: /^\d+$/.test(port.trim()) ? Number(port) : 0 }),
    ...((kind === 'rsync' || kind === 's3') && { area: area.trim(), secret }),
    ...(kind === 's3' && { region: region.trim(), flags: flags.split('\n').map((line) => line.trim()).filter(Boolean) }),
    ...(needsKey && key.data && { key: key.data.key }),
    // The form does not ask for the one of S3. A place that has one keeps it.
    path: kind === 's3' ? (place?.path ?? '') : path.trim(),
  }

  const save = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      if (looks) {
        setFound(await call('backupPlacesCheck', { body: { ...body, ...(place && { id: place.id }) } }))
      } else {
        const complete = { ...body, ...(found && { fingerprint: found.fingerprint }) }
        const saved = place ? await call('backupPlacesUpdate', { path: { id: place.id }, body: complete }) : await call('backupPlacesCreate', { body: complete })
        toast.success(t(place ? 'backups.places.updated' : 'backups.places.added', { name: saved.name }))
        onDone()
        onClose()
        return
      }
    } catch (error) {
      // These fields mean something else in each kind of place.
      setErrors(formErrors(error, fields, { problem: i18n.problem, fieldProblem: (field, code) => i18n.fieldProblem(`${kind}${field.charAt(0).toUpperCase()}${field.slice(1)}`, code) }))
    }
    setBusy(false)
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {!place && (
          <SelectField
            label={t('backups.places.kind')}
            value={kind}
            onChange={(value) => {
              setKind(value)
              setFound(undefined)
              setErrors(noErrors)
            }}
            options={kinds.map((value) => ({ value, label: t(`backups.places.kinds.${value}`) }))}
            help={t(`backups.places.kindHelp.${kind}`)}
            data-autofocus
          />
        )}
        {kind !== 'folder' && (
          <div className={remote ? 'grid grid-cols-[minmax(0,1fr)_6rem] items-start gap-3' : ''}>
            <TextField
              label={t('backups.places.address')}
              name="address"
              value={address}
              onChange={change(setAddress)}
              error={errors.fields.address}
              placeholder={kind === 's3' ? 'https://s3.eu-west-1.amazonaws.com' : 'backups.example.com'}
              inputMode="url"
              {...plain}
            />
            {remote && <TextField label={t('backups.places.port')} name="port" value={port} onChange={change(setPort)} error={errors.fields.port} placeholder={kind === 'ssh' ? '22' : '873'} inputMode="numeric" {...plain} />}
          </div>
        )}
        {(kind === 'rsync' || kind === 's3') && (
          <div className={kind === 's3' ? 'grid items-start gap-4 sm:grid-cols-2 sm:gap-3' : ''}>
            <TextField
              label={t(kind === 's3' ? 'backups.places.bucket' : 'backups.places.module')}
              name="area"
              value={area}
              onChange={change(setArea)}
              error={errors.fields.area}
              help={kind === 'rsync' ? t('backups.places.moduleHelp') : undefined}
              disabled={place !== undefined}
              {...plain}
            />
            {kind === 's3' && <TextField label={t('backups.places.region')} name="region" value={region} onChange={change(setRegion)} error={errors.fields.region} placeholder="us-east-1" {...plain} optional />}
          </div>
        )}
        {kind !== 'folder' && (
          <TextField
            label={t(kind === 's3' ? 'backups.places.accessKey' : 'backups.places.username')}
            name="username"
            value={username}
            onChange={change(setUsername)}
            error={errors.fields.username}
            {...plain}
            optional={kind === 'rsync'}
          />
        )}
        {(kind === 's3' || (kind === 'rsync' && username.trim() !== '')) && (
          <PasswordField
            label={t(kind === 's3' ? 'backups.places.secretKey' : 'backups.places.password')}
            name="secret"
            value={secret}
            onChange={change(setSecret)}
            error={errors.fields.secret}
            help={t(place ? 'backups.places.secretKeep' : 'backups.places.secretHelp')}
            autoComplete="new-password"
            optional={place !== undefined}
          />
        )}
        {kind !== 's3' && (
          <TextField
            label={t('backups.places.path')}
            name="path"
            value={path}
            onChange={change(setPath)}
            error={errors.fields.path}
            help={t(`backups.places.pathHelp.${kind}`, { server: serverName })}
            placeholder={kind === 'rsync' ? '' : '/backups'}
            disabled={place !== undefined}
            {...plain}
            optional={kind === 'rsync'}
          />
        )}
        {kind === 's3' && (
          <TextAreaField
            label={t('backups.places.flags')}
            name="flags"
            rows={3}
            value={flags}
            onChange={change(setFlags)}
            error={errors.fields.flags}
            help={t('backups.places.flagsHelp')}
            placeholder={'--s3-storage-class STANDARD_IA\n--s3-acl private'}
            optional
          />
        )}
        {needsKey && <NewKey line={key.data?.line} failed={key.error?.code} />}
        {place?.kind === 'ssh' && (
          <div role="group" aria-label={t('backups.places.key')} className="flex flex-col gap-1.5">
            <p className="text-[13px] font-medium text-ink">{t('backups.places.key')}</p>
            <Line text={place.publicKey} label={t('servers.key.copy')} />
          </div>
        )}
        <TextField label={t('backups.places.name')} name="name" value={name} onChange={(event) => setName(event.target.value)} error={errors.fields.name} placeholder={t(`backups.places.namePlaceholder.${kind}`)} maxLength={64} autoComplete="off" />
        {several && kind !== 'folder' && <CheckField label={t('backups.places.only', { name: serverName })} checked={only} onChange={(event) => setOnly(event.target.checked)} />}
        <div role="status">
          {found && (
            <div className="flex flex-col gap-2 rounded-lg border border-line px-3.5 py-3 text-[13px]">
              <p className="flex items-center gap-2 font-medium text-ok">
                <CheckIcon className="size-4 shrink-0" />
                {t('backups.places.works')}
              </p>
              <p className="text-muted">
                {t('backups.places.fingerprint')} <Code>{found.fingerprint}</Code>
              </p>
            </div>
          )}
        </div>
      </ModalBody>
      <ModalFooter>
        {busy && (
          <p role="status" className="text-[13px] text-muted sm:mr-auto">
            {t('backups.places.working')}
          </p>
        )}
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy || (needsKey && !key.data)}>
          {t(busy ? 'backups.places.trying' : looks ? 'backups.places.try' : place ? 'common.save' : 'backups.places.addSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
