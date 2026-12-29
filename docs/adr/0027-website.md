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
- The colors and the icons are the ones of the panel, and the theme is the one of the system.
- The images show a real panel with an invented server. `make shots` takes them again.
- The guides stay in the repository, in English, and the website links to them.
- The workflow `website.yml` publishes it when something of it changes in `main`.

## Consequences

- A change of the installer in `main` reaches everybody who installs from then on. Its tests run in the pull request.
- With a domain of its own, the commands that people already copied go on: GitHub sends the old address to the new one.
- The images are files of the repository, about 2 MB.

## Supersedes / Superseded by

None.
