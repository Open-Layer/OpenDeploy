import { docker, testLabels } from './docker.ts'

// The second server of the tests: a container with its own SSH and its own
// Docker, which the panel enters as it would enter any other server. It needs
// privileges, so it only exists on the disposable machine of the run.

const image = 'docker:29-dind'

/** Where the panel of the run finds it. Another machine needs a tunnel to this port. */
export const serverPort = Number(process.env.ODTEST_SERVER_PORT ?? 19822)
export const serverAddress = '127.0.0.1'

// Alpine closes the forwarding, and Debian and the others do not.
const startSSH = '/usr/sbin/sshd -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o AllowTcpForwarding=local -o AllowStreamLocalForwarding=local'
// The terminal of a command closes when it ends, and with it a program that did
// not leave it yet. SSH left it when it listens, so the command waits for that.
const startSSHNow = `${startSSH}; for i in $(seq 50); do netstat -ltn | grep -q ':22 ' && exit 0; sleep 0.1; done; echo 'SSH does not listen'; exit 1`
// Without a directory for the certificates, it only listens on its socket.
const startDocker = 'DOCKER_TLS_CERTDIR= exec dockerd-entrypoint.sh dockerd --host=unix:///var/run/docker.sock >/var/log/docker.log 2>&1'

const start = `set -e
if [ ! -d /later ]; then
  apk add --no-cache openssh-server >/dev/null
  ssh-keygen -A >/dev/null
  mkdir -p -m 700 /root/.ssh
  echo "$PANEL_KEY" > /root/.ssh/authorized_keys
  chmod 600 /root/.ssh/authorized_keys
  mkdir /later
  mv /usr/local/bin/docker /usr/local/bin/dockerd /later/
fi
if [ -e /usr/local/bin/dockerd ]; then (${startDocker}) & fi
${startSSH}
exec sleep 3600`

/** Starts the second server, which lets the key of the panel in. It has no Docker until installDocker. */
export async function startServer(name: string, publicKey: string, hostname = 'second'): Promise<void> {
  if ((await docker('GET', `/images/${image}/json`)).status !== 200) {
    const [from, tag] = image.split(':')
    await docker('POST', `/images/create?fromImage=${from}&tag=${tag}`)
  }
  const created = await docker<{ Id: string }>('POST', `/containers/create?name=${name}`, {
    Image: image,
    Hostname: hostname,
    Entrypoint: ['sh', '-c', start],
    Env: [`PANEL_KEY=${publicKey}`],
    Labels: testLabels,
    ExposedPorts: { '22/tcp': {} },
    HostConfig: { Init: true, Privileged: true, PortBindings: { '22/tcp': [{ HostIp: '127.0.0.1', HostPort: String(serverPort) }] } },
  })
  if (created.status !== 201) {
    throw new Error(`Docker did not create the second server: ${created.status} ${JSON.stringify(created.body)}`)
  }
  const started = await docker('POST', `/containers/${name}/start`)
  if (started.status !== 204) {
    throw new Error(`the second server did not start: ${started.status} ${JSON.stringify(started.body)}`)
  }
}

/** Runs something on the second server, as the person who has it would. Returns what it says. */
export async function onServer(name: string, command: string, wait = true): Promise<string> {
  const created = await docker<{ Id: string }>('POST', `/containers/${name}/exec`, { AttachStdout: wait, AttachStderr: wait, Tty: true, Cmd: ['sh', '-c', command] })
  const started = await docker<string>('POST', `/exec/${created.body.Id}/start`, { Detach: !wait, Tty: true })
  if (!wait) {
    return ''
  }
  const ended = await docker<{ ExitCode: number }>('GET', `/exec/${created.body.Id}/json`)
  if (ended.body.ExitCode !== 0) {
    throw new Error(`the second server did not run ${command}: ${JSON.stringify(started.body)}`)
  }
  return String(started.body ?? '')
}

/** Installs Docker on the second server, and starts it. */
export async function installDocker(name: string): Promise<void> {
  await onServer(name, 'mv /later/* /usr/local/bin/')
  await onServer(name, startDocker, false)
}

/** Cuts the connections of SSH, or lets them in again. What runs on the server goes on. */
export async function connections(name: string, on: boolean): Promise<void> {
  await onServer(name, on ? startSSHNow : 'pkill sshd')
}

/** Gives the second server another key, as when somebody installs it again. */
export async function renewServer(name: string): Promise<void> {
  await onServer(name, `rm /etc/ssh/ssh_host_*; ssh-keygen -A >/dev/null; pkill sshd; sleep 0.2; ${startSSHNow}`)
}

/** The names of the containers that the Docker of the second server has. */
export async function containersOf(name: string): Promise<string[]> {
  return (await onServer(name, 'docker ps --all --format "{{.Names}}"')).split(/\s+/).filter(Boolean).sort()
}
