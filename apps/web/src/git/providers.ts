import type { GitAccount, StackRepository } from '../api/schema.ts'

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

/** The code of a stack that is in a repository. */
export type InRepository = StackRepository & { kind: GitKind }

/** Whether the code of a stack is in a repository, and not one that somebody uploaded. */
export function inRepository(repository: StackRepository): repository is InRepository {
  return repository.kind !== 'upload'
}

/** The name of a server for a person: the one of a public one, or its host. */
export function serverName({ address }: Pick<Place, 'address'>): string {
  return publicServers.find((server) => server.address === address)?.name ?? address.replace(/^https?:\/\//, '')
}

/** The page where a person creates an access token. GitHub fills in what the panel needs, and leaves to the person which repositories the token reaches. */
export function tokenPage(kind: GitKind, address: string): string {
  const pages: Record<GitKind, string> = {
    github: '/settings/personal-access-tokens/new?name=OpenDeploy&contents=read&repository_hooks=write',
    gitlab: '/-/user_settings/personal_access_tokens',
    gitea: '/user/settings/applications',
  }
  return address + pages[kind]
}

/**
 * The page of GitHub for a token that reaches the repositories of a person and
 * of all of its organizations. The other one is only for one of them.
 */
export function wideTokenPage(kind: GitKind, address: string): string | undefined {
  return kind === 'github' ? `${address}/settings/tokens/new?scopes=repo&description=OpenDeploy` : undefined
}

/** The page of GitHub with the tokens of a person, to change which repositories one reaches. */
export function tokensPage(kind: GitKind, address: string): string | undefined {
  return kind === 'github' ? `${address}/settings/personal-access-tokens` : undefined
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

/** The name of an application from the one of the file with its code. */
export function uploadName(file: string): string {
  return file.replace(/\.(zip|tgz|tar\.gz)$/i, '')
}

/** A hash as people write it. */
export function short(hash: string): string {
  return hash.slice(0, 7)
}
