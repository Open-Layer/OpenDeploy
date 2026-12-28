// The form of a container. Everything is text while a person writes it, and
// it becomes the configuration of the API when the form is sent.

import type { ContainerConfig, FieldError } from '../api/schema.ts'
import { joinCommand, splitCommand } from '../lib/command.ts'

/** A line of a list of the form. The key tells it apart while it changes. */
export interface Row {
  key: number
}

export interface PairRow extends Row {
  name: string
  value: string
}

export type Protocol = 'tcp' | 'udp' | 'sctp'

export interface PortRow extends Row {
  hostIp: string
  hostPort: string
  containerPort: string
  protocol: Protocol
}

export type MountType = 'volume' | 'bind' | 'tmpfs'

export interface MountRow extends Row {
  type: MountType
  source: string
  target: string
  readOnly: boolean
}

export interface DeviceRow extends Row {
  hostPath: string
  containerPath: string
  permissions: string
}

export interface NetworkRow extends Row {
  name: string
}

export type RestartPolicy = 'no' | 'always' | 'unless-stopped' | 'on-failure'

export interface Draft {
  name: string
  image: string
  command: string
  entrypoint: string
  workingDir: string
  user: string
  hostname: string
  env: PairRow[]
  labels: PairRow[]
  /** The labels that other tools need, as Docker Compose. The form only counts them. */
  toolLabels: Record<string, string>
  ports: PortRow[]
  mounts: MountRow[]
  networks: NetworkRow[]
  restartPolicy: RestartPolicy
  maxRetries: string
  /** In MiB. */
  memory: string
  cpus: string
  tty: boolean
  interactive: boolean
  init: boolean
  readOnlyRootfs: boolean
  privileged: boolean
  capAdd: string
  capDrop: string
  devices: DeviceRow[]
  hostPid: boolean
  hostIpc: boolean
}

let lastKey = 0

export function newKey(): number {
  return ++lastKey
}

const mib = 1024 * 1024

/** Writes a number without the zeros at its end. */
function numberText(value: number | undefined, decimals: number): string {
  return value ? String(Number(value.toFixed(decimals))) : ''
}

function isToolLabel(name: string): boolean {
  return name.startsWith('com.docker.')
}

/** The form for a container that exists, or an empty one. */
export function draftOf(config?: ContainerConfig, network = 'bridge'): Draft {
  const labels = Object.entries(config?.labels ?? {})
  return {
    name: config?.name ?? '',
    image: config?.image ?? '',
    command: joinCommand(config?.command ?? []),
    entrypoint: joinCommand(config?.entrypoint ?? []),
    workingDir: config?.workingDir ?? '',
    user: config?.user ?? '',
    hostname: config?.hostname ?? '',
    env: (config?.env ?? []).map((item) => ({ key: newKey(), name: item.name, value: item.value ?? '' })),
    labels: labels.filter(([name]) => !isToolLabel(name)).map(([name, value]) => ({ key: newKey(), name, value })),
    toolLabels: Object.fromEntries(labels.filter(([name]) => isToolLabel(name))),
    ports: (config?.ports ?? []).map((port) => ({
      key: newKey(),
      hostIp: port.hostIp ?? '',
      hostPort: port.hostPort ? String(port.hostPort) : '',
      containerPort: String(port.containerPort),
      protocol: port.protocol ?? 'tcp',
    })),
    mounts: (config?.mounts ?? []).map((mount) => ({
      key: newKey(),
      type: mount.type,
      source: mount.source ?? '',
      target: mount.target,
      readOnly: mount.readOnly ?? false,
    })),
    networks: (config?.networks ?? [network]).map((name) => ({ key: newKey(), name })),
    restartPolicy: config?.restartPolicy ?? (config ? 'no' : 'unless-stopped'),
    maxRetries: config?.maxRetries ? String(config.maxRetries) : '',
    memory: numberText(config?.memoryBytes === undefined ? undefined : config.memoryBytes / mib, 2),
    cpus: numberText(config?.cpus, 3),
    tty: config?.tty ?? false,
    interactive: config?.interactive ?? false,
    init: config?.init ?? false,
    readOnlyRootfs: config?.readOnlyRootfs ?? false,
    privileged: config?.privileged ?? false,
    capAdd: (config?.capAdd ?? []).join(' '),
    capDrop: (config?.capDrop ?? []).join(' '),
    devices: (config?.devices ?? []).map((device) => ({
      key: newKey(),
      hostPath: device.hostPath,
      containerPath: device.containerPath ?? '',
      permissions: device.permissions ?? 'rwm',
    })),
    hostPid: config?.hostPid ?? false,
    hostIpc: config?.hostIpc ?? false,
  }
}

/** Reads a number that a person wrote, with a point or with a comma. */
function numberOf(text: string): number {
  const clean = text.trim().replace(',', '.')
  return clean === '' ? 0 : /^\d+(\.\d+)?$/.test(clean) ? Number(clean) : Number.NaN
}

function words(text: string): string[] {
  return text.split(/[\s,]+/).filter((word) => word !== '')
}

export interface Result {
  config: ContainerConfig
  /** What is wrong, as the API would say it. The configuration is not complete then. */
  problems: FieldError[]
}

