import type { ComponentType } from 'react'
import type { Permission } from '../../api/schema.ts'
import type { MessageKey } from '../../i18n/messages.ts'
import {
  ApiIcon,
  CatalogIcon,
  ContainersIcon,
  DashboardIcon,
  ImagesIcon,
  NetworksIcon,
  RegistriesIcon,
  SettingsIcon,
  StacksIcon,
  SystemIcon,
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
  label: MessageKey
  sections: readonly Section[]
}

/** The sections of the panel, in the order of the menu. */
export const navigation: readonly SectionGroup[] = [
  {
    label: 'nav.groups.overview',
    sections: [{ path: '/', label: 'nav.dashboard', icon: DashboardIcon }],
  },
  {
    label: 'nav.groups.docker',
    sections: [
      { path: '/catalog', label: 'nav.catalog', icon: CatalogIcon, permission: 'resources.read' },
      { path: '/stacks', label: 'nav.stacks', icon: StacksIcon, permission: 'resources.read' },
      { path: '/containers', label: 'nav.containers', icon: ContainersIcon, permission: 'resources.read' },
      { path: '/images', label: 'nav.images', icon: ImagesIcon, permission: 'resources.read' },
      { path: '/volumes', label: 'nav.volumes', icon: VolumesIcon, permission: 'resources.read' },
      { path: '/networks', label: 'nav.networks', icon: NetworksIcon, permission: 'resources.read' },
      { path: '/registries', label: 'nav.registries', icon: RegistriesIcon, permission: 'registries.manage' },
      { path: '/system', label: 'nav.system', icon: SystemIcon, permission: 'resources.read' },
    ],
  },
  {
    label: 'nav.groups.administration',
    sections: [
      { path: '/users', label: 'nav.users', icon: UsersIcon, permission: 'users.manage' },
      { path: '/settings', label: 'nav.settings', icon: SettingsIcon },
      { path: '/api-docs', label: 'nav.api', icon: ApiIcon },
    ],
  },
]
