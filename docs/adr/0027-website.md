# 0027 — The website of the project

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer asked for a public website on GitHub on 2026-12-28, without a decision issue, and chose the address of GitHub over a domain of its own. What the website has, and how it is built, wait for the review of the maintainer.

## Context

Somebody who hears about OpenDeploy needs to know what it is, how it looks and how to install it, without reading a repository. The command that installs it needs an address that people can write. The names that the maintainer wanted were taken.

## Options

- **Astro**, as OpenSMS. It writes static pages, and brings some hundred packages for one page in two languages.
- **Vite and React**, as OpenGPS. They are already in the project, and a script has to turn the components into HTML.
- **A script of Node.js without dependencies.** The page is one function that writes HTML. Node.js runs TypeScript by itself since version 24, which the project already needs.

## Decision

- `apps/website` has one page in English, `/`, and in Spanish, `/es/`. `src/build.ts` writes them, without any package. The types are checked with the compiler of `apps/web`.
- GitHub Pages serves it at `https://open-layer.github.io/OpenDeploy/`. `site` and `base`, in `src/page.ts`, are the only places that know it.
- `install.sh` and `es/install.sh` are copies of `deploy/install.sh`, each one in its language.
- The page asks nothing from other places: no fonts, no analytics and no cookies. Its content security policy only lets it use its own files. The only script copies the command, and the page works without it.
- The colors and the icons are the ones of the panel, and the theme is the one of the system. [ADR 0036](0036-how-the-interface-looks.md) says how the pages look.
- The images show a real panel with an invented server. `make shots` takes them again.
- The guides stay in the repository, in English, and the website links to them.
- The workflow `website.yml` publishes it when something of it changes in `main`.

## Addition of 2026-12-28

The maintainer asked for pages of privacy and terms, more images, a button with the number of stars in the place of the link to GitHub, and a better support. How each one is done waits for the review of the maintainer, and so do the legal texts.

- There are four pages in each language, with the same address: the start, `support/`, `privacy/` and `terms/`. A link of the menu goes to the same page in the other language.
- **The number of stars is written when the website is published.** The browser could ask GitHub for it, and then GitHub would know who reads each page, and the policy of the page would have to let it. The workflow asks for it, and publishes the website again each day. Without an answer, the button has no number.
- The pages of privacy and terms are generic contracts, as the maintainer asked: numbered clauses without technical details, which are in the guides. They change when something of them stops being true.
- When the terms and the license of the software say different things, the license prevails. The terms name no country: the applicable law is the one of the registered address of Grupo EFE, S.A.
- What the support page says about each problem comes from the guides. It sends the problems to the issues of GitHub, and the ones of security to the address of the policy of the organization.
- The images of the gallery show the real panel with invented answers, so they need no Docker. The ones that open larger are links to their file, and the script opens them over the page.

The maintainer also asked for the requirements and the compatibility, which were two lines of the installation. They are two sections of the start, and the menu and the foot of each page go to them.

- They are lists, because the maintainer found them easier to read than cards. The compatibility has three: tested, it should work, and it does not work. **Tested is only what the project has run**, in its tests or by hand. What only the documentation of others says is in the second one.
- The interface had only run in the engine of Chrome. The end-to-end tests can use now the ones of Firefox and Safari too, with `ODTEST_BROWSER`, and they run before each version.

GitHub turns off a workflow with a schedule after 60 days without activity in a public repository. The number of stars stops changing then, until somebody turns it on again.

## Consequences

- A change of the installer in `main` reaches everybody who installs from then on. Its tests run in the pull request.
- With a domain of its own, the commands that people already copied go on: GitHub sends the old address to the new one.
- The images are files of the repository, about 4 MB. A page only downloads the ones that somebody reaches, in one theme.

## Supersedes / Superseded by

None.
