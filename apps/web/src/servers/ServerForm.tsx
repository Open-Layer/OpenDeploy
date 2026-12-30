import { useCallback, useState, type FormEvent } from 'react'
import { ApiError, call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Server, ServerCheck, ServerTarget } from '../api/schema.ts'
import { CheckIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Code, FactLine } from '../components/ui/Facts.tsx'
import { FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors, type FormErrors } from '../lib/formErrors.ts'
import { navigate } from '../router/router.tsx'
import { addressOf, tagsOf } from './address.ts'
import { engineName } from './engine.ts'
import { useServers } from './ServersProvider.tsx'
import { InstallNotes, installableOf, type Installable } from './Install.tsx'
import { Line } from './Line.tsx'
import { DockerHelp } from './Trouble.tsx'

const fields = ['name', 'address', 'username', 'port', 'access', 'password', 'tags', 'engine'] as const

type Engine = NonNullable<ServerTarget['engine']>
type Access = NonNullable<ServerTarget['access']>

/** The line that each server needs, to copy it. */
export function KeyLine() {
  const { t, problem } = useI18n()
  const key = useQuery(useCallback(() => call('serversKey'), []))
  return (
    <div role="group" aria-label={t('servers.key.title')} className="flex flex-col gap-1.5">
      <p className="text-sm font-medium text-ink">{t('servers.key.title')}</p>
      {key.data ? (
        <Line text={key.data.publicKey} label={t('servers.key.copy')} />
      ) : key.error ? (
        <p className="text-sm text-danger">{problem(key.error.code)}</p>
      ) : (
        <div aria-hidden="true" className="h-14 animate-pulse rounded-lg bg-raised" />
      )}
      <p className="text-sm text-muted">{t('servers.key.help')}</p>
    </div>
  )
}

/** What the panel found in a server that it can enter. */
function Found({ check, username }: { check: ServerCheck; username: string }) {
  const { t } = useI18n()
  const { engineState, engine } = check
  const words = { engine: engineName(engine) }
  const version = check.engineVersion && t('servers.engineVersion', { ...words, version: check.engineVersion })
  return (
    <div className="flex flex-col gap-2 rounded-lg border border-line px-3.5 py-3">
      <p className="flex items-center gap-2 text-sm font-medium text-ok">
        <CheckIcon className="size-4 shrink-0" />
        {t('servers.testOk')}
      </p>
      <p className="text-sm text-ink">
        <FactLine>
          {check.system}
          {version}
          {check.rootless && t('servers.rootless')}
        </FactLine>
      </p>
      {engineState !== 'ready' && (
        <div className="flex flex-col items-start gap-2 rounded-lg bg-warn-soft px-3 py-2.5">
          <div className="text-sm text-warn">
            <p className="font-medium">{t(`servers.docker.${engineState}.title`, words)}</p>
            <p className="mt-0.5">{t(`servers.docker.${engineState}.body`, words)}</p>
          </div>
          {(engineState !== 'missing' || installableOf(check).length === 0) && <DockerHelp state={engineState} engine={engine} username={username} />}
        </div>
      )}
      <p className="text-xs text-muted">
        {t('servers.fingerprint')}: <Code>{check.fingerprint}</Code>
      </p>
    </div>
  )
}

interface ServerFormProps {
  /** The server to change. Without it, the form adds one. */
  server?: Server
  onClose: () => void
  onDone: () => void
}