/**
 * Turns the form into the configuration of the API.
 *
 * The lines that are empty do not count. The original is the configuration
 * that the form started from: a number that nobody changed keeps its exact
 * value, because the form shows it with fewer decimals.
 */
export function configOf(draft: Draft, original?: ContainerConfig): Result {
  const problems: FieldError[] = []
  const wrong = (field: string, code: string) => problems.push({ field, code })
  const before = draftOf(original)

  const command = (field: 'command' | 'entrypoint') => {
    const parts = splitCommand(draft[field])
    if (parts === undefined) {
      wrong(field, 'open_quote')
    }
    return parts ?? []
  }
  const number = (field: 'memory' | 'cpus' | 'maxRetries', name: string, kept: number | undefined, scale: number) => {
    if (original && draft[field].trim() === before[field]) {
      return kept ?? 0
    }
    const value = numberOf(draft[field])
    if (Number.isNaN(value)) {
      wrong(name, 'invalid_number')
      return 0
    }
    return field === 'cpus' ? value : Math.round(value * scale)
  }
  const port = (text: string, name: string, empty: 'required' | undefined) => {
    const value = numberOf(text)
    if (text.trim() === '' && empty) {
      wrong(name, empty)
    } else if (!Number.isInteger(value) || value > 65_535) {
      wrong(name, 'invalid_port')
      return 0
    }
    return value
  }

  const env = draft.env.filter((row) => row.name.trim() !== '' || row.value !== '')
  const labels = draft.labels.filter((row) => row.name.trim() !== '' || row.value !== '')
  const ports = draft.ports.filter((row) => row.containerPort.trim() !== '' || row.hostPort.trim() !== '')
  const mounts = draft.mounts.filter((row) => row.source.trim() !== '' || row.target.trim() !== '')
  const devices = draft.devices.filter((row) => row.hostPath.trim() !== '')

  const seenLabels = new Set<string>()
  labels.forEach((row, index) => {
    const name = row.name.trim()
    if (name === '') {
      wrong(`labels[${index}].name`, 'required')
    } else if (seenLabels.has(name)) {
      wrong(`labels[${index}].name`, 'duplicate')
    }
    seenLabels.add(name)
  })

  const config: ContainerConfig = {
    name: draft.name.trim(),
    image: draft.image.trim(),
    command: command('command'),
    entrypoint: command('entrypoint'),
    workingDir: draft.workingDir.trim(),
    user: draft.user.trim(),
    hostname: draft.hostname.trim(),
    env: env.map((row) => ({ name: row.name.trim(), value: row.value })),
    labels: { ...draft.toolLabels, ...Object.fromEntries(labels.map((row) => [row.name.trim(), row.value])) },
    ports: ports.map((row, index) => ({
      hostIp: row.hostIp.trim(),
      hostPort: port(row.hostPort, `ports[${index}].hostPort`, undefined),
      containerPort: port(row.containerPort, `ports[${index}].containerPort`, 'required'),
      protocol: row.protocol,
    })),
    mounts: mounts.map((row) => ({
      type: row.type,
      source: row.type === 'tmpfs' ? '' : row.source.trim(),
      target: row.target.trim(),
      readOnly: row.readOnly,
    })),
    networks: draft.networks.map((row) => row.name.trim()).filter((name) => name !== ''),
    restartPolicy: draft.restartPolicy,
    maxRetries: draft.restartPolicy === 'on-failure' ? number('maxRetries', 'maxRetries', original?.maxRetries, 1) : 0,
    memoryBytes: number('memory', 'memoryBytes', original?.memoryBytes, mib),
    cpus: number('cpus', 'cpus', original?.cpus, 1),
    tty: draft.tty,
    interactive: draft.interactive,
    init: draft.init,
    readOnlyRootfs: draft.readOnlyRootfs,
    privileged: draft.privileged,
    capAdd: words(draft.capAdd),
    capDrop: words(draft.capDrop),
    devices: devices.map((row) => ({
      hostPath: row.hostPath.trim(),
      containerPath: row.containerPath.trim(),
      permissions: row.permissions.trim(),
    })),
    hostPid: draft.hostPid,
    hostIpc: draft.hostIpc,
  }
  return { config, problems }
}

/** The parts of the form, in their order. */
export const sections = ['general', 'env', 'ports', 'mounts', 'networks', 'limits', 'advanced'] as const
export type SectionName = (typeof sections)[number]

const sectionOfField: Record<string, SectionName> = {
  name: 'general',
  image: 'general',
  restartPolicy: 'general',
  maxRetries: 'general',
  env: 'env',
  ports: 'ports',
  mounts: 'mounts',
  networks: 'networks',
  memoryBytes: 'limits',
  cpus: 'limits',
}

/** The part of the form that shows a field of the API, as "ports[0].hostPort". */
export function sectionOf(field: string): SectionName {
  return sectionOfField[/^\w+/.exec(field)?.[0] ?? ''] ?? 'advanced'
}

/** Says whether a form asks for options that give access to the server. */
export function asksForHostAccess(draft: Draft): boolean {
  return (
    draft.privileged ||
    draft.hostPid ||
    draft.hostIpc ||
    words(draft.capAdd).length > 0 ||
    draft.devices.some((row) => row.hostPath.trim() !== '') ||
    draft.mounts.some((row) => row.type === 'bind') ||
    draft.networks.some((row) => row.name === 'host')
  )
}
