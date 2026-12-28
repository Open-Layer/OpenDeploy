import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { App } from './App.tsx'
import { ToastProvider } from './components/ui/Toast.tsx'
import { browserLocale, I18nProvider } from './i18n/I18nProvider.tsx'
import { loadTexts } from './i18n/messages.ts'
import './index.css'
import { SessionProvider } from './session/SessionProvider.tsx'
import { ThemeProvider } from './theme/ThemeProvider.tsx'

const root = document.getElementById('root')
if (!root) {
  throw new Error('index.html has no element for the application')
}

const locale = browserLocale()
loadTexts(locale).then(
  () => {
    createRoot(root).render(
      <StrictMode>
        <ThemeProvider>
          <I18nProvider first={locale}>
            <ToastProvider>
              <SessionProvider>
                <App />
              </SessionProvider>
            </ToastProvider>
          </I18nProvider>
        </ThemeProvider>
      </StrictMode>,
    )
  },
  // The panel stopped, or it has another version now, whose files have other
  // names. The page of the new one knows them.
  () => setTimeout(() => location.reload(), 3000),
)
