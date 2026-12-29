// Serves dist as GitHub Pages does, for development: "npm run build && npm run
// preview", and then http://localhost:4321/OpenDeploy/.

import { readFileSync, statSync } from 'node:fs'
import { createServer } from 'node:http'
import path from 'node:path'
import { base } from './html.ts'

const dist = path.join(import.meta.dirname, '..', 'dist')
const types: Record<string, string> = {
  '.html': 'text/html; charset=utf-8',
  '.css': 'text/css; charset=utf-8',
  '.js': 'text/javascript; charset=utf-8',
  '.svg': 'image/svg+xml',
  '.png': 'image/png',
  '.webp': 'image/webp',
  '.sh': 'application/x-sh',
}
const port = Number(process.env.PORT ?? 4321)

createServer((request, response) => {
  const asked = path.posix.normalize(new URL(request.url ?? '/', 'http://localhost').pathname)
  let file = path.join(dist, asked.startsWith(base) ? asked.slice(base.length) : 'missing')
  let status = 200
  try {
    if (statSync(file).isDirectory()) {
      file = path.join(file, 'index.html')
    }
    statSync(file)
  } catch {
    file = path.join(dist, '404.html')
    status = 404
  }
  response.writeHead(status, { 'Content-Type': types[path.extname(file)] ?? 'application/octet-stream' })
  response.end(readFileSync(file))
}).listen(port, '127.0.0.1', () => console.log(`http://localhost:${port}${base}`))
