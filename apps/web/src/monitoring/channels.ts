import type { NotificationChannel, NotificationSettings, User } from '../api/schema.ts'

export const channelsPath = '/notifications'
export const rulesPath = '/notifications/alerts'

export type ChannelKind = NotificationChannel['kind']
export const channelKinds: readonly ChannelKind[] = ['email', 'telegram', 'webhook']

/** The reasons why a message did not go out. The API says them after "notification.". */
export function sendProblem(problem: string): string {
  return `notification.${problem}`
}

/** The usual port of each way to protect the email. */
export const usualPorts = { tls: 465, starttls: 587, none: 25 } as const
export type Security = keyof typeof usualPorts

/** Reads the addresses that a person wrote with commas, spaces or lines. */
export function addressesOf(text: string): string[] {
  return [...new Set(text.split(/[\s,;]+/).filter((address) => address !== ''))]
}

/** Whether a user has an address. The ones of before v1.0.0 can have only a name. */
export function hasEmail(user: Pick<User, 'email'>): boolean {
  return user.email.includes('@')
}

/** Where a way to notify sends, in a few words. */
export function whereOf(kind: ChannelKind, { to, users, chat, chatTitle, url }: NotificationSettings, people: readonly Pick<User, 'id' | 'email'>[]): string {
  switch (kind) {
    case 'email':
      return [...new Set([...people.filter((user) => users?.includes(user.id)).map((user) => user.email), ...(to ?? [])])].join(', ')
    case 'telegram':
      return chatTitle || (chat ?? '')
    case 'webhook':
      // An address of a webhook can have a password after its server.
      return (url ?? '').replace(/^(https?:\/\/[^/?#]+).*$/, '$1')
  }
}
