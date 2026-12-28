// The key of the session.
//
// A session has two halves. The cookie is one, and the browser sends it to
// every port of the server, where other applications can be. The key is the
// other one, and only the pages of the panel have it: a browser keeps what each
// port stores apart. The server refuses one without the other.

import { readStored, removeStored, writeStored } from '../lib/storage.ts'

const storageKey = 'opendeploy.session-key'

/** For a browser that forbids storage: it lasts until the page closes. */
let inMemory: string | undefined

/** The header of each request that has the key. */
export const keyHeader = 'OpenDeploy-Session-Key'

/**
 * Returns the key of the session of this browser, if it has one. It asks the
 * storage every time, because another tab can have started another session.
 */
export function sessionKey(): string | undefined {
  return readStored(storageKey) ?? inMemory
}

export function keepSessionKey(key: string): void {
  inMemory = key
  writeStored(storageKey, key)
}

export function forgetSessionKey(): void {
  inMemory = undefined
  removeStored(storageKey)
}

/**
 * What a WebSocket offers to the server. A page cannot add headers to one, so
 * the key is among its protocols.
 */
export function socketProtocols(): string[] {
  const key = sessionKey()
  return key === undefined ? ['opendeploy.terminal'] : ['opendeploy.terminal', `opendeploy.key.${key}`]
}
