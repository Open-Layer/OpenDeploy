import { ApiError } from '../api/client.ts'
import type { StackCheck } from '../api/schema.ts'
import { Confirm } from '../components/ui/Confirm.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { Access } from '../stacks/Access.tsx'
import { short } from './providers.ts'

/** Whether the panel asks before it gives a stack access to the server. */
export function needsApproval(error: unknown): boolean {
  return error instanceof ApiError && error.code === 'stack.needs_approval'
}

/** What a request says to accept what a check found, and only that. */
export function acceptance({ access, commit }: StackCheck): { commit?: string; acceptAccess?: boolean } {
  return access.length > 0 && commit ? { commit: commit.hash, acceptAccess: true } : {}
}

interface ApprovalProps {
  check: StackCheck
  onClose: () => void
  /** Deploys what the person accepted. */
  onAccept: () => Promise<void>
}

/** The content of a dialog that says which access the file of a commit gives to its stack. */
export function Approval({ check, onClose, onAccept }: ApprovalProps) {
  const { t } = useI18n()
  return (
    <Confirm
      body={
        <>
          <p>{t('git.deploy.access')}</p>
          {check.commit && (
            <p className="mt-2 break-words text-ink">
              <span className="font-mono text-xs">{short(check.commit.hash)}</span> {check.commit.message}
            </p>
          )}
        </>
      }
      submit={t('git.deploy.accessSubmit')}
      submitting={t('stacks.form.deploying')}
      onClose={onClose}
      onConfirm={onAccept}
    >
      <Access access={check.access} />
    </Confirm>
  )
}
