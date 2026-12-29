import type { ComponentType } from 'react'
import type { Permission, Server } from '../../api/schema.ts'
import type { MessageKey } from '../../i18n/messages.ts'
import {
  AgentsIcon,
  AlertIcon,
  ApiIcon,
  AuditIcon,
  BackupsIcon,
  BellIcon,
  CatalogIcon,
  ContainersIcon,
  DashboardIcon,
  GitIcon,
  GlobeIcon,
  ImagesIcon,
  NetworksIcon,
  PodsIcon,
  ProjectsIcon,
  PulseIcon,
  RegistriesIcon,
  SandboxesIcon,
  ServerIcon,
  SettingsIcon,
  StacksIcon,
  SystemIcon,
  TerminalIcon,
  UsersIcon,
  VolumesIcon,
} from '../icons.tsx'

export interface Section {
  path: string
  label: MessageKey
  icon: ComponentType<{ className?: string }>
  /** What the user needs to see the section. Without it, every user sees it. */
  permission?: Permission
}

export interface SectionGroup {
  /** What tells the group from the others, also in what the browser remembers. */
  id: 'start' | 'server' | 'applications' | 'engine' | 'connections' | 'administration'
  /** The title of the group. The first ones, and the ones under the name of a server, need none. */
  label?: MessageKey
  /** Whether the sections are of a server, or of the whole panel. */
  ofServer: boolean
  sections: readonly Section[]
}

const dashboard: Section = { path: '/', label: 'nav.dashboard', icon: DashboardIcon }
const servers: Section = { path: '/servers', label: 'nav.servers', icon: ServerIcon }
const alerts: Section = { path: '/alerts', label: 'nav.alerts', icon: AlertIcon }
const checks: Section = { path: '/checks', label: 'nav.checks', icon: PulseIcon, permission: 'resources.read' }
/** It has no place in the menu: the dashboard and the list of servers open it. */
const terminal: Section = { path: '/terminal', label: 'nav.terminal', icon: TerminalIcon, permission: 'host.access' }
const system: Section = { path: '/system', label: 'nav.system', icon: SystemIcon, permission: 'resources.read' }

/** Only Podman has pods. */
const pods: Section = { path: '/pods', label: 'nav.pods', icon: PodsIcon, permission: 'resources.read' }

/** What runs on a server, as the people who use it see it. They need its engine. */
const applications: readonly Section[] = [
  { path: '/projects', label: 'nav.projects', icon: ProjectsIcon, permission: 'resources.read' },
  { path: '/stacks', label: 'nav.stacks', icon: StacksIcon, permission: 'resources.read' },
  { path: '/catalog', label: 'nav.catalog', icon: CatalogIcon, permission: 'resources.read' },
  { path: '/domains', label: 'nav.domains', icon: GlobeIcon, permission: 'resources.read' },
  { path: '/backups', label: 'nav.backups', icon: BackupsIcon, permission: 'resources.read' },
  { path: '/sandboxes', label: 'nav.sandboxes', icon: SandboxesIcon, permission: 'sandboxes.use' },
]

const containers: Section = { path: '/containers', label: 'nav.containers', icon: ContainersIcon, permission: 'resources.read' }

/** The other resources of the engine of a server. */
const resources: readonly Section[] = [
  { path: '/images', label: 'nav.images', icon: ImagesIcon, permission: 'resources.read' },
  { path: '/volumes', label: 'nav.volumes', icon: VolumesIcon, permission: 'resources.read' },
  { path: '/networks', label: 'nav.networks', icon: NetworksIcon, permission: 'resources.read' },
]

/** What the panel uses outside of the servers, and what uses the panel. */
const connections: readonly Section[] = [
  { path: '/git', label: 'nav.git', icon: GitIcon, permission: 'git.manage' },
  { path: '/registries', label: 'nav.registries', icon: RegistriesIcon, permission: 'registries.manage' },
  { path: '/notifications', label: 'nav.notifications', icon: BellIcon, permission: 'notifications.manage' },
  { path: '/agents', label: 'nav.agents', icon: AgentsIcon },
  { path: '/api-docs', label: 'nav.api', icon: ApiIcon },
]

const administration: readonly Section[] = [
  { path: '/users', label: 'nav.users', icon: UsersIcon, permission: 'users.manage' },
  { path: '/audit', label: 'nav.audit', icon: AuditIcon, permission: 'audit.read' },
  { path: '/settings', label: 'nav.settings', icon: SettingsIcon },
]

/** The sections of a server. */
export const serverSections: readonly Section[] = [dashboard, checks, terminal, ...applications, containers, pods, ...resources, system]

/** The sections of the whole panel. */
export const panelSections: readonly Section[] = [servers, alerts, ...connections, ...administration]

/**
 * The groups of the menu. With one server, it is in every section without
 * saying it. With more, the menu says which one its sections are about. engine is
 * the one of the server, or nothing when it has none.
 */
export function menuOf(several: boolean, engine: Server['engine'] | undefined): readonly SectionGroup[] {
  const hasEngine = engine !== undefined
  const ofEngine = hasEngine ? [containers, ...(engine === 'podman' ? [pods] : []), ...resources, system] : several ? [] : [system]
  const start: readonly SectionGroup[] = several
    ? [
        { id: 'start', ofServer: false, sections: [servers, alerts] },
        { id: 'server', ofServer: true, sections: [dashboard, checks] },
      ]
    : [{ id: 'start', ofServer: true, sections: [dashboard, alerts, checks] }]
  return [
    ...start,
    { id: 'applications', label: 'nav.groups.applications', ofServer: true, sections: hasEngine ? applications : [] },
    { id: 'engine', label: 'nav.groups.engine', ofServer: true, sections: ofEngine },
    { id: 'connections', label: 'nav.groups.connections', ofServer: false, sections: connections },
    {
      id: 'administration',
      label: 'nav.groups.administration',
      ofServer: false,
      sections: several ? administration : [{ ...servers, permission: 'servers.manage' }, ...administration],
    },
  ]
}
