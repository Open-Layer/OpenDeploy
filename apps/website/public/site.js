// Shows the buttons that copy a command. Without scripts, one click selects it.
for (const button of document.querySelectorAll('button[data-copy]')) {
  const label = button.textContent
  button.hidden = !navigator.clipboard
  button.addEventListener('click', async () => {
    await navigator.clipboard.writeText(document.getElementById(button.dataset.copy).textContent)
    button.textContent = button.dataset.copied
    setTimeout(() => (button.textContent = label), 2000)
  })
}

// Opens an image larger, over the page. Without scripts, its link opens the file.
const larger = document.querySelector('dialog.larger')
if (larger) {
  const links = [...document.querySelectorAll('a[data-larger]')]
  let shown = 0
  const show = (at) => {
    shown = (at + links.length) % links.length
    larger.querySelector('picture')?.remove()
    const picture = links[shown].querySelector('picture').cloneNode(true)
    picture.querySelector('img').loading = 'eager'
    larger.prepend(picture)
  }
  links.forEach((link, at) =>
    link.addEventListener('click', (event) => {
      // With one of these keys, the person asks for another tab.
      if (event.metaKey || event.ctrlKey || event.shiftKey) return
      event.preventDefault()
      show(at)
      larger.showModal()
    }),
  )
  larger.addEventListener('click', (event) => {
    const button = event.target.closest('button')
    if (button?.dataset.go) show(shown + Number(button.dataset.go))
    else if (event.target.tagName !== 'IMG') larger.close()
  })
  larger.addEventListener('keydown', (event) => {
    if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') show(shown + (event.key === 'ArrowLeft' ? -1 : 1))
  })
}

// The menu of the small screens closes when somebody chooses, or does something else.
const menu = document.querySelector('.menu')
addEventListener('click', (event) => {
  if (!menu.contains(event.target) || event.target.closest('a')) menu.open = false
})
addEventListener('keydown', (event) => {
  if (event.key !== 'Escape' || !menu.open) return
  menu.open = false
  menu.querySelector('summary').focus()
})

// The address of a problem opens it.
const open = () => {
  const target = location.hash.length > 1 && document.getElementById(location.hash.slice(1))
  if (target instanceof HTMLDetailsElement) target.open = true
}
addEventListener('hashchange', open)
open()
