import type { ComponentType } from 'react'
import { call } from '../api/client.ts'
import type { TemplateSummary } from '../api/schema.ts'
import { CatalogIcon, ChartIcon, GlobeIcon, ToolsIcon, VolumesIcon } from '../components/icons.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { download } from '../lib/download.ts'
import { buildPath } from '../router/match.ts'
import { stackNameFrom } from './install.ts'

/** The address of the page that installs a template, or of the one that changes it. */
export function templatePath(id: string, tab?: 'edit'): string {
  return tab ? buildPath('/catalog/:id/edit', { id }) : buildPath('/catalog/:id', { id })
}

/** The address of the form for a new template. No template can have this name. */
export const newTemplatePath = '/catalog/_new'

/** The address of the form for a template that starts from another one, or from a stack. */
export function copyPath(from: 'template' | 'stack', id: string): string {
  return buildPath(`${newTemplatePath}/:from/:id`, { from, id })
}

export type Category = TemplateSummary['category']

/** The categories, in the order of the page. */
export const categories: readonly Category[] = ['web', 'data', 'database', 'tools', 'other']

/** The text with the name of a category. */
export function categoryName(category: Category): MessageKey {
  return `catalog.categories.${category === 'other' ? 'others' : category}`
}

export const categoryIcons: Record<Category, ComponentType<{ className?: string }>> = {
  web: GlobeIcon,
  data: ChartIcon,
  database: VolumesIcon,
  tools: ToolsIcon,
  other: CatalogIcon,
}

/** Gives the person the file of a template. */
export async function downloadTemplate({ id, name }: Pick<TemplateSummary, 'id' | 'name'>): Promise<void> {
  const { file } = await call('templatesGet', { path: { id } })
  download(`${stackNameFrom(name, new Set())}.yaml`, file, 'application/yaml')
}

interface DeleteTemplateProps {
  template: Pick<TemplateSummary, 'id' | 'name'>
  onClose: () => void
  onDone: () => void
}

/** The content of the dialog that asks before deleting a template. */
export function DeleteTemplate({ template: { id, name }, onClose, onDone }: DeleteTemplateProps) {
  const { t } = useI18n()
  const toast = useToast()
  return (
    <Confirm
      body={t('catalog.delete.body')}
      submit={t('catalog.delete.submit')}
      submitting={t('common.deleting')}
      onClose={onClose}
      onConfirm={async () => {
        await call('templatesDelete', { path: { id } })
        toast.success(t('catalog.delete.done', { name }))
        onDone()
      }}
    />
  )
}
