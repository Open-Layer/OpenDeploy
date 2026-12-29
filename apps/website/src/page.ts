// The pages of the website. They are static HTML: the build writes them, and
// GitHub Pages serves them. See docs/adr/0027-website.md.

import { texts, type Locale } from './texts.ts'

/** Where GitHub Pages serves the website. Another place only needs this change. */
export const site = 'https://open-layer.github.io'
export const base = '/OpenDeploy/'
const repository = 'https://github.com/Open-Layer/OpenDeploy'

/** The folder of a language: English is the first one. */
export const folderOf = (locale: Locale) => (locale === 'en' ? '' : `${locale}/`)
/** The address of the installer in a language, which is the one of its messages. */
export const installer = (locale: Locale) => `${site}${base}${folderOf(locale)}install.sh`
export const command = (locale: Locale) => `curl -fsSL ${installer(locale)} | sudo sh`

/** The images of the panel, that apps/web/e2e/website.shots.ts takes. */
export const shots = ['dashboard', 'containers', 'stack', 'catalog'] as const
const width = 1280
const height = 800

const escapes: Record<string, string> = { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;' }
const escape = (text: string) => text.replace(/[&<>"]/g, (found) => escapes[found] ?? found)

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
}
const icon = (name: string) =>
  `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name] ?? ''}</svg>`
const logo =
  '<svg class="logo" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="8"/><path d="M9 21.5h14M16 18V8.5M11.5 13 16 8.5l4.5 4.5"/></svg>'

/** An image of the panel, in the language of the page and in the theme of the visitor. */
function shot(locale: Locale, name: string, alt: string, first = false): string {
  const file = (theme: string) => `${base}shots/${name}-${locale}-${theme}.webp`
  return `<picture>
        <source srcset="${file('dark')}" media="(prefers-color-scheme: dark)">
        <img src="${file('light')}" alt="${escape(alt)}" width="${width}" height="${height}"${first ? ' fetchpriority="high"' : ' loading="lazy"'}>
      </picture>`
}

function commandBox(locale: Locale, text: string, id: string): string {
  const { hero } = texts[locale]
  // Without scripts there is no button, and one click selects the command.
  return `<div class="command">
        <code id="${id}">${escape(text)}</code>
        <button type="button" data-copy="${id}" data-copied="${escape(hero.copied)}" hidden>${escape(hero.copy)}</button>
      </div>`
}

function frame(locale: Locale, title: string, path: string | undefined, main: string): string {
  const t = texts[locale]
  const other: Locale = locale === 'en' ? 'es' : 'en'
  const home = `${base}${folderOf(locale)}`
  const known = path === undefined ? '<meta name="robots" content="noindex">' : `<meta name="description" content="${escape(t.description)}">
  <link rel="canonical" href="${site}${base}${path}">
  <link rel="alternate" hreflang="en" href="${site}${base}">
  <link rel="alternate" hreflang="es" href="${site}${base}es/">
  <link rel="alternate" hreflang="x-default" href="${site}${base}">
  <meta property="og:type" content="website">
  <meta property="og:title" content="${escape(title)}">
  <meta property="og:description" content="${escape(t.description)}">
  <meta property="og:url" content="${site}${base}${path}">
  <meta property="og:image" content="${site}${base}shots/social-${locale}.png">
  <meta name="twitter:card" content="summary_large_image">`
  return `<!doctype html>
<html lang="${locale}">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <meta http-equiv="Content-Security-Policy" content="default-src 'none'; img-src 'self'; style-src 'self'; script-src 'self'; base-uri 'none'; form-action 'none'">
  <meta name="referrer" content="no-referrer">
  <meta name="color-scheme" content="light dark">
  <title>${escape(title)}</title>
  ${known}
  <link rel="icon" href="${base}favicon.svg" type="image/svg+xml">
  <link rel="stylesheet" href="${base}styles.css">
  <script src="${base}copy.js" defer></script>
</head>
<body>
  <a class="skip" href="#main">${escape(t.skip)}</a>
  <header class="top">
    <div class="wide">
      <a class="brand" href="${home}">${logo}OpenDeploy</a>
      <nav aria-label="${escape(t.nav.label)}">
        <a class="section" href="${home}#features">${escape(t.nav.features)}</a>
        <a class="section" href="${home}#install">${escape(t.nav.install)}</a>
        <a class="section" href="${home}#docs">${escape(t.nav.docs)}</a>
        <a href="${repository}">GitHub</a>
        <a href="${base}${folderOf(other)}" hreflang="${other}" lang="${other}" aria-label="${escape(t.nav.languageLabel)}">${escape(t.nav.language)}</a>
      </nav>
    </div>
  </header>
  <main id="main">
${main}
  </main>
  <footer>
    <div class="wide">
      <p>${escape(t.footer.license)} <a href="https://github.com/Open-Layer">${escape(t.footer.by)}</a>.</p>
      <p><a href="${repository}">${escape(t.footer.code)}</a> <a href="${repository}/issues">${escape(t.footer.problems)}</a> <a href="${repository}/blob/main/CHANGELOG.md">${escape(t.footer.changes)}</a></p>
    </div>
  </footer>
</body>
</html>
`
}

export function homePage(locale: Locale): string {
  const t = texts[locale]
  const main = `    <section class="hero wide">
      <h1>${escape(t.hero.title)}</h1>
      <p class="lead">${escape(t.hero.lead)}</p>
      <p class="hidden" id="command-label">${escape(t.hero.command)}</p>
      ${commandBox(locale, command(locale), 'command')}
      <p class="under">${escape(t.hero.under)} <a href="#install">${escape(t.hero.how)}</a>.</p>
      <div class="shot">${shot(locale, 'dashboard', t.hero.image, true)}</div>
    </section>

    <section id="features" class="wide">
      <h2>${escape(t.features.title)}</h2>
      <p class="lead">${escape(t.features.lead)}</p>
      <ul class="cards">
${t.features.items.map(([name = '', title = '', text = '']) => `        <li>${icon(name)}<h3>${escape(title)}</h3><p>${escape(text)}</p></li>`).join('\n')}
      </ul>
    </section>

    <section class="wide">
      <h2>${escape(t.inside.title)}</h2>
      <p class="lead">${escape(t.inside.lead)}</p>
${t.inside.items.map(([name = '', title = '', text = '']) => `      <div class="look">
        <div><h3>${escape(title)}</h3><p>${escape(text)}</p></div>
        <div class="shot">${shot(locale, name, title)}</div>
      </div>`).join('\n')}
    </section>

    <section id="install" class="band">
      <div class="wide">
        <h2>${escape(t.install.title)}</h2>
        <ol class="steps">
${t.install.steps.map(([title = '', text = ''], at) => `          <li><h3>${escape(title)}</h3>${at === 0 ? commandBox(locale, command(locale), 'command-again') : ''}<p>${escape(text)}</p></li>`).join('\n')}
        </ol>
        <div class="halves">
          <div>
            <h3>${escape(t.install.looks.title)}</h3>
            <p>${escape(t.install.looks.lead)}</p>
            <dl>
${t.install.looks.items.map(([title = '', text = '']) => `              <dt>${escape(title)}</dt><dd>${escape(text)}</dd>`).join('\n')}
            </dl>
            <p>${escape(t.install.looks.never)} <a href="${base}${folderOf(locale)}install.sh">${escape(t.install.looks.read)}</a>.</p>
          </div>
          <div>
            <h3>${escape(t.install.needs.title)}</h3>
            <ul class="plain">
${t.install.needs.items.map((text) => `              <li>${escape(text)}</li>`).join('\n')}
            </ul>
            <p>${escape(t.install.looks.only)}</p>
            ${commandBox(locale, `${command(locale)} -s -- --check`, 'command-check')}
            <div class="know">
              <h3>${escape(t.security.title)}</h3>
              <p>${escape(t.security.text)} <a href="${repository}/blob/main/docs/security-audit.md">${escape(t.security.link)}</a>.</p>
            </div>
          </div>
        </div>
      </div>
    </section>

    <section id="docs" class="wide">
      <h2>${escape(t.docs.title)}</h2>
      <p class="lead">${escape(t.docs.lead)}</p>
      <ul class="cards links">
${t.docs.items.map(([path = '', title = '', text = '']) => `        <li><h3><a href="${repository}/blob/main/${path}">${escape(title)}</a></h3><p>${escape(text)}</p></li>`).join('\n')}
      </ul>
    </section>`
  return frame(locale, t.title, folderOf(locale), main)
}

/** The page of an address that does not exist. GitHub Pages has one for the whole website. */
export function missingPage(): string {
  const main = (['en', 'es'] as const)
    .map((locale) => {
      const { title, back } = texts[locale].missing
      return `    <section class="wide missing" lang="${locale}">
      <h1>${escape(title)}</h1>
      <p><a href="${base}${folderOf(locale)}">${escape(back)}</a></p>
    </section>`
    })
    .join('\n')
  return frame('en', `${texts.en.missing.title} · OpenDeploy`, undefined, main)
}
