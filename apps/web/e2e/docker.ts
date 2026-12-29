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
export async function docker<T = unknown>(method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<Answer<T>> {
  const { status, content } = await dockerFiles(method, path, body === undefined ? undefined : Buffer.from(JSON.stringify(body)), { 'Content-Type': 'application/json', ...headers })
  const text = content.toString('utf8')
  let parsed: unknown = text
  try {
    parsed = text === '' ? undefined : JSON.parse(text)
  } catch {
    // Not every answer of Docker is JSON.
  }
  return { status, body: parsed as T }
}

/** Sends a file to the API of the Docker of the run, or receives one. */
export function dockerFiles(method: string, path: string, payload?: Buffer, headers: Record<string, string> = {}): Promise<{ status: number; content: Buffer }> {
  const address = new URL(dockerHost)
  if (address.protocol !== 'unix:') {
    throw new Error(`the tests reach Docker through a socket, and ${dockerHost} is not one`)
  }
  return new Promise((resolve, reject) => {
    const call = request(
      { socketPath: address.pathname, method, path, headers: payload === undefined ? headers : { ...headers, 'Content-Length': payload.length } },
      (response) => {
        const chunks: Buffer[] = []
        response.on('data', (chunk: Buffer) => chunks.push(chunk))
        response.on('end', () => resolve({ status: response.statusCode ?? 0, content: Buffer.concat(chunks) }))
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

/** Deletes the images of rsync that the panel of a run built. Another panel keeps its own. */
export async function forgetCopier(since: number): Promise<void> {
  const filters = encodeURIComponent(JSON.stringify({ reference: ['opendeploy/rsync'] }))
  const { body } = await docker<{ Id: string; Created: number }[]>('GET', `/images/json?filters=${filters}`)
  for (const { Id } of body.filter(({ Created }) => Created >= since)) {
    await docker('DELETE', `/images/${Id}`)
  }
}

/** Creates a container that runs, as another program would. It needs the image of the tests. */
export async function runContainer(name: string, options: { command?: string[]; env?: string[]; binds?: string[]; cpus?: number } = {}): Promise<string> {
  const created = await docker<{ Id: string }>('POST', `/containers/create?name=${name}`, {
    Image: image,
    Cmd: options.command ?? ['sleep', '600'],
    Env: options.env ?? [],
    Labels: testLabels,
    HostConfig: { Init: true, Binds: options.binds ?? [], NanoCpus: (options.cpus ?? 0) * 1e9 },
  })
  if (created.status !== 201) {
    throw new Error(`Docker did not create the container: ${created.status} ${JSON.stringify(created.body)}`)
  }
  await docker('POST', `/containers/${created.body.Id}/start`)
  return created.body.Id
}

/** Runs a command in a container, and returns what it wrote. The answer of Docker has some bytes between the lines. */
export async function runIn(name: string, command: string[]): Promise<string> {
  const created = await docker<{ Id: string }>('POST', `/containers/${name}/exec`, { Cmd: command, AttachStdout: true, AttachStderr: true })
  return String((await docker('POST', `/exec/${created.body.Id}/start`, { Detach: false, Tty: false })).body)
}

/** The labels that Docker Compose writes in what it creates for a project. */
const composeProject = 'com.docker.compose.project'

/** Deletes what the stacks of a run have in Docker, with their data. */
export async function removeStacks(prefix: string): Promise<void> {
  interface Item {
    Id: string
    Name: string
    Labels: Record<string, string> | null
  }
  const ofTheRun = (items: Item[] | null) => (items ?? []).filter((item) => item.Labels?.[composeProject]?.startsWith(prefix))
  const filters = `filters=${encodeURIComponent(JSON.stringify({ label: [composeProject] }))}`
  for (const item of ofTheRun((await docker<Item[]>('GET', `/containers/json?all=1&${filters}`)).body)) {
    await docker('DELETE', `/containers/${item.Id}?force=1&v=1`)
  }
  for (const item of ofTheRun((await docker<Item[]>('GET', `/networks?${filters}`)).body)) {
    await docker('DELETE', `/networks/${item.Id}`)
  }
  for (const item of ofTheRun((await docker<{ Volumes: Item[] | null }>('GET', `/volumes?${filters}`)).body.Volumes)) {
    await docker('DELETE', `/volumes/${item.Name}`)
  }
}

/**
 * Creates what the command of Docker Compose leaves in Docker for a project:
 * a network, a volume, and a container for each service. The services write
 * their name in the volume. It needs the image of the tests.
 */
export async function createProject(name: string, services: string[]): Promise<void> {
  const imageId = (await docker<{ Id: string }>('GET', `/images/${image}/json`)).body.Id
  const labels = (more: Record<string, string>) => ({
    ...testLabels,
    [composeProject]: name,
    'com.docker.compose.version': '5.8.1',
    'com.docker.compose.config-hash': 'a'.repeat(64),
    ...Object.fromEntries(Object.entries(more).map(([key, value]) => [`com.docker.compose.${key}`, value])),
  })
  const created = [
    await docker('POST', '/networks/create', { Name: `${name}_default`, Labels: labels({ network: 'default' }) }),
    await docker('POST', '/volumes/create', { Name: `${name}_data`, Labels: labels({ volume: 'data' }) }),
  ]
  for (const service of services) {
    created.push(
      await docker('POST', `/containers/create?name=${name}-${service}-1`, {
        Image: image,
        Cmd: ['sh', '-c', `echo "written by ${service}" >> /data/history; exec sleep 600`],
        Labels: labels({
          service,
          'container-number': '1',
          oneoff: 'False',
          depends_on: '',
          image: imageId,
          'project.config_files': `/srv/${name}/compose.yaml`,
          'project.working_dir': `/srv/${name}`,
        }),
        HostConfig: { Init: true, Binds: [`${name}_data:/data`], NetworkMode: `${name}_default` },
        NetworkingConfig: { EndpointsConfig: { [`${name}_default`]: { Aliases: [`${name}-${service}-1`, service] } } },
      }),
      await docker('POST', `/containers/${name}-${service}-1/start`),
    )
  }
  const refused = created.find(({ status }) => status >= 300)
  if (refused) {
    throw new Error(`Docker did not create the project: ${refused.status} ${JSON.stringify(refused.body)}`)
  }
}

/** Downloads the image of the tests, if Docker does not have it. */
export async function needImage(): Promise<void> {
  const found = await docker('GET', `/images/${image}/json`)
  if (found.status !== 200) {
    await docker('POST', `/images/create?fromImage=busybox&tag=stable`)
  }
}

/** The registry that the distribution project publishes. */
const registryImage = 'registry:3'

export interface PrivateRegistry {
  /** Where it is, for the Docker of the run. */
  address: string
  username: string
  password: string
}

/**
 * Starts a private registry in the server. Without a file of users, the
 * registry creates one with a random password, and writes it to its log. So
 * each run has its own, and the tests have none.
 */
export async function startRegistry(name: string): Promise<PrivateRegistry> {
  if ((await docker('GET', `/images/${registryImage}/json`)).status !== 200) {
    await docker('POST', '/images/create?fromImage=registry&tag=3')
  }
  const created = await docker<{ Id: string }>('POST', `/containers/create?name=${name}`, {
    Image: registryImage,
    Labels: testLabels,
    Env: ['REGISTRY_AUTH=htpasswd', 'REGISTRY_AUTH_HTPASSWD_REALM=test', 'REGISTRY_AUTH_HTPASSWD_PATH=/tmp/users'],
    ExposedPorts: { '5000/tcp': {} },
    HostConfig: { PortBindings: { '5000/tcp': [{ HostIp: '127.0.0.1' }] } },
  })
  if (created.status !== 201) {
    throw new Error(`Docker did not create the registry: ${created.status} ${JSON.stringify(created.body)}`)
  }
  const id = created.body.Id
  await docker('POST', `/containers/${id}/start`)
  type Ports = { NetworkSettings: { Ports: Record<string, { HostPort: string }[]> } }
  const running = await docker<Ports>('GET', `/containers/${id}/json`)
  const address = `localhost:${running.body.NetworkSettings.Ports['5000/tcp']?.[0]?.HostPort}`
  for (let attempt = 0; attempt < 100; attempt++) {
    const logs = await docker<string>('GET', `/containers/${id}/logs?stdout=1&stderr=1`)
    const [, password] = /password="?([\w-]+)/.exec(String(logs.body)) ?? []
    if (password) {
      const login = await docker('POST', '/auth', { username: 'docker', password, serveraddress: address })
      if (login.status === 200) {
        return { address, username: 'docker', password }
      }
    }
    await new Promise((resolve) => setTimeout(resolve, 200))
  }
  throw new Error('the private registry of the tests does not answer')
}

/** Puts the image of the tests in a private registry with another name, and only there. Returns the name without its tag. */
export async function publishImage(registry: PrivateRegistry, name: string, tag: string): Promise<string> {
  const repository = await pushImage(registry, name, tag)
  await docker('DELETE', `/images/${repository}:${tag}`)
  return repository
}

/** Gives a name to an image, and puts it in a private registry. Returns the name without its tag. */
export async function pushImage({ address, username, password }: PrivateRegistry, name: string, tag: string, from = image): Promise<string> {
  const repository = `${address}/${name}`
  await docker('POST', `/images/${from}/tag?repo=${repository}&tag=${tag}`)
  // Docker wants the alphabet of URLs, and also the padding that "base64url" leaves out.
  const auth = Buffer.from(JSON.stringify({ username, password, serveraddress: address })).toString('base64').replaceAll('+', '-').replaceAll('/', '_')
  const pushed = await docker<string>('POST', `/images/${repository}/push?tag=${tag}`, undefined, { 'X-Registry-Auth': auth })
  if (pushed.status !== 200 || JSON.stringify(pushed.body).includes('errorDetail')) {
    throw new Error(`the registry did not take the image: ${pushed.status} ${JSON.stringify(pushed.body)}`)
  }
  return repository
}

/** Deletes the images that the panel built for the stacks of a run of the tests. */
export async function removeBuilt(run: string): Promise<void> {
  const images = await docker<{ RepoTags: string[] | null }[]>('GET', '/images/json')
  for (const tag of images.body.flatMap(({ RepoTags }) => RepoTags ?? [])) {
    if (tag.startsWith(`opendeploy/${run}`)) {
      await docker('DELETE', `/images/${tag}?force=1`)
    }
  }
}
