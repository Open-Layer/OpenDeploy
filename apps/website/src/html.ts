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
  tested: '<path d="m5 12.5 4.5 4.5L19 7.5"/>',
  expected: '<circle cx="12" cy="12" r="7"/>',
  never: '<path d="m6 6 12 12M18 6 6 18"/>',
  previous: '<path d="m14.5 6-6 6 6 6"/>',
  next: '<path d="m9.5 6 6 6-6 6"/>',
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
