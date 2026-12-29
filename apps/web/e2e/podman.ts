import { createHash } from 'node:crypto'
import { readFileSync } from 'node:fs'
import { docker, dockerFiles, image, needImage, testLabels } from './docker.ts'
import { onServer, serverPort } from './server.ts'

// A second server with Podman and without Docker. It is the one of the tests of
// internal, from the same file, so the two use the same image.

const recipe = readFileSync(new URL('../../server/internal/remote/remotetest/openssh/podman.Dockerfile', import.meta.url))
const system = `opendeploy-test-podman:debian-13-${createHash('sha256').update(recipe).digest('hex').slice(0, 12)}`

/** The user of the server that has its own Podman, without root. */
export const podmanUser = 'ana'

/** Writes a file as a tar archive. */
function archive(name: string, content: Buffer): Buffer {
  const header = Buffer.alloc(512)
  const write = (at: number, text: string) => header.write(text, at, 'latin1')
  write(0, name)
  write(100, '0000644\0')
  write(108, '0000000\0')
  write(116, '0000000\0')
  write(124, `${content.length.toString(8).padStart(11, '0')}\0`)
  write(136, '00000000000\0')
  write(148, ' '.repeat(8))
  write(156, '0')
  write(257, 'ustar\x0000')
  write(148, `${header.reduce((sum, byte) => sum + byte, 0).toString(8).padStart(6, '0')}\0 `)
  return Buffer.concat([header, content, Buffer.alloc(((512 - (content.length % 512)) % 512) + 1024)])
}

function expectStatus(what: string, answer: { status: number }, ...expected: number[]) {
  if (!expected.includes(answer.status)) {
    throw new Error(`${what}: Docker answered ${answer.status} ${JSON.stringify(answer)}`)
  }
}

/** Runs a command as the user of Podman. */
export function asPodmanUser(name: string, command: string): Promise<string> {
  return onServer(name, `su - ${podmanUser} -c 'export XDG_RUNTIME_DIR=/run/user/1000; ${command}'`)
}

/** Starts a server where a user that is not root has Podman, and lets the key of the panel in as that user. */
export async function startPodman(name: string, publicKey: string): Promise<void> {
  if ((await docker('GET', `/images/${system}/json`)).status !== 200) {
    // Many versions of Docker do not build from an image that they do not have,
    // unless who asks has a session, as the panel does.
    expectStatus('download the system of the server with Podman', await docker('POST', '/images/create?fromImage=debian&tag=13'), 200)
    const query = new URLSearchParams({ t: system, version: '2', buildargs: '{"BASE":"debian:13"}', labels: JSON.stringify(testLabels) })
    const built = await dockerFiles('POST', `/build?${query}`, archive('Dockerfile', recipe), { 'Content-Type': 'application/x-tar' })
    if (built.status !== 200 || built.content.includes('"error"')) {
      throw new Error(`Docker did not build the server with Podman: ${built.content.toString('utf8').slice(-2000)}`)
    }
  }
  expectStatus(
    'create the server with Podman',
    await docker('POST', `/containers/create?name=${name}`, {
      Image: system,
      Hostname: 'second',
      Labels: testLabels,
      ExposedPorts: { '22/tcp': {} },
      HostConfig: {
        Privileged: true,
        CgroupnsMode: 'private',
        // Docker lets everybody use the ports under 1024 of a container, and a server does not.
        Sysctls: { 'net.ipv4.ip_unprivileged_port_start': '1024' },
        Tmpfs: { '/run': '', '/run/lock': '', '/tmp': '' },
        // The files of Podman cannot be over the ones of the container.
        Mounts: ['/var/lib/containers', '/home'].map((Target) => ({ Type: 'volume', Target })),
        PortBindings: { '22/tcp': [{ HostIp: '127.0.0.1', HostPort: String(serverPort) }] },
      },
    }),
    201,
  )
  expectStatus('start the server with Podman', await docker('POST', `/containers/${name}/start`), 204)
  // Docker Hub limits how many images an address downloads, so it asks first a public copy.
  await onServer(name, `printf '[[registry]]\\nlocation = "docker.io"\\n[[registry.mirror]]\\nlocation = "mirror.gcr.io"\\n' > /etc/containers/registries.conf.d/mirror.conf`)
  await onServer(name, `setup "${publicKey}" podman-rootless && systemctl reset-failed ssh && systemctl restart ssh`)

  // Its Podman gets the image of the tests as a file, without another download.
  await needImage()
  const saved = await dockerFiles('GET', `/images/get?names=${encodeURIComponent(image)}`)
  expectStatus('save the image', { status: saved.status }, 200)
  const sent = await dockerFiles('PUT', `/containers/${name}/archive?path=/var/tmp`, archive('image.tar', saved.content), { 'Content-Type': 'application/x-tar' })
  expectStatus('send the image', { status: sent.status }, 200)
  await asPodmanUser(name, 'podman load --quiet --input /var/tmp/image.tar')
}

