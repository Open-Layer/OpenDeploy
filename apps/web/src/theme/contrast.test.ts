import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import path from 'node:path'
import { test } from 'node:test'

// The texts have to be easy to read in both themes: WCAG 2.1 AA asks for a
// contrast of 4.5 between a text and what is behind it.

const css = readFileSync(path.resolve(import.meta.dirname, '../index.css'), 'utf8')

type Color = readonly [lightness: number, chroma: number, hue: number]

/** The colors of a theme, by their role. */
function colorsOf(selector: string): Map<string, Color> {
  const start = css.indexOf(`${selector} {`)
  assert.notEqual(start, -1, `${selector} is not in index.css`)
  const block = css.slice(start, css.indexOf('}', start))
  const found = [...block.matchAll(/--([\w-]+): oklch\(([\d.]+) ([\d.]+) ([\d.]+)\);/g)]
  return new Map(found.map(([, name, l, c, h]) => [name!, [Number(l), Number(c), Number(h)]]))
}

/** The relative luminance of a color in OKLCH. */
function luminance([lightness, chroma, hue]: Color): number {
  const a = chroma * Math.cos((hue * Math.PI) / 180)
  const b = chroma * Math.sin((hue * Math.PI) / 180)
  const l = (lightness + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (lightness - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (lightness - 0.0894841775 * a - 1.291485548 * b) ** 3
  const [red, green, blue] = [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ].map((value) => Math.min(1, Math.max(0, value))) as [number, number, number]
  return 0.2126 * red + 0.7152 * green + 0.0722 * blue
}

function contrast(one: Color, other: Color): number {
  const [low, high] = [luminance(one), luminance(other)].sort((a, b) => a - b) as [number, number]
  return (high + 0.05) / (low + 0.05)
}

const pairs = [
  ...['ink', 'muted', 'faint'].flatMap((text) => ['canvas', 'surface', 'raised'].map((back) => [text, back])),
  ...['accent', 'ok', 'warn', 'danger', 'info'].flatMap((tone) => [`${tone}-soft`, 'canvas', 'surface'].map((back) => [tone, back])),
  ['on-accent', 'accent'],
] as [string, string][]

for (const selector of [':root', '[data-theme="dark"]']) {
  test(`the texts of ${selector} can be read`, () => {
    const colors = colorsOf(selector)
    for (const [text, back] of pairs) {
      const [one, other] = [colors.get(text), colors.get(back)]
      assert.ok(one && other, `${text} or ${back} is not a color of the theme`)
      const ratio = contrast(one, other)
      assert.ok(ratio >= 4.5, `${text} on ${back} has a contrast of ${ratio.toFixed(2)}`)
    }
  })
}
