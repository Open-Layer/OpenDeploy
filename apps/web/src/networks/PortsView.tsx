import { useCallback, useState } from 'react'
import { ApiError, call as callPanel } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Port } from '../api/schema.ts'
import { AlertIcon, CheckIcon, NetworksIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { buildPath } from '../router/match.ts'
import { Link } from '../router/router.tsx'
import { addressOf } from '../servers/address.ts'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer, useServers } from '../servers/ServersProvider.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { clashesIn } from './ports.ts'

interface PortsOfServer {
  id: number
  name: string
  ports: readonly Port[]
  /** The code of the error of a server that did not answer. */
  problem?: string
}

const cell = 'px-3 py-2.5 first:pl-5 last:pr-5'
/** A column that only fits in a wide screen. In a narrow one its value is below another one. */
const wide = cx(cell, 'hidden md:table-cell')

function Row({ port, server }: { port: Port; server: number }) {
  const { t } = useI18n()
  const { several } = useServers()
  const to = (path: string) => addressOf(server, path, several)
  const address = port.address === '' ? t('ports.everyAddress') : port.address
  const stack = port.stack !== '' && (
    <Link to={to(stackPath(port.stack))} className="rounded text-ink hover:text-accent">
      {port.stack}
    </Link>
  )
  return (
    <tr className="border-t border-line align-top">
      <th scope="row" className={cx(cell, 'font-mono font-medium text-ink tabular-nums')}>
        {port.port}
        <span className="block font-sans text-xs font-normal text-muted uppercase md:hidden">{port.protocol}</span>
      </th>
      <td className={cx(wide, 'uppercase')}>{port.protocol}</td>
      <td className={cx(wide, port.address !== '' && 'font-mono text-[13px]')}>{address}</td>
      <td className={cx(cell, 'min-w-0')}>
        <Link to={to(buildPath('/containers/:name', { name: port.container }))} className="rounded font-medium wrap-anywhere text-ink hover:text-accent">
          {port.container}
        </Link>
        <span className="block text-xs text-muted md:hidden">
          <span className="font-mono">
            {address} → {port.containerPort}
          </span>
          {stack && <span className="block wrap-anywhere">{stack}</span>}
        </span>
        {port.clashesWith.length > 0 && <span className="mt-0.5 block text-xs wrap-anywhere text-warn">{t('ports.clashesWith', { names: port.clashesWith.join(', ') })}</span>}
      </td>
      <td className={cx(wide, 'font-mono tabular-nums')}>{port.containerPort}</td>
      <td className={cx(wide, 'wrap-anywhere')}>{stack || <span className="text-faint">—</span>}</td>
      <td className={cx(cell, 'text-right whitespace-nowrap md:text-left')}>
        <Badge tone={port.clashesWith.length > 0 ? 'warn' : port.state === 'in_use' ? 'ok' : 'neutral'} dot>
          {t(port.state === 'in_use' ? 'ports.inUse' : 'ports.reserved')}
        </Badge>
      </td>
    </tr>
  )
}

function PortsTable({ ports, server }: { ports: readonly Port[]; server: PortsOfServer }) {
  const { t } = useI18n()
  return (
    <div className="relative overflow-x-auto">
      <table aria-label={t('ports.title')} className="w-full border-collapse text-left text-sm text-muted">
        <thead className="bg-raised text-[13px]">
          <tr className="border-t border-line">
            <th scope="col" className={cx(cell, 'font-medium')}>
              {t('ports.port')}
            </th>
            <th scope="col" className={cx(wide, 'font-medium')}>
              {t('ports.protocol')}
            </th>
            <th scope="col" className={cx(wide, 'font-medium')}>
              {t('ports.address')}
            </th>
            <th scope="col" className={cx(cell, 'font-medium')}>
              {t('ports.container')}
            </th>
            <th scope="col" className={cx(wide, 'font-medium')}>
              {t('ports.containerPort')}
            </th>
            <th scope="col" className={cx(wide, 'font-medium')}>
              {t('ports.stack')}
            </th>
            <th scope="col" className={cx(cell, 'text-right font-medium md:text-left')}>
              {t('ports.state')}
            </th>
          </tr>
        </thead>
        <tbody>
          {ports.map((port) => (
            <Row key={`${port.containerId}/${port.address}/${port.port}/${port.protocol}/${port.containerPort}`} port={port} server={server.id} />
          ))}
        </tbody>
      </table>
    </div>
  )
}

