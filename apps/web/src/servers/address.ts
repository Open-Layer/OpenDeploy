// The addresses of the pages about a server. With one server they are short, as
// "/containers". With more, each one says which server it is about, as
// "/servers/2/containers".

import { isWithin } from '../router/match.ts'

/** The start of the addresses that say a server, and the page of all of them. */
export const serversPath = '/servers'

/** The sections of a server. The others are of the whole panel. */
const sections = ['/', '/projects', '/catalog', '/stacks', '/domains', '/containers', '/pods', '/images', '/volumes', '/networks', '/backups', '/sandboxes', '/checks', '/terminal', '/system'] as const

export interface Place {
  /** The server of the address, if it says one. */
  server: number | undefined
  /** The address without the server. */
  path: string
}

/** Reads an address. */
export function placeOf(pathname: string): Place {
  const [, id, rest] = /^\/servers\/(\d{1,15})(\/.*)?$/.exec(pathname) ?? []
  return id === undefined ? { server: undefined, path: pathname } : { server: Number(id), path: rest ?? '/' }
}

/** The section of a server that a path without the server is in, or undefined for a page of the whole panel. */
export function sectionOf(path: string): string | undefined {
  return sections.find((section) => isWithin(section, path))
}

/** The address of a page of a server. */
export function addressOf(server: number, path: string, several: boolean): string {
  return several ? `${serversPath}/${server}${path === '/' ? '' : path}` : path
}

/** Whether an address of a registry is another registry on each server, as localhost. The server checks it too. */
export function isLocalAddress(address: string): boolean {
  const host = address
    .trim()
    .toLowerCase()
    .replace(/^https?:\/\//, '')
    .replace(/\/.*$/, '')
    .replace(/:\d+$/, '')
  if (/^(localhost[46]?(\.localdomain[46]?)?|ip6-(localhost|loopback)|.+\.localhost)$/.test(host) || /^\[(0|::)/.test(host)) {
    return true
  }
  // Systems read a number in many ways: "127.1" and "0" are the server itself too.
  const parts = host.split('.')
  return parts.every((part) => /^(0x[\da-f]*|\d+)$/.test(part)) && (parts.length !== 4 || parts[0] === '127' || parts.some((part) => /^0./.test(part)) || parts[0] === '0')
}

/** Reads the tags that a person wrote with commas. */
export function tagsOf(text: string): string[] {
  return text
    .split(',')
    .map((tag) => tag.trim())
    .filter((tag) => tag !== '')
}

/** Writes an address as the host of a link. One of IPv6 goes between brackets. */
export function hostOf(address: string): string {
  return address.includes(':') ? `[${address}]` : address
}
