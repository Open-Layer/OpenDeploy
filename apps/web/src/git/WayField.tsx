import { SelectField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { builders, wayKey, type Way } from './application.ts'

/** The name of who builds some code, for a person. */
export function builderName(t: (key: MessageKey) => string, builder: string): string {
  const known = builders.find((name) => name === builder)
  // Another one is an image of Buildpacks, which only the API can choose.
  return builder === '' ? t('git.ways.dockerfile') : known ? t(`git.ways.${known}`) : builder
}

interface WayFieldProps {
  ways: readonly Way[]
  value: Way
  onChange: (way: Way) => void
  /** The name of the one without a builder, when it is not the Dockerfile of the folder. */
  other?: string
}

/** Chooses what makes the images of an application. */
export function WayField({ ways, value, onChange, other }: WayFieldProps) {
  const { t } = useI18n()
  const nameOf = ({ file, builder }: Way) => (file !== '' ? t('git.ways.file', { file }) : builder === '' && other ? other : builderName(t, builder))
  return (
    <SelectField
      label={t('git.ways.label')}
      value={wayKey(value)}
      onChange={(key) => onChange(ways.find((way) => wayKey(way) === key) ?? value)}
      options={ways.map((way) => ({ value: wayKey(way), label: nameOf(way) }))}
    />
  )
}