/** The image of the panel that the tests install in the server with Podman, or empty. */
export const panelImage = process.env.ODTEST_PANEL_IMAGE ?? ''

/** Installs the panel in the Podman of the server, as deploy/README.md says. */
export async function installPanel(name: string): Promise<void> {
  const saved = await dockerFiles('GET', `/images/get?names=${encodeURIComponent(panelImage)}`)
  expectStatus('save the image of the panel', { status: saved.status }, 200)
  const unit = readFileSync(new URL('../../../deploy/opendeploy.container', import.meta.url), 'utf8').replace(/^Image=.*$/m, `Image=${panelImage}`)
  for (const [file, content] of [['panel.tar', saved.content], ['opendeploy.container', Buffer.from(unit)]] as const) {
    const sent = await dockerFiles('PUT', `/containers/${name}/archive?path=/var/tmp`, archive(file, content), { 'Content-Type': 'application/x-tar' })
    expectStatus(`send ${file}`, { status: sent.status }, 200)
  }
  await asPodmanUser(name, 'podman load --quiet --input /var/tmp/panel.tar')
  await asPodmanUser(name, 'mkdir -p ~/.config/containers/systemd && cp /var/tmp/opendeploy.container ~/.config/containers/systemd/')
  // Podman waits for the network, and nothing in this server says that it is there.
  await onServer(name, 'systemctl start network-online.target')
  await asPodmanUser(name, 'systemctl --user daemon-reload && systemctl --user start opendeploy')
  await waitForPanel(name)
}

/** Waits for the panel in the Podman of the server, and says why it did not start. */
export async function waitForPanel(name: string): Promise<void> {
  try {
    await asPodmanUser(name, 'for i in $(seq 100); do podman healthcheck run opendeploy >/dev/null 2>&1 && exit 0; sleep 0.2; done; exit 1')
  } catch {
    throw new Error(`the panel did not start: ${await onServer(name, 'journalctl --no-pager --lines=40 _SYSTEMD_USER_UNIT=opendeploy.service + USER_UNIT=opendeploy.service')}`)
  }
}

/** Asks something to the panel that installPanel left there. */
export async function askPanel<T>(name: string, method: string, path: string, headers: Record<string, string> = {}, body?: unknown): Promise<{ text: string; body: T }> {
  const payload = body === undefined ? '' : JSON.stringify(body)
  // HTTP/1.0 gives the answer in one piece, and closes the connection.
  const lines = [`${method} /api/v1${path} HTTP/1.0`, 'Host: localhost:9700', 'Content-Type: application/json', `Content-Length: ${Buffer.byteLength(payload)}`, ...Object.entries(headers).map(([key, value]) => `${key}: ${value}`)]
  const asked = Buffer.from(`${lines.join('\r\n')}\r\n\r\n${payload}`).toString('base64')
  const text = await onServer(name, `echo ${asked} | base64 -d | openssl s_client -quiet -connect 127.0.0.1:9700 2>/dev/null; true`)
  return { text, body: JSON.parse(text.trim().split(/\r?\n/).at(-1) ?? '') as T }
}
