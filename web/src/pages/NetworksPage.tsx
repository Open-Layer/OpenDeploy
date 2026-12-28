import { useCallback, useState, type FormEvent, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import type { NetworkSummary, NewNetwork } from '../api/schema.ts'
import { EyeIcon, LinkIcon, NetworksIcon, PlusIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Code, Fact, Facts } from '../components/ui/Facts.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { Pairs, ResourceCard, UsedBy } from '../components/ui/Resource.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDateTime } from '../lib/format.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { PortsView } from '../networks/PortsView.tsx'
import { buildPath } from '../router/match.ts'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

export const networksPath = '/networks'
export const portsPath = '/networks/ports'

type Driver = NonNullable<NewNetwork['driver']>

function CreateDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const i18n = useI18n()
  const { can, call } = useServer()
  const { t } = i18n
  const toast = useToast()
  const [name, setName] = useState('')
  const [driver, setDriver] = useState<Driver>('bridge')
  const [parent, setParent] = useState('')
  const [range, setRange] = useState('')
  const [gateway, setGateway] = useState('')
  const [internal, setInternal] = useState(false)
  const [ipv6, setIpv6] = useState(false)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    const body: NewNetwork = { name: name.trim(), driver, internal, ipv6 }
    if (driver !== 'bridge' && parent.trim() !== '') {
      body.parent = parent.trim()
    }
    if (range.trim() !== '' || gateway.trim() !== '') {
      body.subnets = [{ range: range.trim(), gateway: gateway.trim() }]
    }
    try {
      const network = await call('networksCreate', { body })
      toast.success(t('networks.created', { name: network.name }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['name', 'range', 'gateway', 'parent'], i18n))
      setBusy(false)
    }
  }
  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <TextField
          label={t('networks.name')}
          name="name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
        {can('host.access') && (
          <SelectField<Driver>
            label={t('networks.driver')}
            value={driver}
            onChange={setDriver}
            help={t(driver === 'bridge' ? 'networks.bridgeHelp' : 'networks.lanHelp')}
            options={[
              { value: 'bridge', label: 'bridge' },
              { value: 'macvlan', label: 'macvlan' },
              { value: 'ipvlan', label: 'ipvlan' },
            ]}
          />
        )}
        {driver !== 'bridge' && (
          <TextField
            label={t('networks.parent')}
            value={parent}
            onChange={(event) => setParent(event.target.value)}
            error={errors.fields.parent}
            placeholder="eth0"
            autoCapitalize="none"
            spellCheck={false}
          />
        )}
        {can('host.access') && (
          <div>
            <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
              <TextField
                label={t('networks.range')}
                value={range}
                onChange={(event) => setRange(event.target.value)}
                error={errors.fields.range}
                placeholder="172.28.0.0/16"
                spellCheck={false}
              />
              <TextField
                label={t('networks.gateway')}
                value={gateway}
                onChange={(event) => setGateway(event.target.value)}
                error={errors.fields.gateway}
                placeholder="172.28.0.1"
                spellCheck={false}
              />
            </div>
            <p className="mt-2 text-[13px] text-muted">{t('networks.rangeHelp')}</p>
          </div>
        )}
        <CheckField label={t('networks.internal')} help={t('networks.internalHelp')} checked={internal} onChange={(event) => setInternal(event.target.checked)} />
        <CheckField label="IPv6" checked={ipv6} onChange={(event) => setIpv6(event.target.checked)} />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('containers.form.creating') : t('networks.createSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

/** Puts a container in the network. */
function ConnectForm({ network, connected, onDone }: { network: string; connected: readonly string[]; onDone: () => void }) {
  const i18n = useI18n()
  const { call } = useServer()
  const { t } = i18n
  const toast = useToast()
  const containers = useQuery(useCallback(() => call('containersList'), [call]))
  const free = (containers.data ?? []).filter((item) => !item.self && !connected.includes(item.name)).map((item) => item.name)
  const [chosen, setChosen] = useState('')
  const [alias, setAlias] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const container = free.includes(chosen) ? chosen : (free[0] ?? '')

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      await call('networksConnect', { path: { id: network }, body: { container, aliases: alias.trim() === '' ? [] : [alias.trim()] } })
      toast.success(t('networks.connected', { container }))
      setAlias('')
      onDone()
    } catch (error) {
      setErrors(formErrors(error, ['aliases'], i18n))
    }
    setBusy(false)
  }
  if (containers.data && free.length === 0) {
    return <p className="text-[13px] text-muted">{t('networks.allConnected')}</p>
  }
  return (
    <form onSubmit={submit} className="flex flex-wrap items-start gap-3" noValidate>
      <div className="min-w-0 flex-1 basis-44">
        <SelectField label={t('networks.container')} value={container} onChange={setChosen} options={free.map((name) => ({ value: name, label: name }))} />
      </div>
      <div className="min-w-0 flex-1 basis-40">
        <TextField
          label={t('networks.alias')}
          optional
          value={alias}
          onChange={(event) => setAlias(event.target.value)}
          error={errors.fields.aliases}
          autoCapitalize="none"
          spellCheck={false}
        />
      </div>
      <Button type="submit" disabled={busy || container === ''} className="mt-[1.65rem] h-10">
        <LinkIcon className="size-4" />
        {t('networks.connect')}
      </Button>
      {errors.form && (
        <div className="w-full">
          <FormError message={errors.form} detail={errors.detail} />
        </div>
      )}
    </form>
  )
}

