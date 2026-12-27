import { request } from 'node:http'
import { randomBytes } from 'node:crypto'
import { dockerHost } from './support.ts'

// The tests that were asked to use a real Docker prepare it with its own
// API, as another program of the server would. The panel must show what
// happens in Docker, whoever did it.

/** Marks what the tests create. */
export const testLabels = { 'io.opendeploy.test': '1' }

export function testName(): string {
  return `opendeploy-e2e-${randomBytes(4).toString('hex')}`
}

interface Answer<T> {
  status: number
  body: T
}

/** Calls the API of the Docker of the run. */
export function docker<T = unknown>(method: string, path: string, body?: unknown): Promise<Answer<T>> {
  const address = new URL(dockerHost)
  if (address.protocol !== 'unix:') {
    throw new Error(`the tests reach Docker through a socket, and ${dockerHost} is not one`)
  }
  const payload = body === undefined ? undefined : JSON.stringify(body)
  return new Promise((resolve, reject) => {
    const call = request(
      {
        socketPath: address.pathname,
        method,
        path,
        headers: payload === undefined ? {} : { 'Content-Type': 'application/json', 'Content-Length': Buffer.byteLength(payload) },
      },
      (response) => {
        const chunks: Buffer[] = []
        response.on('data', (chunk: Buffer) => chunks.push(chunk))
        response.on('end', () => {
          const text = Buffer.concat(chunks).toString('utf8')
          let parsed: unknown = text
          try {
            parsed = text === '' ? undefined : JSON.parse(text)
          } catch {
            // Not every answer of Docker is JSON.
          }
          resolve({ status: response.statusCode ?? 0, body: parsed as T })
        })
      },
    )
    call.on('error', reject)
    call.end(payload)
  })
}

/** Creates a network that nothing uses, and returns its identifier and its name. */
export async function createNetwork(): Promise<{ id: string; name: string }> {
  const name = testName()
  const created = await docker<{ Id: string }>('POST', '/networks/create', { Name: name, Labels: testLabels })
  if (created.status !== 201) {
    throw new Error(`Docker did not create the network: ${created.status} ${JSON.stringify(created.body)}`)
  }
  return { id: created.body.Id, name }
}

/** Deletes a network, if it is still there. */
export async function removeNetwork(id: string): Promise<void> {
  await docker('DELETE', `/networks/${id}`)
}

/** A small image with a shell. The first test downloads it with the panel. */
export const image = 'busybox:stable'

/** Deletes the containers of a run, whatever their names are by now. */
export async function removeContainers(prefix: string): Promise<void> {
  const list = await docker<{ Id: string; Names: string[] }[]>('GET', '/containers/json?all=1')
  for (const item of list.body) {
    if (item.Names.some((name) => name.startsWith(`/${prefix}`))) {
      await docker('DELETE', `/containers/${item.Id}?force=1&v=1`)
    }
  }
}

/** Deletes the image of the tests, so the panel has to download it. */
export async function forgetImage(): Promise<void> {
  await docker('DELETE', `/images/${image}?force=1`)
}

/** Creates a container that runs, as another program would. It needs the image of the tests. */
export async function runContainer(name: string, options: { command?: string[]; env?: string[]; binds?: string[] } = {}): Promise<string> {
  const created = await docker<{ Id: string }>('POST', `/containers/create?name=${name}`, {
    Image: image,
    Cmd: options.command ?? ['sleep', '600'],
    Env: options.env ?? [],
    Labels: testLabels,
    HostConfig: { Init: true, Binds: options.binds ?? [] },
  })
  if (created.status !== 201) {
    throw new Error(`Docker did not create the container: ${created.status} ${JSON.stringify(created.body)}`)
  }
  await docker('POST', `/containers/${created.body.Id}/start`)
  return created.body.Id
}

/** Downloads the image of the tests, if Docker does not have it. */
export async function needImage(): Promise<void> {
  const found = await docker('GET', `/images/${image}/json`)
  if (found.status !== 200) {
    await docker('POST', `/images/create?fromImage=busybox&tag=stable`)
  }
}
