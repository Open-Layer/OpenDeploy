# Website

The public website of OpenDeploy, at <https://open-layer.github.io/OpenDeploy/>. It has one page in English and in Spanish, and the script that installs the panel. See [ADR 0027](../../docs/adr/0027-website.md).

It has no dependencies. From the root of the repository:

```bash
make website
```

It checks the website and writes it in `apps/website/dist`. To see it as GitHub Pages serves it, at `http://localhost:4321/OpenDeploy/`:

```bash
npm --prefix apps/website run preview
```

| File | Content |
|---|---|
| `src/texts.ts` | The texts, in the two languages |
| `src/page.ts` | The pages, and the address of the website |
| `src/build.ts` | What writes them, with a copy of `deploy/install.sh` in each language |
| `public/` | The style, the images and the only script |

The images show a panel with an invented server. `make shots` takes them again, on a disposable machine, with `ODTEST_DOCKER_HOST`.

`.github/workflows/website.yml` publishes it when something of it changes in `main`.