function InspectDialog({ id, onDone }: { id: string; onDone: () => void }) {
  const { t, locale } = useI18n()
  const { can, call, to } = useServer()
  const toast = useToast()
  const query = useQuery(useCallback(() => call('networksGet', { path: { id } }), [call, id]))
  useRefreshOn('network container', query.reload)
  const [busy, setBusy] = useState('')
  const network = query.data
  if (!network) {
    return (
      <ModalBody>
        {query.error ? <LoadError error={query.error} onRetry={query.reload} /> : <p className="py-6 text-sm text-muted">{t('common.loading')}</p>}
      </ModalBody>
    )
  }
  const write = can('resources.write')
  // The containers of the special networks are chosen when they are created.
  const editable = write && network.name !== 'host' && network.name !== 'none'
  const reload = () => {
    query.reload()
    onDone()
  }
  const disconnect = async (container: string) => {
    setBusy(container)
    try {
      await call('networksDisconnect', { path: { id: network.id, container } })
      toast.success(t('networks.disconnected', { container }))
    } catch (error) {
      toast.failure(error)
    }
    setBusy('')
    reload()
  }

  return (
    <ModalBody>
      <Facts>
        <Fact label={t('networks.driver')}>{network.driver}</Fact>
        <Fact label={t('networks.range')}>
          {network.subnets.length === 0 ? (
            '—'
          ) : (
            <ul>
              {network.subnets.map((subnet) => (
                <li key={subnet.range}>
                  <Code>{subnet.range}</Code>
                  {subnet.gateway && <span className="text-muted"> · {t('networks.gatewayOf', { address: subnet.gateway })}</span>}
                </li>
              ))}
            </ul>
          )}
        </Fact>
        <Fact label={t('networks.internal')}>{t(network.internal ? 'common.yes' : 'common.no')}</Fact>
        <Fact label="IPv6">{t(network.ipv6 ? 'common.yes' : 'common.no')}</Fact>
        <Fact label={t('containers.detail.created')}>{formatDateTime(locale, network.createdAt)}</Fact>
        <Fact label={t('containers.detail.id')}>
          <Code>{network.id.slice(0, 12)}</Code>
        </Fact>
      </Facts>

      <section>
        <h3 className="mb-2 text-sm font-medium text-ink">{t('networks.members')}</h3>
        {network.usedBy.length === 0 ? (
          <p className="text-[13px] text-muted">{t('networks.noMembers')}</p>
        ) : (
          <ul className="divide-y divide-line rounded-lg border border-line">
            {network.usedBy.map((name) => {
              const member = network.members.find((item) => item.name === name)
              return (
                <li key={name} className="flex flex-wrap items-center gap-x-4 gap-y-1 px-3 py-2">
                  <Link to={to(buildPath('/containers/:name', { name }))} className="min-w-0 flex-1 truncate text-sm font-medium text-ink hover:text-accent">
                    {name}
                  </Link>
                  <span className="font-mono text-xs text-muted">{member ? member.ipv4Address || member.ipv6Address : t('networks.notRunning')}</span>
                  {member?.self ? (
                    <Badge tone="info">{t('containers.self')}</Badge>
                  ) : (
                    editable && (
                      <Button size="sm" variant="ghost" disabled={busy === name} onClick={() => void disconnect(name)} aria-label={t('networks.disconnectName', { container: name })}>
                        {t('networks.disconnect')}
                      </Button>
                    )
                  )}
                </li>
              )
            })}
          </ul>
        )}
      </section>
      {editable && (
        <section>
          <h3 className="mb-2 text-sm font-medium text-ink">{t('networks.connectTitle')}</h3>
          <ConnectForm network={network.id} connected={network.usedBy} onDone={reload} />
        </section>
      )}
      {Object.keys(network.labels).length > 0 && (
        <section>
          <h3 className="mb-2 text-sm font-medium text-ink">{t('containers.form.labels.title')}</h3>
          <Pairs values={network.labels} empty="" />
        </section>
      )}
    </ModalBody>
  )
}

