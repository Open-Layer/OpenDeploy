// What a user can do on each server, as the form of the users shows it.

import type { ServerRole, User } from '../api/schema.ts'

export interface Access {
  admin: boolean
  /** The role on each server of who is not an administrator. */
  roles: Readonly<Record<number, ServerRole['role']>>
}

export function accessOf({ admin, roles }: Pick<User, 'admin' | 'roles'>): Access {
  return { admin, roles: Object.fromEntries(roles.map(({ server, role }) => [server, role])) }
}

/** The access as the API asks for it. An administrator has no role of a server. */
export function bodyOf({ admin, roles }: Access): { admin: boolean; roles: ServerRole[] } {
  return { admin, roles: admin ? [] : Object.entries(roles).map(([server, role]) => ({ server: Number(server), role })) }
}

export function sameAccess(one: Access, other: Access): boolean {
  const text = (access: Access) => {
    const { admin, roles } = bodyOf(access)
    return JSON.stringify([admin, roles.map(({ server, role }) => [server, role]).sort()])
  }
  return text(one) === text(other)
}

/** Gives a role on a server, or takes it away. */
export function withRole({ roles }: Access, server: number, role: ServerRole['role'] | ''): Access {
  const { [server]: _, ...others } = roles
  return { admin: false, roles: role === '' ? others : { ...others, [server]: role } }
}
