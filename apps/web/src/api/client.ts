// The requests to the API of the panel. schema.ts, which the declarations of
// the API produce, says what each operation receives and returns.

import { operations, type Operations, type Problem } from './schema.ts'
import { keyHeader, sessionKey } from './sessionKey.ts'

export type OperationName = keyof Operations

/** The operations that answer with events until the client goes away. */
export type StreamName = {
  [Name in OperationName]: (typeof operations)[Name]['kind'] extends 'stream' ? Name : never
}[OperationName]

/** The operations that answer once. */
export type CallName = {
  [Name in OperationName]: (typeof operations)[Name]['kind'] extends 'json' ? Name : never
}[OperationName]

/** The operations that answer with a file. */
export type FileName = {
  [Name in OperationName]: (typeof operations)[Name]['kind'] extends 'file' ? Name : never
}[OperationName]

type Empty = Record<string, never>

/** What an operation needs. The parts that it does not use can be left out. */
export type Input<Name extends OperationName> = (Operations[Name]['path'] extends Empty
  ? { path?: undefined }
  : { path: Operations[Name]['path'] }) &
  (Operations[Name]['query'] extends Empty ? { query?: undefined } : { query?: Operations[Name]['query'] }) &
  (undefined extends Operations[Name]['body'] ? { body?: Operations[Name]['body'] } : { body: Operations[Name]['body'] })

/**
 * What an operation about a server needs, without saying which one. For the
 * other operations it is the same as Input.
 */
export type ServerInput<Name extends OperationName> = Operations[Name]['path'] extends { server: number }
  ? Omit<Input<Name>, 'path'> &
      (keyof Omit<Operations[Name]['path'], 'server'> extends never ? { path?: undefined } : { path: Omit<Operations[Name]['path'], 'server'> })
  : Input<Name>

export type ServerArguments<Name extends OperationName> = object extends ServerInput<Name> ? [input?: ServerInput<Name>] : [input: ServerInput<Name>]

type Arguments<Name extends OperationName> = object extends Input<Name> ? [input?: Input<Name>] : [input: Input<Name>]

export const basePath = '/api/v1'

/** An error that the API explained, or that kept the request from reaching it. */
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly problem: Problem | undefined

  constructor(status: number, code: string, detail: string, problem?: Problem) {
    super(detail)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.problem = problem
  }
}

let sessionEnded: (() => void) | undefined

/**
 * Sets what happens when the API says that the session is over, as showing
 * the login. Only one listener exists: the one of the session.
 */
export function onSessionEnded(listener: (() => void) | undefined): void {
  sessionEnded = listener
}

type Values = Record<string, unknown> | undefined

/** Builds the address of an operation from its parameters. */
export function urlOf(name: OperationName, path: Values, query: Values): string {
  const filled = operations[name].path.replace(/\{(\w+)\}/g, (_, key: string) => {
    const value = path?.[key]
    if (value === undefined || value === null || value === '') {
      throw new Error(`${name} needs the parameter ${key}`)
    }
    return encodeURIComponent(String(value))
  })
  const search = new URLSearchParams()
  for (const [key, value] of Object.entries(query ?? {})) {
    if (value === undefined || value === null || value === '') {
      continue
    }
    for (const item of Array.isArray(value) ? value : [value]) {
      search.append(key, String(item))
    }
  }
  const text = search.toString()
  return basePath + filled + (text === '' ? '' : `?${text}`)
}

/** Prepares a request of an operation, with the key of the session if there is one. */
export function requestOf(name: OperationName, accept: string, body: unknown): RequestInit {
  const headers: Record<string, string> = { Accept: accept }
  const key = sessionKey()
  if (key !== undefined) {
    headers[keyHeader] = key
  }
  const init: RequestInit = { method: operations[name].method, credentials: 'same-origin', headers }
  if (body instanceof Blob) {
    headers['Content-Type'] = 'application/octet-stream'
    init.body = body
  } else if (body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(body)
  }
  return init
}

/** Reads the error of an answer that the API, or something before it, refused. */
export async function problemOf(response: Response): Promise<ApiError> {
  try {
    const problem = (await response.json()) as Problem
    if (typeof problem.code === 'string') {
      return new ApiError(response.status, problem.code, problem.detail ?? problem.title, problem)
    }
  } catch {
    // The answer is not a problem of the API, as the page of a proxy.
  }
  return new ApiError(response.status, 'unknown', response.statusText)
}

type Parts = { path?: Values; query?: Values; body?: unknown }

/** Sends a request, and fails with the error of the API when it refuses. */
async function send(name: OperationName, accept: string, parts: Parts): Promise<Response> {
  let response: Response
  try {
    response = await fetch(urlOf(name, parts.path, parts.query), requestOf(name, accept, parts.body))
  } catch {
    throw new ApiError(0, 'network', 'the panel does not answer')
  }
  if (!response.ok) {
    const error = await problemOf(response)
    if (error.status === 401 && error.code === 'auth.required') {
      sessionEnded?.()
    }
    throw error
  }
  return response
}

/** Calls an operation of the API that answers with a file. */
export async function callFile<Name extends FileName>(name: Name, input: Input<Name>): Promise<Blob> {
  const response = await send(name, 'application/octet-stream, application/problem+json', input as Parts)
  try {
    return await response.blob()
  } catch {
    // The connection ended before the file did.
    throw new ApiError(0, 'network', 'the file is not complete')
  }
}

/** Calls an operation of the API and returns its result. */
export async function call<Name extends CallName>(
  name: Name,
  ...[input]: Arguments<Name>
): Promise<Operations[Name]['result']> {
  const response = await send(name, 'application/json', (input ?? {}) as Parts)
  if (response.status === 204) {
    // The result of an operation without content is void.
    return undefined as unknown as Operations[Name]['result']
  }
  return (await response.json()) as Operations[Name]['result']
}
