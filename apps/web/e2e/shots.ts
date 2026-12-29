import type { Page } from '@playwright/test'
import { writeFileSync } from 'node:fs'
import path from 'node:path'

// What the files that take the images of the website share.

export const folder = path.resolve(import.meta.dirname, '../../website/public/shots')

/** The server of the images, in each language. */
export const serverName = { en: 'Production', es: 'Producción' }

/** Writes a picture of the page as WebP, which the browser itself converts, with its width or a smaller one. */
export async function write(page: Page, name: string, width = Infinity): Promise<void> {
  const png = (await page.screenshot({ animations: 'disabled', caret: 'hide' })).toString('base64')
  const blank = await page.context().newPage()
  const webp = await blank.evaluate(
    async ({ data, most }) => {
      const image = new Image()
      image.src = `data:image/png;base64,${data}`
      await image.decode()
      const canvas = document.createElement('canvas')
      const scale = Math.min(1, most / image.width)
      canvas.width = Math.round(image.width * scale)
      canvas.height = Math.round(image.height * scale)
      const context = canvas.getContext('2d')
      if (context) {
        context.imageSmoothingQuality = 'high'
        context.drawImage(image, 0, 0, canvas.width, canvas.height)
      }
      return canvas.toDataURL('image/webp', 0.86).split(',')[1] ?? ''
    },
    // Infinity is not JSON.
    { data: png, most: Math.min(width, 1e6) },
  )
  await blank.close()
  writeFileSync(path.join(folder, `${name}.webp`), Buffer.from(webp, 'base64'))
}
