// The pages of the website. They are static HTML: the build writes them, and
// GitHub Pages serves them. See docs/adr/0027-website.md.

import { addressOf, base, blocks, command, commandBox, escape, folderOf, icon, repository, rich, site } from './html.ts'
import { documents, updated, type Legal } from './legal.ts'
import { degrees, requirements } from './requirements.ts'
import { commands, support, type Problem } from './support.ts'
import { texts, type Locale } from './texts.ts'

/** What a page says that is not a text. */
export interface Facts {
  /** The stars of the project in GitHub, when the build knows them. */
  stars?: number | undefined
}

/** The images of the panel, that apps/web/e2e/website.shots.ts takes. */
const large = { width: 1280, height: 800 }
/** The smaller ones, and the ones of a phone, that apps/web/e2e/gallery.shots.ts takes. */
const small = { width: 1120, height: 700 }
const phone = { width: 390, height: 780 }

const logo =
  '<svg class="logo" viewBox="0 0 32 32" aria-hidden="true"><rect width="32" height="32" rx="8"/><path d="M9 21.5h14M16 18V8.5M11.5 13 16 8.5l4.5 4.5"/></svg>'

interface Shot {
  name: string
  alt: string
  size: { width: number; height: number }
}

const shotFile = (locale: Locale, name: string, theme: 'light' | 'dark') => `${base}shots/${name}-${locale}-${theme}.webp`

/** An image of the panel, in the language of the page and in the theme of the visitor. */
function shot(locale: Locale, { name, alt, size }: Shot, first = false): string {
  return `<picture>
        <source srcset="${shotFile(locale, name, 'dark')}" media="(prefers-color-scheme: dark)">
        <img src="${shotFile(locale, name, 'light')}" alt="${escape(alt)}" width="${size.width}" height="${size.height}"${first ? ' fetchpriority="high"' : ' loading="lazy"'}>
      </picture>`
}

/** The same one, which opens larger. Without scripts, it is a link to its file. */
const largerShot = (locale: Locale, one: Shot) => `<a class="shot" href="${shotFile(locale, one.name, 'light')}" data-larger>${shot(locale, one)}</a>`

/** The button of the project in GitHub, with its stars. */
function starButton(locale: Locale, { stars }: Facts): string {
  const { nav } = texts[locale]
  const known = stars !== undefined
  const count = known ? new Intl.NumberFormat(locale, { notation: 'compact', maximumFractionDigits: 1 }).format(stars) : ''
  const label = known ? (stars === 1 ? nav.star : nav.stars).replace('{count}', new Intl.NumberFormat(locale).format(stars)) : nav.noStars
  return `<a class="stars" href="${repository}" aria-label="${escape(label)}">${icon('star')}<span>GitHub</span>${known ? `<span class="count">${escape(count)}</span>` : ''}</a>`
}

interface Page {
  title: string
  description?: string
  /** Its address in each language, without the folder of the language. Nothing for the one of what does not exist. */
  at?: string
  main: string
}

