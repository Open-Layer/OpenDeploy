import { createHash, createHmac, randomBytes } from 'node:crypto'
import { createServer, type IncomingMessage, type Server, type ServerResponse } from 'node:http'
import type { AddressInfo } from 'node:net'
import { gzipSync } from 'node:zlib'

// A server of repositories for the tests. It answers the part of the API of
// Gitea that the panel uses, with the repositories that a test writes, and it
// sends the webhooks as Gitea does.

type Files = Record<string, string>

interface Commit {
  sha: string
  message: string
  at: string
  files: Files
}

interface Hook {
  id: number
  repository: string
  branch: string
  url: string
  secret: string
}

/** Writes some files as an archive of tar, inside of one folder. */
function tar(folder: string, files: Files): Buffer {
  const parts: Buffer[] = []
  for (const [name, text] of Object.entries(files)) {
    const content = Buffer.from(text)
    const header = Buffer.alloc(512)
    header.write(`${folder}/${name}`, 0)
    header.write('0000644\0', 100)
    header.write('0000000\0', 108)
    header.write('0000000\0', 116)
    header.write(`${content.length.toString(8).padStart(11, '0')}\0`, 124)
    header.write('00000000000\0', 136)
    header.write('        ', 148)
    header.write('0', 156)
    header.write('ustar\0', 257)
    header.write('00', 263)
    const sum = header.reduce((total, byte) => total + byte, 0)
    header.write(`${sum.toString(8).padStart(6, '0')}\0 `, 148)
    parts.push(header, content, Buffer.alloc((512 - (content.length % 512)) % 512))
  }
  return Buffer.concat([...parts, Buffer.alloc(1024)])
}

export class FakeGitea {
  readonly token = randomBytes(20).toString('hex')
  address = ''
  /** Whether the token can create webhooks. */
  allowsHooks = true
  readonly hooks: Hook[] = []
  readonly #server: Server
  readonly #branches = new Map<string, Commit[]>()
  #next = 1

  constructor() {
    this.#server = createServer((request, response) => void this.#answer(request, response))
  }

