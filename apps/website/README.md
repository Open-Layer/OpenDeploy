# Website

The public website of OpenDeploy, at <https://open-layer.github.io/OpenDeploy/>. It has four pages in English and in Spanish, and the script that installs the panel. See [ADR 0027](../../docs/adr/0027-website.md).

It has no dependencies. From the root of the repository:

```bash
make website
```

It checks the website and writes it in `apps/website/dist`. With `STARS=12`, the button of GitHub has that number of stars: the workflow asks GitHub for it. To see it as GitHub Pages serves it, at `http://localhost:4321/OpenDeploy/`:

```bash
npm --prefix apps/website run preview
```

| File | Content |
|---|---|
| `src/texts.ts` | The texts of the start and of the menu, in the two languages |
| `src/requirements.ts` | What the panel needs, and what it works with. A test compares it with the installer and its guide |
| `src/support.ts` | The texts of the support: they come from the guides, and change with them |
| `src/legal.ts` | The texts of privacy and terms, and their date |
| `src/page.ts` | The pages |
| `src/html.ts` | The address of the website, the icons, and what turns a text into HTML |
| `src/build.ts` | What writes them, with a copy of `deploy/install.sh` in each language |
| `public/` | The style, the images and the only script |

The pages of privacy and terms are generic contracts, and have to stay true: when the panel sends something to the project, or the website keeps something, change `src/legal.ts` and its date.

The images show a panel with an invented server. `make shots` takes them again, on a disposable machine, with `ODTEST_DOCKER_HOST`.

`.github/workflows/website.yml` publishes it when something of it changes in `main`, and once a day for the number of stars.