function frame(locale: Locale, facts: Facts, { title, description = texts[locale].description, at, main }: Page): string {
  const t = texts[locale]
  const other: Locale = locale === 'en' ? 'es' : 'en'
  const home = `${base}${folderOf(locale)}`
  const known = at === undefined ? '<meta name="robots" content="noindex">' : `<meta name="description" content="${escape(description)}">
  <link rel="canonical" href="${site}${home}${at}">
  <link rel="alternate" hreflang="en" href="${site}${base}${at}">
  <link rel="alternate" hreflang="es" href="${site}${base}es/${at}">
  <link rel="alternate" hreflang="x-default" href="${site}${base}${at}">
  <meta property="og:type" content="website">
  <meta property="og:title" content="${escape(title)}">
  <meta property="og:description" content="${escape(description)}">
  <meta property="og:url" content="${site}${home}${at}">
  <meta property="og:image" content="${site}${base}shots/social-${locale}.png">
  <meta name="twitter:card" content="summary_large_image">`
  const link = (page: string, words: string) =>
    `<a href="${home}${page}"${at !== undefined && page === at ? ' aria-current="page"' : ''}>${escape(words)}</a>`
  const sections = [
    link('#features', t.nav.features),
    link('#requirements', t.nav.requirements),
    link('#compatibility', t.nav.compatibility),
    link('#install', t.nav.install),
    link('#docs', t.nav.docs),
    link('support/', t.nav.support),
  ].join('')
  const language = `<a class="language" href="${base}${folderOf(other)}${at ?? ''}" hreflang="${other}" lang="${other}" aria-label="${escape(t.nav.languageLabel)}">${escape(t.nav.language)}</a>`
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
  <script src="${base}site.js" defer></script>
</head>
<body>
  <a class="skip" href="#main">${escape(t.skip)}</a>
  <header class="top">
    <div class="wide">
      <a class="brand" href="${home}">${logo}OpenDeploy</a>
      <nav aria-label="${escape(t.nav.label)}">
        <div class="sections">${sections}</div>
        ${language}
        ${starButton(locale, facts)}
        <details class="menu">
          <summary aria-label="${escape(t.nav.menu)}">${icon('menu')}</summary>
          <div>${sections}${language}</div>
        </details>
      </nav>
    </div>
  </header>
  <main id="main">
${main}
  </main>
  <footer>
    <div class="wide">
      <p>${escape(t.footer.license)} <a href="https://github.com/Open-Layer">${escape(t.footer.by)}</a>.</p>
      <p>${link('#requirements', t.nav.requirements)} ${link('#compatibility', t.nav.compatibility)} ${link('support/', t.nav.support)} ${link('privacy/', documents[locale].privacy.title)} ${link('terms/', documents[locale].terms.title)} <a href="${repository}">${escape(t.footer.code)}</a> <a href="${repository}/blob/main/CHANGELOG.md">${escape(t.footer.changes)}</a></p>
    </div>
  </footer>
</body>
</html>
`
}

/** The three ways to get help, which the start and the page of support have. */
const helpCards = (locale: Locale, problems: string) => `<ul class="cards links">
${support[locale].ways.map(({ icon: name, title, text, link, to }) => `        <li>${icon(name)}<h3>${escape(title)}</h3><p>${escape(text)}</p><p class="go"><a href="${to === '#problems' ? problems : addressOf(locale, to)}">${escape(link)}</a></p></li>`).join('\n')}
      </ul>`

const guideCards = (locale: Locale) => `<ul class="cards links">
${texts[locale].docs.items.map(([path = '', title = '', text = '']) => `        <li><h3><a href="${repository}/blob/main/${path}">${escape(title)}</a></h3><p>${escape(text)}</p></li>`).join('\n')}
      </ul>`

/** What the panel needs, and what it works with. */
function needsAndFits(locale: Locale): string {
  const { needs, fits } = requirements[locale]
  return `    <section id="requirements" class="band">
      <div class="wide">
        <h2>${escape(needs.title)}</h2>
        <p class="lead">${escape(needs.lead)}</p>
        <div class="lists">
${[needs.always, needs.sometimes].map((list) => `          <div>
            <h3>${escape(list.title)}</h3>
            <ul>
${list.items.map(({ title, text }) => `              <li><b>${escape(title)}:</b> ${rich(locale, text)}</li>`).join('\n')}
            </ul>
          </div>`).join('\n')}
        </div>
      </div>
    </section>

    <section id="compatibility" class="wide">
      <h2>${escape(fits.title)}</h2>
      <p class="lead">${rich(locale, fits.lead)}</p>
      <div class="lists">
${degrees.map((name) => `        <div class="${name}">
          <h3>${icon(name)}${escape(fits[name].title)}</h3>
          <ul>
${fits[name].items.map((text) => `            <li>${escape(text)}</li>`).join('\n')}
          </ul>
        </div>`).join('\n')}
      </div>
    </section>`
}

export function homePage(locale: Locale, facts: Facts = {}): string {
  const t = texts[locale]
  const main = `    <section class="hero wide">
      <h1>${escape(t.hero.title)}</h1>
      <p class="lead">${escape(t.hero.lead)}</p>
      <p class="hidden" id="command-label">${escape(t.hero.command)}</p>
      ${commandBox(locale, command(locale), 'command')}
      <p class="under">${escape(t.hero.under)} <a href="#install">${escape(t.hero.how)}</a> ${escape(t.hero.and)} <a href="#requirements">${escape(t.hero.needs)}</a>.</p>
      <div class="shot">${shot(locale, { name: 'dashboard', alt: t.hero.image, size: large }, true)}</div>
    </section>

    <section id="features" class="wide">
      <h2>${escape(t.features.title)}</h2>
      <p class="lead">${escape(t.features.lead)}</p>
      <ul class="cards">
${t.features.items.map(([name = '', title = '', text = '']) => `        <li>${icon(name)}<h3>${escape(title)}</h3><p>${escape(text)}</p></li>`).join('\n')}
      </ul>
    </section>

    <section id="look" class="wide">
      <h2>${escape(t.inside.title)}</h2>
      <p class="lead">${escape(t.inside.lead)}</p>
${t.inside.items.map(([name = '', title = '', text = '']) => `      <div class="look">
        <div><h3>${escape(title)}</h3><p>${escape(text)}</p></div>
        ${largerShot(locale, { name, alt: title, size: large })}
      </div>`).join('\n')}
      <ul class="gallery">
${t.inside.gallery.map(([name = '', title = '', text = '']) => `        <li>${largerShot(locale, { name, alt: title, size: small })}<h3>${escape(title)}</h3><p>${escape(text)}</p></li>`).join('\n')}
      </ul>
      <div class="phones">
        <div><h3>${escape(t.inside.phone.title)}</h3><p>${escape(t.inside.phone.text)}</p></div>
${t.inside.phone.items.map(([name = '', alt = '']) => `        ${largerShot(locale, { name, alt, size: phone })}`).join('\n')}
      </div>
      <dialog class="larger" aria-label="${escape(t.inside.title)}">
        <button type="button" data-go="-1" aria-label="${escape(t.inside.previous)}">‹</button>
        <button type="button" data-go="1" aria-label="${escape(t.inside.next)}">›</button>
        <button type="button" data-close>${escape(t.inside.close)}</button>
      </dialog>
    </section>

${needsAndFits(locale)}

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
            <h3>${escape(t.install.looks.only)}</h3>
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
      ${guideCards(locale)}
    </section>

    <section id="support" class="band">
      <div class="wide">
        <h2>${escape(t.help.title)}</h2>
        <p class="lead">${escape(t.help.lead)}</p>
        ${helpCards(locale, `${base}${folderOf(locale)}support/#problems`)}
      </div>
    </section>`
  return frame(locale, facts, { title: t.title, at: '', main })
}

/** The page of privacy, or the one of terms. */
export function legalPage(locale: Locale, name: Legal, facts: Facts = {}): string {
  const { title, description, lead, short, sections } = documents[locale][name]
  const { legal: words } = texts[locale]
  const date = new Intl.DateTimeFormat(locale, { dateStyle: 'long', timeZone: 'UTC' }).format(new Date(updated))
  const main = `    <article class="wide document">
      <header>
        <h1>${escape(title)}</h1>
        <p class="lead">${escape(lead)}</p>
        <p class="date">${escape(words.updated)} <time datetime="${updated}">${escape(date)}</time></p>
      </header>
      <nav class="contents" aria-label="${escape(words.contents)}">
        <ol>
${sections.map((section) => `          <li><a href="#${section.id}">${escape(section.title)}</a></li>`).join('\n')}
        </ol>
      </nav>
      <div class="prose">
        <div class="short">
          <h2>${escape(words.short)}</h2>
          <ul>${short.map((text) => `<li>${escape(text)}</li>`).join('')}</ul>
        </div>
${sections.map((section) => `        <section id="${section.id}">
          <h2>${escape(section.title)}</h2>
          ${blocks(locale, section.body)}
        </section>`).join('\n')}
      </div>
    </article>`
  return frame(locale, facts, { title: `${title} · OpenDeploy`, description, at: `${name}/`, main })
}

function problemOf(locale: Locale, { id, title, body, command: name, after }: Problem): string {
  return `          <details id="${id}">
            <summary>${escape(title)}</summary>
            <div>
              ${blocks(locale, body)}
              ${name ? commandBox(locale, commands[name], `command-${id}`) : ''}
              ${after ? blocks(locale, [after]) : ''}
            </div>
          </details>`
}

export function supportPage(locale: Locale, facts: Facts = {}): string {
  const t = support[locale]
  const list = ({ title, items }: { title: string; items: readonly string[] }, name: string) =>
    `<div class="${name}"><h3>${escape(title)}</h3><ul>${items.map((text) => `<li>${escape(text)}</li>`).join('')}</ul></div>`
  const main = `    <section class="wide opening">
      <h1>${escape(t.title)}</h1>
      <p class="lead">${escape(t.lead)}</p>
      ${helpCards(locale, '#problems')}
    </section>

    <section id="problems" class="band">
      <div class="wide">
        <h2>${escape(t.problems.title)}</h2>
        <p class="lead">${escape(t.problems.lead)}</p>
        <div class="problems">
${t.problems.groups.map(({ title, items }) => `          <h3>${escape(title)}</h3>
${items.map((one) => problemOf(locale, one)).join('\n')}`).join('\n')}
          <p class="under">${rich(locale, t.podman)}</p>
        </div>
      </div>
    </section>

    <section id="tell" class="wide">
      <h2>${escape(t.tell.title)}</h2>
      <p class="lead">${escape(t.tell.lead)}</p>
      <div class="tell">
        ${list(t.tell.send, 'send')}
        ${list(t.tell.never, 'never')}
      </div>
      ${commandBox(locale, commands.state, 'command-state')}
      ${commandBox(locale, commands.log, 'command-log')}
      <div class="know">
        <h3>${escape(t.who.title)}</h3>
        <p>${rich(locale, t.who.text)}</p>
      </div>
    </section>

    <section id="guides" class="band">
      <div class="wide">
        <h2>${escape(t.guides.title)}</h2>
        <p class="lead">${escape(t.guides.lead)}</p>
        ${guideCards(locale)}
      </div>
    </section>`
  return frame(locale, facts, { title: `${t.title} · OpenDeploy`, description: t.description, at: 'support/', main })
}

/** The page of an address that does not exist. GitHub Pages has one for the whole website. */
export function missingPage(facts: Facts = {}): string {
  const main = (['en', 'es'] as const)
    .map((locale) => {
      const { title, back } = texts[locale].missing
      return `    <section class="wide missing" lang="${locale}">
      <h1>${escape(title)}</h1>
      <p><a href="${base}${folderOf(locale)}">${escape(back)}</a></p>
    </section>`
    })
    .join('\n')
  return frame('en', facts, { title: `${texts.en.missing.title} · OpenDeploy`, main })
}
