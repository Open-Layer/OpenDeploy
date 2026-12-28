import { docker, testLabels } from './docker.ts'

// The second server of the tests: a container with its own Docker and its own
// SSH, which the panel enters as it would enter any other server. It needs
// privileges, so it only exists on the disposable machine of the run.

const image = 'docker:29-dind'

/** Where the panel of the run finds it. Another machine needs a tunnel to this port. */
export const serverPort = Number(process.env.ODTEST_SERVER_PORT ?? 19822)
export const serverAddress = '127.0.0.1'

const start = [
  'set -e',
  'apk add --no-cache openssh-server >/dev/null',
  'ssh-keygen -A >/dev/null',
  'mkdir -p -m 700 /root/.ssh',
  'echo "$PANEL_KEY" > /root/.ssh/authorized_keys',
  'chmod 600 /root/.ssh/authorized_keys',
  // Alpine closes the forwarding, and Debian and the others do not.
  '/usr/sbin/sshd -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o AllowTcpForwarding=local -o AllowStreamLocalForwarding=local',
  // Without a directory for the certificates, it only listens on its socket.
  'DOCKER_TLS_CERTDIR= exec dockerd-entrypoint.sh dockerd --host=unix:///var/run/docker.sock',
].join('\n')

/** Starts the second server, which lets the key of the panel in. */
export async function startServer(name: string, publicKey: string): Promise<void> {
  if ((await docker('GET', `/images/${image}/json`)).status !== 200) {
    const [from, tag] = image.split(':')
    await docker('POST', `/images/create?fromImage=${from}&tag=${tag}`)
  }
  const created = await docker<{ Id: string }>('POST', `/containers/create?name=${name}`, {
    Image: image,
    Hostname: 'second',
    Entrypoint: ['sh', '-c', start],
    Env: [`PANEL_KEY=${publicKey}`],
    Labels: testLabels,
    ExposedPorts: { '22/tcp': {} },
    HostConfig: { Privileged: true, PortBindings: { '22/tcp': [{ HostIp: '127.0.0.1', HostPort: String(serverPort) }] } },
  })
  if (created.status !== 201) {
    throw new Error(`Docker did not create the second server: ${created.status} ${JSON.stringify(created.body)}`)
  }
  const started = await docker('POST', `/containers/${name}/start`)
  if (started.status !== 204) {
    throw new Error(`the second server did not start: ${started.status} ${JSON.stringify(started.body)}`)
  }
}

/** Cuts the second server, or brings it back, as when its machine turns off. */
export async function power(name: string, on: boolean): Promise<void> {
  await docker('POST', on ? `/containers/${name}/start` : `/containers/${name}/stop?t=1`)
}