/** The form to add a server or to change one. */
export function ServerForm({ server, onClose, onDone }: ServerFormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const { nameOf } = useServers()
  const toast = useToast()
  const [name, setName] = useState(server?.name ?? '')
  const [address, setAddress] = useState(server?.address ?? '')
  const [username, setUsername] = useState(server?.connection?.username ?? 'root')
  const [port, setPort] = useState(String(server?.connection?.port ?? 22))
  const [access, setAccess] = useState<Access>(server?.connection?.access ?? 'key')
  const [password, setPassword] = useState('')
  const [tags, setTags] = useState(server?.tags.join(', ') ?? '')
  const [busy, setBusy] = useState<'save' | 'test' | undefined>()
  const [check, setCheck] = useState<ServerCheck>()
  const [errors, setErrors] = useState<FormErrors>(noErrors)
  // Something changes on the server, and the person can go on anyway.
  const [insists, setInsists] = useState(false)
  // Only a server with the two engines has something to choose.
  const [engine, setEngine] = useState<Engine>()
  const current = server?.engine || undefined
  const engines = check?.engines ?? []
  const chosen = engine ?? current ?? (check?.engine || undefined)
  const chooses = engines.length > 1 || engines.some((name) => current !== undefined && name !== current)
  const local = server?.local ?? false
  // A new server without an engine can get one as soon as the panel has it.
  const [install, setInstall] = useState<Installable | ''>('')
  const installable = !server && check?.engineState === 'missing' ? installableOf(check) : []
  const installs = installable.find((name) => name === install)

  const target: ServerTarget = {
    address: address.trim(),
    username: username.trim(),
    port: /^\d+$/.test(port.trim()) ? Number(port) : 0,
    access,
    ...(access === 'password' && password !== '' && { password }),
  }
  // The panel only says a password to the server that it was written for.
  const before = server?.connection
  const keeps = before?.access === 'password' && server?.address === target.address && before.username === target.username && before.port === target.port
  // What was tried is not what the form has anymore.
  const change = (set: (value: string) => void) => (value: string) => {
    set(value)
    setCheck(undefined)
    setEngine(undefined)
  }

  const run = async (what: 'save' | 'test', action: () => Promise<void>) => {
    setBusy(what)
    setErrors(noErrors)
    setInsists(false)
    try {
      await action()
    } catch (error) {
      setCheck(undefined)
      setInsists(error instanceof ApiError && error.code === 'server.busy')
      setErrors(
        formErrors(error, fields, {
          problem: i18n.problem,
          // The name and the address of a server are not the ones of other things.
          fieldProblem: (field, code) => i18n.fieldProblem(field.startsWith('tags') ? 'tags' : `server${field.charAt(0).toUpperCase()}${field.slice(1)}`, code),
        }),
      )
    }
    setBusy(undefined)
  }
  const test = () =>
    run('test', async () => {
      const known = before?.fingerprint
      setCheck(await call('serversCheck', { body: { ...target, ...(server && { server: server.id }), ...(known && { fingerprint: known }) } }))
    })
  const save = (event: FormEvent) => {
    event.preventDefault()
    void run('save', async () => {
      const about = { name: name.trim(), tags: tagsOf(tags) }
      if (server) {
        const saved = await call('serversUpdate', { path: { server: server.id }, body: local ? about : { ...about, ...target, ...(engine && { engine }), force: insists } })
        toast.success(t('servers.updated', { name: nameOf(saved) }))
      } else {
        // The server that is added is the one that was tried.
        const saved = await call('serversCreate', { body: { ...about, ...target, ...(engine && { engine }), ...(check && { fingerprint: check.fingerprint }) } })
        toast.success(t('servers.added', { name: saved.name }))
        if (installs) {
          try {
            await call('serversInstallEngine', { path: { server: saved.id }, body: { engine: installs, language: i18n.locale } })
          } catch (error) {
            // The server is there, and its page offers it again.
            toast.failure(error)
          }
          // It says how the installation goes.
          navigate(addressOf(saved.id, '/', true))
        }
      }
      onDone()
      onClose()
    })
  }

  const plain = { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } as const
  return (
    <form onSubmit={save} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {insists && <p className="text-sm text-muted">{t('servers.insist')}</p>}
        <TextField
          label={t('servers.name')}
          name="name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          placeholder={local ? t('servers.local') : t('servers.namePlaceholder')}
          autoComplete="off"
          data-autofocus
        />
        {!local && (
          <>
            <TextField
              label={t('servers.address')}
              name="address"
              value={address}
              onChange={(event) => change(setAddress)(event.target.value)}
              error={errors.fields.address}
              help={t('servers.addressHelp')}
              {...plain}
            />
            <div className="grid grid-cols-[minmax(0,1fr)_6rem] items-start gap-3">
              <TextField
                label={t('servers.username')}
                name="username"
                value={username}
                onChange={(event) => change(setUsername)(event.target.value)}
                error={errors.fields.username}
                {...plain}
              />
              <TextField
                label={t('servers.port')}
                name="port"
                value={port}
                onChange={(event) => change(setPort)(event.target.value)}
                error={errors.fields.port}
                inputMode="numeric"
                {...plain}
              />
            </div>
            <SelectField
              label={t('servers.access.label')}
              value={access}
              onChange={(value) => {
                setAccess(value)
                setCheck(undefined)
              }}
              error={errors.fields.access}
              options={(['key', 'password'] as const).map((value) => ({ value, label: t(`servers.access.${value}`) }))}
            />
            {access === 'key' ? (
              <KeyLine />
            ) : (
              <PasswordField
                label={t('servers.access.field')}
                name="password"
                value={password}
                onChange={(event) => change(setPassword)(event.target.value)}
                error={errors.fields.password}
                help={t(keeps ? 'servers.access.keep' : 'servers.access.help')}
                autoComplete="new-password"
                optional={keeps}
              />
            )}
          </>
        )}
        <TextField
          label={t('servers.tags')}
          name="tags"
          value={tags}
          onChange={(event) => setTags(event.target.value)}
          error={errors.fields.tags}
          help={t('servers.tagsHelp')}
          placeholder={t('servers.tagsPlaceholder')}
          autoComplete="off"
          optional
        />
        <div role="status">{check && <Found check={check} username={target.username} />}</div>
        {installable.length > 0 && (
          <SelectField
            label={t('servers.install.choice')}
            value={install}
            onChange={setInstall}
            options={[{ value: '' as const, label: t('servers.install.none') }, ...installable.map((name) => ({ value: name, label: engineName(name) }))]}
            help={installs && <InstallNotes engine={installs} username={target.username} />}
          />
        )}
        {chooses && chosen && (
          <SelectField
            label={t('servers.engine')}
            value={chosen}
            onChange={setEngine}
            error={errors.fields.engine}
            options={(['docker', 'podman'] as const).filter((name) => engines.includes(name) || name === current).map((name) => ({ value: name, label: engineName(name) }))}
            help={current && chosen !== current ? t('servers.engineChange', { engine: engineName(current) }) : engines.length > 1 ? t('servers.engineHelp') : undefined}
          />
        )}
      </ModalBody>
      <ModalFooter>
        {!local && (
          <Button onClick={() => void test()} disabled={busy !== undefined} className="sm:mr-auto">
            {t(busy === 'test' ? 'servers.testing' : 'servers.test')}
          </Button>
        )}
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy !== undefined}>
          {t(busy === 'save' ? (local ? 'common.saving' : 'servers.testing') : insists ? 'servers.saveAnyway' : server ? 'common.save' : installs ? 'servers.install.addSubmit' : 'servers.addSubmit', { engine: engineName(installs ?? '') })}
        </Button>
      </ModalFooter>
    </form>
  )
}
