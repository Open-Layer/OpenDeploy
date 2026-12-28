import { useCallback, type ReactNode } from 'react'
import { useQuery } from '../api/query.ts'
import { InstallForm } from '../catalog/InstallForm.tsx'
import { TemplateForm } from '../catalog/TemplateForm.tsx'
import { AlertIcon, ArrowLeftIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { Link } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { useCanInstall } from './CatalogPage.tsx'
import { NoAccessPage } from './StatusPages.tsx'

function Back() {
  const { t } = useI18n()
  const { to } = useServer()
  return (
    <Link to={to('/catalog')} className="mb-3 inline-flex items-center gap-1.5 rounded text-[13px] text-muted hover:text-ink">
      <ArrowLeftIcon className="size-4" />
      {t('catalog.title')}
    </Link>
  )
}

/** Loads something, and shows it with its title. */
function Loaded<T>({ load, title, children }: { load: () => Promise<T>; title: (data: T) => string; children: (data: T) => ReactNode }) {
  const { t } = useI18n()
  const query = useQuery(load)
  const { data, error } = query
  usePageTitle(data === undefined ? t('catalog.title') : title(data))
  return (
    <>
      <Back />
      {data !== undefined ? (
        children(data)
      ) : error === undefined ? (
        <CardSkeleton />
      ) : error.code === 'template.not_found' || error.code === 'stack.not_found' ? (
        <Notice icon={<AlertIcon />} title={t('catalog.gone.title')} body={t('catalog.gone.body')} />
      ) : error.code === 'engine.unavailable' ? (
        <DockerUnavailable code={error.code} />
      ) : (
        <LoadError error={error} onRetry={query.reload} />
      )}
    </>
  )
}

/** The questions of a template, to install it as a stack. */
export function InstallPage({ id }: { id: string }) {
  const { t } = useI18n()
  const { call } = useServer()
  const installs = useCanInstall()
  const load = useCallback(async () => {
    const [template, stacks, containers] = await Promise.all([call('templatesGet', { path: { id } }), call('stacksList'), call('containersList')])
    return { template, stacks, containers }
  }, [call, id])
  if (!installs) {
    return <NoAccessPage title="nav.catalog" />
  }
  return (
    <Loaded load={load} title={({ template }) => template.name}>
      {({ template, stacks, containers }) => (
        <>
          <PageHeader title={t('catalog.installTitle', { name: template.name })} subtitle={t('catalog.installSubtitle')} />
          <InstallForm template={template} stacks={stacks} containers={containers} />
        </>
      )}
    </Loaded>
  )
}

/** The form for a template that somebody wrote. */
export function EditTemplatePage({ id }: { id: string }) {
  const { t } = useI18n()
  const { can, call } = useServer()
  const load = useCallback(() => call('templatesGet', { path: { id } }), [call, id])
  if (!can('templates.manage')) {
    return <NoAccessPage title="nav.catalog" />
  }
  return (
    <Loaded load={load} title={(template) => template.name}>
      {(template) =>
        template.custom ? (
          <>
            <PageHeader title={t('catalog.editTitle', { name: template.name })} subtitle={t('catalog.editSubtitle')} />
            <TemplateForm id={id} name={template.name} file={template.file} draftKey={id} />
          </>
        ) : (
          <Notice icon={<AlertIcon />} title={t('catalog.readOnly.title')} body={t('catalog.readOnly.body')} />
        )
      }
    </Loaded>
  )
}

/** The form for a new template. It can start from another one, or from a stack. */
export function NewTemplatePage({ from, id = '' }: { from?: string; id?: string }) {
  const { t } = useI18n()
  const { id: server, can, call } = useServer()
  const load = useCallback(async () => {
    if (from === 'template') {
      const { name, file } = await call('templatesGet', { path: { id } })
      return { name: t('catalog.copyName', { name }), file }
    }
    if (from === 'stack') {
      const { last, deployed } = await call('stacksSource', { path: { name: id } })
      return { name: id, file: (deployed ?? last).file }
    }
    return { name: '', file: '' }
  }, [call, from, id, t])
  if (!can('templates.manage')) {
    return <NoAccessPage title="nav.catalog" />
  }
  return (
    <Loaded load={load} title={() => t('catalog.createTitle')}>
      {({ name, file }) => (
        <>
          <PageHeader title={t('catalog.createTitle')} subtitle={t('catalog.createSubtitle')} />
          <TemplateForm name={name} file={file} draftKey={from === 'stack' ? `_new/stack/${server}/${id}` : from ? `_new/${from}/${id}` : '_new'} note={from === 'stack' ? t('catalog.fromStack') : undefined} />
        </>
      )}
    </Loaded>
  )
}
