// Sets the theme before the page is drawn, so a dark panel does not flash
// white while it loads. src/theme/theme.ts has the same rules.
(function () {
  var choice = 'system'
  try {
    choice = localStorage.getItem('opendeploy.theme') || 'system'
  } catch (error) {
    // The browser does not allow storage. The theme of the system applies.
  }
  var dark = choice === 'dark' || (choice !== 'light' && matchMedia('(prefers-color-scheme: dark)').matches)
  document.documentElement.dataset.theme = dark ? 'dark' : 'light'
})()
