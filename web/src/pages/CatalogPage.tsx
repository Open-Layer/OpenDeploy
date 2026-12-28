import { useCallback, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { TemplateSummary } from '../api/schema.ts'
import { categories, categoryIcons, categoryName, copyPath, DeleteTemplate, downloadTemplate, newTemplatePath, templatePath } from '../catalog/controls.tsx'
import { textIn } from '../catalog/install.ts'
import { CopyIcon, DownloadIcon, MoreIcon, PencilIcon, PlusIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, LinkButton } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { ActionMenu, type Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link, navigate } from '../router/router.tsx'
import { useSession } from '../session/SessionProvider.tsx'

/** Whether the person can see the file of a template and create a stack with it. */
export function useCanInstall(): boolean {
  const { can } = useSession()
  return can('resources.write') && can('secrets.read')
}

function TemplateCard({ template, onDelete }: { template: TemplateSummary; onDelete: () => void }) {
  const { t, locale } = useI18n()
  const { can } = useSession()
  const toast = useToast()
  const installs = useCanInstall()
  const { id, name, website, custom } = template
  const Icon = categoryIcons[template.category]
  const actions: Action[] = []
  if (custom && can('templates.manage')) {
    actions.push({ label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => navigate(templatePath(id, 'edit')) })
  }
  if (can('templates.manage')) {
    actions.push({ label: t('catalog.copy'), icon: <CopyIcon className="size-4" />, onSelect: () => navigate(copyPath('template', id)) })
  }
  if (can('secrets.read')) {
    actions.push({ label: t('catalog.download'), icon: <DownloadIcon className="size-4" />, onSelect: () => void downloadTemplate(template).catch(toast.failure) })
  }
  if (custom && can('templates.manage')) {
    actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: onDelete })
  }
  return (
    <Card role="group" aria-label={name} className="flex h-full flex-col">
      <div className="flex items-start gap-3 pt-4 pr-3 pl-5">
        <span className="flex size-10 shrink-0 items-center justify-center rounded-lg bg-raised text-muted">
          <Icon />
        </span>
        <div className="flex min-h-10 min-w-0 flex-1 flex-wrap items-center gap-x-2 gap-y-1">
          <h3 className="max-w-full truncate text-[15px] font-semibold tracking-tight text-ink" title={name}>
            {installs ? (
              <Link to={templatePath(id)} className="rounded hover:text-accent">
                {name}
              </Link>
            ) : (
              name
            )}
          </h3>
          {custom && <Badge>{t('catalog.custom')}</Badge>}
        </div>
        {actions.length > 0 && (
          <ActionMenu label={t('common.actionsFor', { name })} actions={actions}>
            <MoreIcon />
          </ActionMenu>
        )}
      </div>
      <p className="flex-1 px-5 pt-3 pb-4 text-[13px] break-words text-muted">{textIn(locale, template.description) || t('catalog.noDescription')}</p>
      {(installs || website !== '') && (
        <div className="flex flex-wrap items-center justify-between gap-2 border-t border-line py-2.5 pr-3 pl-5">
          {installs && (
            <Button size="sm" onClick={() => navigate(templatePath(id))} aria-label={t('catalog.installName', { name })}>
              <DownloadIcon className="size-4" />
              {t('catalog.install')}
            </Button>
          )}
          {website !== '' && (
            <LinkButton variant="ghost" size="sm" href={website} aria-label={t('catalog.websiteOf', { name })}>
              {t('catalog.website')}
            </LinkButton>
          )}
        </div>
      )}
    </Card>
  )
}

/** The applications that the panel knows how to install, and the templates of the team. */
export function CatalogPage() {
  const { t, locale } = useI18n()
  const { can } = useSession()
  usePageTitle(t('catalog.title'))
  const list = useQuery(useCallback(() => call('templatesList'), []))
  const [search, setSearch] = useState('')
  const [deleting, setDeleting] = useState<TemplateSummary>()
  const shown = (list.data ?? []).filter((template) => matches(search, template.name, textIn(locale, template.description), t(categoryName(template.category))))
  return (
    <>
      <PageHeader
        title={t('catalog.title')}
        subtitle={t('catalog.subtitle')}
        actions={
          can('templates.manage') && (
            <Button variant="primary" onClick={() => navigate(newTemplatePath)}>
              <PlusIcon className="size-[18px]" />
              {t('catalog.create')}
            </Button>
          )
        }
      />
      {list.error && !list.data ? (
        <LoadError error={list.error} onRetry={list.reload} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('catalog.search')} />
          </Toolbar>
          {shown.length === 0 && <NoMatches onClear={() => setSearch('')} />}
          <div className="flex flex-col gap-7">
            {categories.map((category) => {
              const templates = shown.filter((template) => template.category === category)
              return (
                templates.length > 0 && (
                  <section key={category} aria-labelledby={`category-${category}`}>
                    <h2 id={`category-${category}`} className="mb-3 text-[13px] font-medium text-muted">
                      {t(categoryName(category))}
                    </h2>
                    <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
                      {templates.map((template) => (
                        <li key={template.id}>
                          <TemplateCard template={template} onDelete={() => setDeleting(template)} />
                        </li>
                      ))}
                    </ul>
                  </section>
                )
              )
            })}
          </div>
        </>
      )}
      <Modal open={deleting !== undefined} onClose={() => setDeleting(undefined)} title={t('catalog.delete.title', { name: deleting?.name ?? '' })}>
        {deleting && <DeleteTemplate template={deleting} onClose={() => setDeleting(undefined)} onDone={list.reload} />}
      </Modal>
    </>
  )
}