type Dialog = { kind: 'create' } | { kind: 'inspect' | 'delete'; network: NetworkSummary }

/** The networks, with the containers that are in them, or the ports of the server that the containers use. */
export function NetworksPage({ tab = 'networks' }: { tab?: 'networks' | 'ports' }) {
  const { t } = useI18n()
  const { to } = useServer()
  usePageTitle(t(tab === 'ports' ? 'ports.title' : 'networks.title'))
  const tabs = (
    <Tabs
      label={t('networks.tabs.label')}
      tabs={[
        { to: to(networksPath), label: t('networks.title'), current: tab === 'networks' },
        { to: to(portsPath), label: t('ports.title'), current: tab === 'ports' },
      ]}
    />
  )
  return tab === 'ports' ? (
    <>
      <PageHeader title={t('networks.title')} subtitle={t('ports.subtitle')} />
      {tabs}
      <PortsView />
    </>
  ) : (
    <NetworkList tabs={tabs} />
  )
}

function NetworkList({ tabs }: { tabs: ReactNode }) {
  const { t } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  const list = useQuery(
    useCallback(() => call('networksList'), [call]),
    { refreshMs: 30_000 },
  )
  useRefreshOn('network container', list.reload)
  const [search, setSearch] = useState('')
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const write = can('resources.write')
  const shown = (list.data ?? []).filter((network) => matches(search, network.name, network.project, network.driver, ...network.usedBy))

  return (
    <>
      <PageHeader
        title={t('networks.title')}
        subtitle={t('networks.subtitle')}
        actions={
          write &&
          list.data && (
            <Button variant="primary" onClick={() => setDialog({ kind: 'create' })}>
              <PlusIcon className="size-[18px]" />
              {t('networks.create')}
            </Button>
          )
        }
      />
      {tabs}
      {list.error && !list.data ? (
        <DockerUnavailable code={list.error.code} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('networks.search')} />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches onClear={() => setSearch('')} />
          ) : (
            <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((network) => {
                const actions: Action[] = [
                  { label: t(write ? 'networks.manage' : 'common.inspect'), icon: write ? <NetworksIcon className="size-4" /> : <EyeIcon className="size-4" />, onSelect: () => setDialog({ kind: 'inspect', network }) },
                ]
                if (write && !network.predefined) {
                  actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', network }) })
                }
                return (
                  <li key={network.id}>
                    <ResourceCard
                      name={network.name}
                      detail={network.driver}
                      actions={actions}
                      onOpen={() => setDialog({ kind: 'inspect', network })}
                      badges={
                        (network.predefined || network.internal || network.project !== '') && (
                          <>
                            {network.predefined && <Badge>{t('networks.predefined')}</Badge>}
                            {network.internal && <Badge tone="info">{t('networks.internalShort')}</Badge>}
                            {network.project !== '' && <Badge>{network.project}</Badge>}
                          </>
                        )
                      }
                    >
                      {network.subnets.length > 0 && <p className="truncate font-mono text-xs">{network.subnets.map((subnet) => subnet.range).join(', ')}</p>}
                      <UsedBy names={network.usedBy} />
                    </ResourceCard>
                  </li>
                )
              })}
            </ul>
          )}
        </>
      )}

      <Modal
        open={dialog !== undefined}
        onClose={close}
        size={dialog?.kind === 'inspect' ? 'lg' : 'md'}
        title={
          dialog === undefined
            ? ''
            : dialog.kind === 'create'
              ? t('networks.createTitle')
              : dialog.kind === 'inspect'
                ? dialog.network.name
                : t('networks.delete.title', { name: dialog.network.name })
        }
      >
        {dialog?.kind === 'create' && <CreateDialog onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'inspect' && <InspectDialog id={dialog.network.id} onDone={list.reload} />}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={dialog.network.usedBy.length > 0 ? t('networks.delete.used', { names: dialog.network.usedBy.join(', ') }) : t('networks.delete.body')}
            submit={t('networks.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('networksDelete', { path: { id: dialog.network.id } })
              toast.success(t('networks.delete.done', { name: dialog.network.name }))
              list.reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