/** The ports of the server of the page, or of all of them, and the ones that two containers ask for. */
export function PortsView() {
  const { t, problem } = useI18n()
  const { id, name, several } = useServer()
  const { list: servers, nameOf } = useServers()
  const [scope, setScope] = useState<'this' | 'all'>('this')
  const [search, setSearch] = useState('')
  const all = scope === 'all'
  // The list of the servers loads again often, and most times it says the same.
  const asked = all ? JSON.stringify(servers.filter((server) => server.permissions.includes('resources.read')).map((server) => [server.id, nameOf(server)])) : JSON.stringify([[id, name]])
  const query = useQuery(
    useCallback(
      () =>
        Promise.all(
          (JSON.parse(asked) as [number, string][]).map(async ([server, called]): Promise<PortsOfServer> => {
            try {
              return { id: server, name: called, ports: await callPanel('portsList', { path: { server } }) }
            } catch (error) {
              // One that is off does not hide the others.
              if (all && error instanceof ApiError) {
                return { id: server, name: called, ports: [], problem: error.code }
              }
              throw error
            }
          }),
        ),
      [asked, all],
    ),
    { refreshMs: 30_000 },
  )
  useRefreshOn('container', query.reload)

  if (query.error && !query.data) {
    return <DockerUnavailable code={query.error.code} />
  }
  if (!query.data) {
    return <CardSkeleton />
  }
  const clashes = query.data.reduce((sum, server) => sum + clashesIn(server.ports), 0)
  const total = query.data.reduce((sum, server) => sum + server.ports.length, 0)
  const shown = query.data
    .map((server) => ({
      server,
      ports: server.ports.filter((port) => matches(search, String(port.port), String(port.containerPort), port.address, port.protocol, port.container, port.stack)),
    }))
    .filter(({ server, ports }) => ports.length > 0 || (search === '' && (server.problem !== undefined || all)))

  return (
    <>
      <div role="status" className={cx('mb-4 flex items-start gap-3 rounded-xl px-4 py-3 text-sm', clashes > 0 ? 'bg-warn-soft text-warn' : 'bg-ok-soft text-ok')}>
        {clashes > 0 ? <AlertIcon className="mt-0.5 size-4 shrink-0" /> : <CheckIcon className="mt-0.5 size-4 shrink-0" />}
        <div className="min-w-0">
          <p className="font-medium">{clashes > 0 ? t('ports.clashes', { count: clashes }) : t('ports.clear')}</p>
          <p className="text-[13px]">{t(clashes > 0 ? 'ports.clashesBody' : 'ports.clearBody')}</p>
        </div>
      </div>
      {(total > 0 || several) && (
        <Toolbar>
          <SearchField value={search} onChange={setSearch} label={t('ports.search')} />
          {several && (
            <Choices
              label={t('ports.servers')}
              value={scope}
              onChange={setScope}
              options={[
                { value: 'this', label: t('ports.thisServer') },
                { value: 'all', label: t('ports.allServers') },
              ]}
            />
          )}
        </Toolbar>
      )}
      {total === 0 && !all ? (
        <Notice icon={<NetworksIcon />} title={t('ports.empty')} body={t('ports.emptyBody')} />
      ) : shown.length === 0 ? (
        <NoMatches onClear={() => setSearch('')} />
      ) : (
        <div className="flex flex-col gap-4">
          {shown.map(({ server, ports }) => (
            <Card key={server.id} role="group" aria-label={server.name} className="overflow-hidden">
              <div className="flex flex-wrap items-center gap-x-3 gap-y-1 px-5 py-3">
                <h2 className="min-w-0 truncate text-[15px] font-semibold tracking-tight text-ink">{server.name}</h2>
                {server.problem === undefined && <span className="text-[13px] text-muted">{t('ports.count', { count: ports.length })}</span>}
              </div>
              {server.problem !== undefined ? (
                <p className="border-t border-line px-5 py-4 text-sm text-muted">{problem(server.problem)}</p>
              ) : (
                ports.length > 0 && <PortsTable ports={ports} server={server} />
              )}
            </Card>
          ))}
        </div>
      )}
      <p className="mt-4 max-w-3xl text-[13px] text-muted">{t('ports.note')}</p>
    </>
  )
}
