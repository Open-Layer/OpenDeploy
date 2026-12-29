// What the pages of the website share: their addresses, their icons, and the text
// with links that becomes HTML.

import type { Block } from './legal.ts'
import { texts, type Locale } from './texts.ts'

/** Where GitHub Pages serves the website. Another place only needs this change. */
export const site = 'https://open-layer.github.io'
export const base = '/OpenDeploy/'
export const repository = 'https://github.com/Open-Layer/OpenDeploy'

/** The folder of a language: English is the first one. */
export const folderOf = (locale: Locale) => (locale === 'en' ? '' : `${locale}/`)
/** The address of the installer in a language, which is the one of its messages. */
export const installer = (locale: Locale) => `${site}${base}${folderOf(locale)}install.sh`
export const command = (locale: Locale) => `curl -fsSL ${installer(locale)} | sudo sh`

const escapes: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }
export const escape = (text: string) => text.replace(/[&<>"]/g, (found) => escapes[found] ?? found)

// The ones of the panel, in apps/web/src/components/icons.tsx.
const icons: Record<string, string> = {
  containers: '<path d="M12 3 20 7.5v9L12 21l-8-4.5v-9L12 3Z"/><path d="m4 7.5 8 4.5 8-4.5"/><path d="M12 12v9"/>',
  catalog: '<path d="M4.5 9.5V18A2.5 2.5 0 0 0 7 20.5h10a2.5 2.5 0 0 0 2.5-2.5V9.5"/><path d="M5.4 3.5h13.2l1.9 4.6a2.8 2.8 0 0 1-5.6 0 2.8 2.8 0 0 1-5.7 0 2.8 2.8 0 0 1-5.7 0l1.9-4.6Z"/><path d="M9.75 20.5v-5h4.5v5"/>',
  git: '<circle cx="7" cy="6" r="2.25"/><circle cx="7" cy="18" r="2.25"/><circle cx="17" cy="8.5" r="2.25"/><path d="M7 8.25v7.5M17 10.75c0 5-10 1.75-10 5"/>',
  stacks: '<rect x="8.25" y="3.5" width="7.5" height="7.5" rx="1.5"/><rect x="3.5" y="13" width="7.5" height="7.5" rx="1.5"/><rect x="13" y="13" width="7.5" height="7.5" rx="1.5"/>',
  domains: '<circle cx="12" cy="12" r="9"/><path d="M3 12h18"/><path d="M12 3c2.5 2.6 3.75 5.6 3.75 9S14.5 18.4 12 21c-2.5-2.6-3.75-5.6-3.75-9S9.5 5.6 12 3Z"/>',
  backups: '<path d="M4.5 4.5v4.25h4.25"/><path d="M4.8 8.75a8.25 8.25 0 1 1-.95 4.5"/><path d="M12 8.25v4l2.75 1.75"/>',
  alerts: '<path d="M6 10a6 6 0 0 1 12 0c0 4.6 1.6 5.6 2 6.5H4c.4-.9 2-1.9 2-6.5Z"/><path d="M10 19.5a2.2 2.2 0 0 0 4 0"/>',
  servers: '<rect x="3.5" y="4.5" width="17" height="6.5" rx="1.5"/><rect x="3.5" y="13" width="17" height="6.5" rx="1.5"/><path d="M7 7.75v.01M7 16.25v.01"/>',
  updates: '<path d="M20 11a8 8 0 0 0-14.2-4.5L4 8.5"/><path d="M4 4v4.5h4.5"/><path d="M4 13a8 8 0 0 0 14.2 4.5l1.8-2"/><path d="M20 20v-4.5h-4.5"/>',
  agents: '<rect x="4.5" y="8" width="15" height="11.5" rx="2.5"/><path d="M12 8V4.5M2.5 12.5v3M21.5 12.5v3M9.5 16.5h5"/><path d="M9 12.2v.1M15 12.2v.1"/>',
  users: '<path d="m12 3 7.5 3v5.5c0 4.5-3 8.2-7.5 9.5-4.5-1.3-7.5-5-7.5-9.5V6L12 3Z"/><path d="m9 12 2 2 4-4"/>',
  podman: '<path d="M12 3.5 19.5 7.75v8.5L12 20.5l-7.5-4.25v-8.5L12 3.5Z"/><circle cx="9.25" cy="12" r="1.5"/><circle cx="14.75" cy="12" r="1.5"/>',
  help: '<circle cx="12" cy="12" r="9"/><path d="M9.4 9.3a2.7 2.7 0 1 1 3.9 2.4c-.9.5-1.3 1-1.3 2"/><path d="M12 16.7v.1"/>',
  report: '<path d="M5.5 4.5h13A1.75 1.75 0 0 1 20.25 6.25v9a1.75 1.75 0 0 1-1.75 1.75H12l-4.25 3.25V17H5.5a1.75 1.75 0 0 1-1.75-1.75v-9A1.75 1.75 0 0 1 5.5 4.5Z"/><path d="M8 9h8M8 12.5h5"/>',
  tested: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
  expected: '<circle cx="12" cy="12" r="7"/>',
  never: '<path d="m6 6 12 12M18 6 6 18"/>',
  menu: '<path d="M4 7h16M4 12h16M4 17h16"/>',
  star: '<path d="m12 3.75 2.5 5.2 5.75.8-4.2 4 1 5.7L12 16.7l-5.05 2.75 1-5.7-4.2-4 5.75-.8L12 3.75Z"/>',
}
export const icon = (name: string) =>
  `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name] ?? ''}</svg>`

/** An address as the texts write it: of a page, of a file of the repository, or of another place. */
export function addressOf(locale: Locale, address: string): string {
  const [, kind, rest = ''] = /^(page|repo|issues):(.*)$/.exec(address) ?? []
  return kind === 'page' ? `${base}${folderOf(locale)}${rest}` : kind === 'repo' ? `${repository}/blob/main/${rest}` : kind === 'issues' ? `${repository}/issues/new/choose` : address
}

/** A text with `code`, **names of the panel** and [links](address), as HTML. */
export const rich = (locale: Locale, text: string) =>
  escape(text)
    .replace(/`([^`]+)`/g, '<code>$1</code>')
    .replace(/\*\*([^*]+)\*\*/g, '<b>$1</b>')
    .replace(/\[([^\]]+)\]\(([^)\s]+)\)/g, (_, words: string, address: string) => `<a href="${addressOf(locale, address)}">${words}</a>`)

/** The paragraphs and the lists of a text. */
export const blocks = (locale: Locale, body: readonly Block[]) =>
  body.map((block) => (typeof block === 'string' ? `<p>${rich(locale, block)}</p>` : `<ul>${block.map((item) => `<li>${rich(locale, item)}</li>`).join('')}</ul>`)).join('\n')

export function commandBox(locale: Locale, text: string, id: string): string {
  const { hero } = texts[locale]
  // Without scripts there is no button, and one click selects the command. An
  // option, as -p, stays in one line.
  return `<div class="command">
        <code id="${id}">${escape(text).replace(/(?<= )--?[\w-]+/g, '<span>$&</span>')}</code>
        <button type="button" data-copy="${id}" data-copied="${escape(hero.copied)}" hidden>${escape(hero.copy)}</button>
      </div>`
}