  async start(): Promise<void> {
    await new Promise<void>((resolve) => this.#server.listen(0, '127.0.0.1', resolve))
    this.address = `http://127.0.0.1:${(this.#server.address() as AddressInfo).port}`
  }

  async stop(): Promise<void> {
    this.#server.closeAllConnections()
    await new Promise((resolve) => this.#server.close(resolve))
  }

  /** Adds a commit to a branch, without telling anybody. */
  commit(repository: string, message: string, files: Files, branch = 'main'): string {
    const key = `${repository}#${branch}`
    const history = this.#branches.get(key) ?? []
    const sha = createHash('sha1').update(`${key} ${history.length} ${message}`).digest('hex')
    this.#branches.set(key, [...history, { sha, message, at: new Date().toISOString(), files }])
    return sha
  }

  /** Adds a commit, and tells it to whoever wants to know. Returns the answers of the webhooks. */
  async push(repository: string, message: string, files: Files, branch = 'main'): Promise<number[]> {
    const after = this.commit(repository, message, files, branch)
    const body = JSON.stringify({ ref: `refs/heads/${branch}`, after, repository: { full_name: repository } })
    const interested = this.hooks.filter((hook) => hook.repository === repository && hook.branch === branch)
    return Promise.all(
      interested.map(async ({ url, secret }) => {
        const signature = createHmac('sha256', secret).update(body).digest('hex')
        const answer = await fetch(url, { method: 'POST', body, headers: { 'Content-Type': 'application/json', 'X-Gitea-Event': 'push', 'X-Gitea-Signature': signature } })
        return answer.status
      }),
    )
  }

  #find(repository: string, ref: string): Commit | undefined {
    const last = this.#branches.get(`${repository}#${ref}`)?.at(-1)
    return last ?? [...this.#branches].filter(([key]) => key.startsWith(`${repository}#`)).flatMap(([, history]) => history).find(({ sha }) => sha === ref)
  }

  async #answer(request: IncomingMessage, response: ServerResponse): Promise<void> {
    const chunks: Buffer[] = []
    for await (const chunk of request) {
      chunks.push(chunk as Buffer)
    }
    const send = (status: number, value?: unknown) => {
      response.writeHead(status, { 'Content-Type': 'application/json' })
      response.end(value === undefined ? undefined : JSON.stringify(value))
    }
    const url = new URL(request.url ?? '/', this.address)
    const path = url.pathname.replace(/^\/api\/v1/, '')
    if (request.headers.authorization !== `token ${this.token}`) {
      send(401, { message: 'invalid token' })
      return
    }
    const names = [...new Set([...this.#branches.keys()].map((key) => key.split('#')[0] ?? ''))]
    const describe = (name: string) => ({ full_name: name, description: `The code of ${name}`, private: true, default_branch: 'main', updated_at: new Date().toISOString() })
    if (path === '/user') {
      send(200, { login: 'ana' })
      return
    }
    if (path === '/user/repos') {
      send(200, names.map(describe))
      return
    }
    const [, repository = '', what = '', rest = ''] = /^\/repos\/([^/]+\/[^/]+)(?:\/([^/]+)(?:\/(.*))?)?$/.exec(path) ?? []
    if (!names.includes(repository)) {
      send(404, { message: 'not found' })
      return
    }
    const commit = this.#find(repository, url.searchParams.get('sha') ?? url.searchParams.get('ref') ?? rest.replace(/\.tar\.gz$/, ''))
    const file = decodeURIComponent(rest)
    if (what === '') {
      send(200, describe(repository))
    } else if (what === 'branches' && rest !== '') {
      const last = this.#branches.get(`${repository}#${file}`)?.at(-1)
      send(last ? 200 : 404, last ? { name: file, commit: { id: last.sha } } : { message: 'not found' })
    } else if (what === 'branches') {
      send(200, [...this.#branches.keys()].filter((key) => key.startsWith(`${repository}#`)).map((key) => ({ name: key.split('#')[1] })))
    } else if (what === 'hooks' && !this.allowsHooks) {
      send(403, { message: 'the token cannot do it' })
    } else if (what === 'hooks' && request.method === 'DELETE') {
      this.hooks.splice(this.hooks.findIndex(({ id }) => String(id) === rest), 1)
      response.writeHead(204).end()
    } else if (what === 'hooks') {
      const { branch_filter: branch, config } = JSON.parse(Buffer.concat(chunks).toString()) as { branch_filter: string; config: { url: string; secret: string } }
      const id = this.#next++
      this.hooks.push({ id, repository, branch, url: config.url, secret: config.secret })
      send(201, { id })
    } else if (!commit) {
      send(404, { message: 'not found' })
    } else if (what === 'commits') {
      send(200, [{ sha: commit.sha, commit: { message: commit.message, author: { name: 'Ana' }, committer: { date: commit.at } } }])
    } else if (what === 'archive') {
      response.end(gzipSync(tar(repository.split('/')[1] ?? 'code', commit.files)))
    } else if (what === 'raw') {
      const text = commit.files[file]
      response.writeHead(text === undefined ? 404 : 200).end(text)
    } else if (what === 'contents') {
      const inside = Object.keys(commit.files).filter((name) => file === '' || name.startsWith(`${file}/`)).map((name) => (file === '' ? name : name.slice(file.length + 1)))
      if (inside.length === 0) {
        send(404, { message: 'not found' })
        return
      }
      const entries = new Map(inside.map((name) => [name.split('/')[0] ?? '', name.includes('/') ? 'dir' : 'file']))
      send(200, [...entries].map(([name, type]) => ({ name, type })))
    } else {
      send(404, { message: 'not found' })
    }
  }
}
