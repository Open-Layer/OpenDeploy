import type { ReactNode } from 'react'
import { usePageTitle } from '../../lib/usePageTitle.ts'
import { Logo } from '../icons.tsx'
import { Card } from '../ui/Card.tsx'
import { Preferences } from './Preferences.tsx'

interface AuthLayoutProps {
  title: string
  subtitle?: string
  children: ReactNode
}

/** The frame of the pages that come before a session: one card in the middle. */
export function AuthLayout({ title, subtitle, children }: AuthLayoutProps) {
  usePageTitle(title)
  return (
    <div className="flex min-h-dvh flex-col">
      <header className="flex h-14 items-center justify-end px-3 sm:px-5">
        <Preferences />
      </header>
      <main className="flex flex-1 items-start justify-center px-4 pt-4 pb-16 sm:items-center sm:pt-0">
        <div className="w-full max-w-sm">
          <div className="mb-6 flex flex-col items-center gap-3 text-center">
            <Logo className="size-11" />
            <div>
              <h1 className="text-xl font-semibold tracking-tight text-ink">{title}</h1>
              {subtitle && <p className="mt-1 text-sm text-muted">{subtitle}</p>}
            </div>
          </div>
          <Card className="p-5 sm:p-6">{children}</Card>
        </div>
      </main>
    </div>
  )
}
