import type { GitAccount } from '../api/schema.ts'

/** The programs of a server of repositories. Forgejo is one of Gitea for the panel. */
export type GitKind = GitAccount['kind']

export const kindNames: Record<GitKind, string> = { github: 'GitHub', gitlab: 'GitLab', gitea: 'Gitea' }

/** The servers that most people use, to not have to know their address. */
export const publicServers = [
  { kind: 'github', name: 'GitHub', address: 'https://github.com' },
  { kind: 'gitlab', name: 'GitLab', address: 'https://gitlab.com' },
  { kind: 'gitea', name: 'Codeberg', address: 'https://codeberg.org' },
] as const satisfies readonly { kind: GitKind; name: string; address: string }[]

/** Where a repository is. */
export interface Place {
  kind: GitKind
  address: string
  path: string
}

/** The name of a server for a person: the one of a public one, or its host. */
export function serverName({ address }: Pick<Place, 'address'>): string {
  return publicServers.find((server) => server.address === address)?.name ?? address.replace(/^https?:\/\//, '')
}

/** The page where a person creates an access token. */
export function tokenPage(kind: GitKind, address: string): string {
  const pages: Record<GitKind, string> = {
    github: '/settings/personal-access-tokens/new',
    gitlab: '/-/user_settings/personal_access_tokens',
    gitea: '/user/settings/applications',
  }
  return address + pages[kind]
}

export function repositoryPage({ address, path }: Place): string {
  return `${address}/${path}`
}

export function commitPage(place: Place, hash: string): string {
  return `${repositoryPage(place)}${place.kind === 'gitlab' ? '/-' : ''}/commit/${hash}`
}

/** The page of a repository where a person creates a webhook. */
export function webhookPage(place: Place): string {
  const pages: Record<GitKind, string> = { github: '/settings/hooks/new', gitlab: '/-/hooks', gitea: '/settings/hooks/gitea/new' }
  return repositoryPage(place) + pages[place.kind]
}

/** A hash as people write it. */
export function short(hash: string): string {
  return hash.slice(0, 7)
}
