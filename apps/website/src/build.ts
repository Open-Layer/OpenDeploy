// Writes the website in dist, without any dependency: "npm run build".

import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { folderOf, homePage, missingPage } from './page.ts'
import type { Locale } from './texts.ts'

const here = path.join(import.meta.dirname, '..')
export const installScript = path.join(here, '..', '..', 'deploy', 'install.sh')

/** The installer, with its messages in a language. */
export function installIn(locale: Locale): string {
  const script = readFileSync(installScript, 'utf8')
  const line = /^language=en$/m
  if (!line.test(script)) {
    throw new Error('deploy/install.sh has no line with its language')
  }
  return script.replace(line, `language=${locale}`)
}

/** Writes every file of the website in a folder, which it empties first. */
export function build(folder: string): void {
  rmSync(folder, { recursive: true, force: true })
  cpSync(path.join(here, 'public'), folder, { recursive: true })
  for (const locale of ['en', 'es'] as const) {
    const at = path.join(folder, folderOf(locale))
    mkdirSync(at, { recursive: true })
    writeFileSync(path.join(at, 'index.html'), homePage(locale))
    writeFileSync(path.join(at, 'install.sh'), installIn(locale))
  }
  writeFileSync(path.join(folder, '404.html'), missingPage())
}

if (import.meta.main) {
  build(path.join(here, 'dist'))
  console.log('wrote dist')
}
