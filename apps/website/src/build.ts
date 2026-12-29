// Writes the website in dist, without any dependency: "npm run build".

import { cpSync, mkdirSync, readFileSync, rmSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { folderOf } from './html.ts'
import { legal } from './legal.ts'
import { homePage, legalPage, missingPage, supportPage, type Facts } from './page.ts'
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

/** The number of stars that somebody gives to the build. Without one, the button has no number. */
export function starsOf(text = ''): number | undefined {
  return /^\d+$/.test(text) ? Number(text) : undefined
}

/** Writes every file of the website in a folder, which it empties first. */
export function build(folder: string, facts: Facts = {}): void {
  rmSync(folder, { recursive: true, force: true })
  cpSync(path.join(here, 'public'), folder, { recursive: true })
  for (const locale of ['en', 'es'] as const) {
    const at = path.join(folder, folderOf(locale))
    const pages: Record<string, string> = { '': homePage(locale, facts), support: supportPage(locale, facts) }
    for (const name of legal) {
      pages[name] = legalPage(locale, name, facts)
    }
    for (const [name, html] of Object.entries(pages)) {
      mkdirSync(path.join(at, name), { recursive: true })
      writeFileSync(path.join(at, name, 'index.html'), html)
    }
    writeFileSync(path.join(at, 'install.sh'), installIn(locale))
  }
  writeFileSync(path.join(folder, '404.html'), missingPage(facts))
}

if (import.meta.main) {
  build(path.join(here, 'dist'), { stars: starsOf(process.env.STARS) })
  console.log('wrote dist')
}
