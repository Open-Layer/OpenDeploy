/** Gives the person a file with a text that the page has. */
export function download(name: string, text: string, type: string): void {
  downloadBlob(name, new Blob([text], { type }))
}

/** Gives the person a file. */
export function downloadBlob(name: string, content: Blob): void {
  const link = document.createElement('a')
  link.href = URL.createObjectURL(content)
  link.download = name
  link.click()
  URL.revokeObjectURL(link.href)
}
