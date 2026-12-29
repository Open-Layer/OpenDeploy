# Brand

The name is **OpenDeploy**, in one word.

[icon.svg](icon.svg) is the logo: an arrow that goes up from a line, over a square.

## Colors

| Use | Light | Dark |
|---|---|---|
| Square of the logo | `#4f46d8` | `oklch(0.74 0.14 277)` |
| Arrow of the logo | `#ffffff` | `oklch(0.18 0.03 277)` |

The file has the light ones. The panel and the website change them with the theme. The rest of the colors are in [`apps/web/src/index.css`](../../apps/web/src/index.css), and the texts use the font of each system.

## Copies

If the logo changes, change these files too:

- `apps/web/public/favicon.svg` and `apps/website/public/favicon.svg`, which are the same file. A test compares them.
- `Logo` in `apps/web/src/components/icons.tsx`, and `logo` in `apps/website/src/page.ts`.
- The images of the website, with `make shots`.
