// The addresses of the pages about a server. With one server they are short, as
// "/containers". With more, each one says which server it is about, as
// "/servers/2/containers".

import { isWithin } from '../router/match.ts'

/** The start of the addresses that say a server, and the page of all of them. */
export const serversPath = '/servers'

/** The sections of a server. The others are of the whole panel. */
const sections = ['/', '/catalog', '/stacks', '/containers', '/images', '/volumes', '/networks', '/system'] as const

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
  return host === 'localhost' || host.endsWith('.localhost') || /^127\.\d+\.\d+\.\d+$/.test(host) || host === '0.0.0.0' || host === '[::1]' || host === '[::]'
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
