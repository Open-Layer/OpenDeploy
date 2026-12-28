import { useCallback, useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Registry } from '../api/schema.ts'
import { CheckIcon, LinkIcon, PencilIcon, PlusIcon, RegistriesIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors, type FormErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { isLocalAddress } from '../servers/address.ts'
import { useServers } from '../servers/ServersProvider.tsx'

/** The registries that most people use, to not have to know their address. */
const providers = [
  { value: 'docker.io', label: 'Docker Hub' },
  { value: 'ghcr.io', label: 'GitHub' },
  { value: 'registry.gitlab.com', label: 'GitLab' },
  { value: 'quay.io', label: 'Quay' },
] as const

const custom = 'custom'

const fields = ['name', 'address', 'server', 'username', 'password'] as const

interface FormProps {
  /** The registry to change. Without it, the form adds one. */
  registry?: Registry
  onClose: () => void
  onDone: () => void
}

function RegistryForm({ registry, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const { list, several, nameOf } = useServers()
  const [provider, setProvider] = useState<string>(registry ? custom : providers[0].value)
  const [address, setAddress] = useState(registry?.address ?? '')
  // The name follows the provider until somebody writes one.
  const [name, setName] = useState<string | undefined>(registry?.name)
  const [username, setUsername] = useState(registry?.username ?? '')
  const [password, setPassword] = useState('')
  /** The only server that uses it, or "0" for all of them. */
  const [server, setServer] = useState(String(registry?.server ?? 0))
  const [busy, setBusy] = useState<'save' | 'check' | undefined>()
  const [checked, setChecked] = useState(false)
  const [errors, setErrors] = useState<FormErrors>(noErrors)

  const known = providers.find((item) => item.value === provider)
  // An address as localhost is another registry on each server.
  const ofOne = !known && isLocalAddress(address)
  const values = {
    name: (name ?? known?.label ?? address).trim(),
    address: known?.value ?? address.trim(),
    server: ofOne && server === '0' && !several ? (list[0]?.id ?? 0) : Number(server),
    username: username.trim(),
    password,
  }
  // What was checked is not what the form has anymore.
  const change = (set: (value: string) => void) => (value: string) => {
    set(value)
    setChecked(false)
  }

  const run = async (what: 'save' | 'check', action: () => Promise<void>) => {
    setBusy(what)
    setChecked(false)
    setErrors(noErrors)
    try {
      await action()
    } catch (error) {
      setErrors(formErrors(error, fields, i18n))
    }
    setBusy(undefined)
  }
  const check = () =>
    run('check', async () => {
      const { address, server, username, password } = values
      await call('registriesCheck', { body: { ...(registry && { id: registry.id }), address, server, username, password } })
      setChecked(true)
    })
  const save = (event: FormEvent) => {
    event.preventDefault()
    void run('save', async () => {
      const saved = registry
        ? await call('registriesUpdate', { path: { id: registry.id }, body: values })
        : await call('registriesCreate', { body: values })
      toast.success(t(registry ? 'registries.updated' : 'registries.added', { name: saved.name }))
      onDone()
      onClose()
    })
  }
  const keeps = registry !== undefined && registry.username !== '' && !registry.unreadable

  return (
    <form onSubmit={save} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {!registry && (
          <SelectField
            label={t('registries.provider')}
            value={provider}
            onChange={change(setProvider)}
            options={[...providers, { value: custom, label: t('registries.custom') }]}
            data-autofocus
          />
        )}
        {!known && (
          <TextField
            label={t('registries.address')}
            name="address"
            value={address}
            onChange={(event) => change(setAddress)(event.target.value)}
            error={errors.fields.address}
            help={t('registries.addressHelp')}
            placeholder="registry.example.com:5000"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
          />
        )}
        <TextField
          label={t('registries.name')}
          name="name"
          value={name ?? known?.label ?? ''}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          autoComplete="off"
        />
        {several && (
          <SelectField
            label={t('registries.server')}
            name="server"
            value={server}
            onChange={change(setServer)}
            options={[{ value: '0', label: t('registries.everyServer') }, ...list.map((item) => ({ value: String(item.id), label: t('registries.onlyOn', { name: nameOf(item) }) }))]}
            error={errors.fields.server}
          />
        )}
        <TextField
          label={t('registries.username')}
          name="username"
          value={username}
          onChange={(event) => change(setUsername)(event.target.value)}
          error={errors.fields.username}
          help={t('registries.usernameHelp')}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          optional
        />
        <PasswordField
          label={t('registries.password')}
          name="password"
          value={password}
          onChange={(event) => change(setPassword)(event.target.value)}
          error={errors.fields.password}
          help={t(keeps ? 'registries.passwordKeep' : 'registries.passwordHelp')}
          autoComplete="new-password"
          optional
        />
        <div role="status">
          {checked && (
            <p className="flex items-center gap-2 text-[13px] font-medium text-ok">
              <CheckIcon className="size-4" />
              {t('registries.checkOk')}
            </p>
          )}
        </div>
      </ModalBody>
      <ModalFooter>
        <Button onClick={check} disabled={busy !== undefined} className="sm:mr-auto">
          {t(busy === 'check' ? 'registries.checking' : 'registries.check')}
        </Button>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy !== undefined}>
          {t(busy === 'save' ? 'common.saving' : registry ? 'common.save' : 'registries.addSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

type Check = 'busy' | 'ok' | FormErrors
type Dialog = { kind: 'add' } | { kind: 'edit' | 'delete'; registry: Registry }

/** The registries that the images come from, and their credentials. */
export function RegistriesPage() {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const { list: servers, several, nameOf } = useServers()
  usePageTitle(t('registries.title'))
  const list = useQuery(useCallback(() => call('registriesList'), []))
  const [dialog, setDialog] = useState<Dialog>()
  const [checks, setChecks] = useState<Record<number, Check>>({})
  const close = () => setDialog(undefined)
  const all = list.data ?? []

  const check = async ({ id, address, server, username }: Registry) => {
    const set = (value: Check) => setChecks((current) => ({ ...current, [id]: value }))
    set('busy')
    try {
      await call('registriesCheck', { body: { id, address, server, username } })
      set('ok')
    } catch (error) {
      set(formErrors(error, [], i18n))
    }
  }
  /** Loads the list again, and forgets the check of what changed. */
  const changed = (id?: number) => {
    if (id !== undefined) {
      setChecks(({ [id]: _, ...rest }) => rest)
    }
    list.reload()
  }

  return (
    <>
      <PageHeader
        title={t('registries.title')}
        subtitle={t('registries.subtitle')}
        actions={
          list.data && (
            <Button variant="primary" onClick={() => setDialog({ kind: 'add' })}>
              <PlusIcon className="size-[18px]" />
              {t('registries.add')}
            </Button>
          )
        }
      />
      {list.error && !list.data ? (
        <LoadError error={list.error} onRetry={list.reload} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<RegistriesIcon />} title={t('registries.empty.title')} body={t('registries.empty.body')} />
      ) : (
        <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {all.map((registry) => {
            const state = checks[registry.id]
            const only = several && servers.find(({ id }) => id === registry.server)
            return (
              <li key={registry.id}>
                <ResourceCard
                  name={registry.name}
                  detail={<span className="font-mono">{registry.address}</span>}
                  onOpen={() => setDialog({ kind: 'edit', registry })}
                  actions={[
                    { label: t('registries.check'), icon: <LinkIcon className="size-4" />, onSelect: () => void check(registry) },
                    { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit', registry }) },
                    { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', registry }) },
                  ]}
                  badges={
                    (registry.unreadable || only) && (
                      <>
                        {only && <Badge>{t('registries.onlyOn', { name: nameOf(only) })}</Badge>}
                        {registry.unreadable && <Badge tone="danger">{t('registries.unreadable')}</Badge>}
                      </>
                    )
                  }
                >
                  <p>{registry.username === '' ? t('registries.anonymous') : t('registries.withUser', { name: registry.username })}</p>
                  {registry.unreadable && <p>{t('registries.unreadableBody')}</p>}
                  <div role="status">
                    {state === 'busy' && <p className="animate-pulse">{t('registries.checking')}</p>}
                    {state === 'ok' && <p className="font-medium text-ok">{t('registries.checkOk')}</p>}
                    {typeof state === 'object' && (
                      <>
                        <p className="font-medium text-danger">{state.form}</p>
                        {state.detail && <p className="mt-1 font-mono text-xs break-words">{state.detail}</p>}
                      </>
                    )}
                  </div>
                </ResourceCard>
              </li>
            )
          })}
        </ul>
      )}

      <Modal
        open={dialog !== undefined}
        onClose={close}
        title={
          dialog === undefined
            ? ''
            : dialog.kind === 'add'
              ? t('registries.addTitle')
              : t(dialog.kind === 'edit' ? 'registries.editTitle' : 'registries.delete.title', { name: dialog.registry.name })
        }
      >
        {dialog?.kind === 'add' && <RegistryForm onClose={close} onDone={() => changed()} />}
        {dialog?.kind === 'edit' && <RegistryForm registry={dialog.registry} onClose={close} onDone={() => changed(dialog.registry.id)} />}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={t('registries.delete.body')}
            submit={t('registries.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('registriesDelete', { path: { id: dialog.registry.id } })
              toast.success(t('registries.delete.done', { name: dialog.registry.name }))
              changed(dialog.registry.id)
            }}
          />
        )}
      </Modal>
    </>
  )
}
