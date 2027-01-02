import { useCallback, useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { CreatedToken, NewAccessToken, Token, User } from '../api/schema.ts'
import { PlusIcon, TrashIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { Section } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { CopyButton } from '../components/ui/CopyButton.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDate, formatDateTime } from '../lib/format.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServers } from '../servers/ServersProvider.tsx'
import { useSession } from '../session/SessionProvider.tsx'

type Scope = NewAccessToken['scope']

const everyScope: readonly Scope[] = ['viewer', 'operator', 'sandboxes', 'all']

/** The ones that are good for an agent, from the most useful one. */
export const agentScopes: readonly Scope[] = ['operator', 'sandboxes', 'viewer']

/** How long a token can live, in days. Zero does not end. */
const lives = [30, 90, 365, 0] as const

interface TokenListProps {
  tokens: readonly Token[]
  onDelete: (token: Token) => void
}

function TokenList({ tokens, onDelete }: TokenListProps) {
  const { t, locale } = useI18n()
  const { list, several, nameOf } = useServers()
  const serverOf = (id: number) => {
    const found = list.find((server) => server.id === id)
    return found ? nameOf(found) : ''
  }
  return (
    <ul className="divide-y divide-line rounded-lg border border-line">
      {tokens.map((token) => (
        <li key={token.id} className="flex items-start gap-3 py-3 pr-2 pl-4">
          <div className="flex min-w-0 flex-1 flex-col gap-1">
            <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm">
              <span className="min-w-0 font-medium break-words text-ink">{token.name}</span>
              <Badge>{t(`tokens.scopes.${token.scope}`)}</Badge>
              {token.restart && <Badge>{t('tokens.restarts')}</Badge>}
              {token.server !== 0 && several && <Badge>{serverOf(token.server)}</Badge>}
              {token.expired && <Badge tone="warn">{t('tokens.ended')}</Badge>}
            </p>
            <p className="text-xs text-muted">
              <FactLine>
                <span className="font-mono">{token.start}…</span>
                {token.expiresAt === null ? t('tokens.endless') : t(token.expired ? 'tokens.endedOn' : 'tokens.endsOn', { when: formatDate(locale, token.expiresAt) })}
              </FactLine>
            </p>
            <p className="text-xs text-muted">
              {token.lastUsedAt === null ? t('tokens.neverUsed') : t('tokens.lastUsed', { when: formatDateTime(locale, token.lastUsedAt), address: token.lastRemote })}
            </p>
          </div>
          <IconButton label={t('tokens.delete', { name: token.name })} onClick={() => onDelete(token)}>
            <TrashIcon className="size-[18px]" />
          </IconButton>
        </li>
      ))}
    </ul>
  )
}

/** The token that was just created. The panel only has it now. */
function Created({ created, onClose }: { created: CreatedToken; onClose: () => void }) {
  const { t } = useI18n()
  return (
    <>
      <ModalBody>
        <p className="text-sm text-muted">{t('tokens.createdBody')}</p>
        <div className="flex items-start gap-2 rounded-lg border border-line bg-raised p-3">
          <p className="min-w-0 flex-1 self-center font-mono text-xs break-all text-ink">{created.text}</p>
          <CopyButton text={created.text} label={t('tokens.copy')} />
        </div>
        <div className="flex flex-col gap-1.5">
          <p className="text-sm text-muted">{t('tokens.example')}</p>
          <pre className="overflow-x-auto rounded-lg bg-raised p-3 font-mono text-xs leading-5 text-ink">
            {`curl -H "Authorization: Bearer $TOKEN" \\\n  ${window.location.origin}/api/v1/servers`}
          </pre>
        </div>
      </ModalBody>
      <ModalFooter>
        <Button variant="primary" onClick={onClose}>
          {t('tokens.done')}
        </Button>
      </ModalFooter>
    </>
  )
}

interface TokenFormProps {
  scopes: readonly Scope[]
  /** What the token can do until somebody chooses. */
  usual: Scope
  onClose: () => void
  onCreated: (created: CreatedToken) => void
}

/** Asks what a new token is for, and creates it. */
export function TokenForm({ scopes, usual, onClose, onCreated }: TokenFormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const { can } = useSession()
  const { list, several, nameOf } = useServers()
  const [name, setName] = useState('')
  const [scope, setScope] = useState<Scope>(usual)
  const [restart, setRestart] = useState(false)
  const [server, setServer] = useState('0')
  const [days, setDays] = useState('90')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const asksRestart = scope === 'operator' && can('servers.restart')

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      onCreated(await call('tokensCreate', { body: { name, scope, server: Number(server), restart: asksRestart && restart, days: Number(days) } }))
    } catch (error) {
      setErrors(formErrors(error, ['name'], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} />
        <TextField
          label={t('tokens.name')}
          help={t('tokens.nameHelp')}
          name="name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          autoComplete="off"
          data-autofocus
        />
        <SelectField
          label={t('tokens.scope')}
          name="scope"
          value={scope}
          onChange={setScope}
          options={scopes.map((value) => ({ value, label: t(`tokens.scopes.${value}`) }))}
          help={t(`tokens.scopeHelp.${scope}`)}
        />
        {asksRestart && <CheckField label={t('tokens.restart')} name="restart" checked={restart} onChange={(event) => setRestart(event.target.checked)} />}
        {several && (
          <SelectField
            label={t('tokens.server')}
            name="server"
            value={server}
            onChange={setServer}
            options={[{ value: '0', label: t('tokens.everyServer') }, ...list.map((one) => ({ value: String(one.id), label: nameOf(one) }))]}
          />
        )}
        <SelectField
          label={t('tokens.life')}
          name="days"
          value={days}
          onChange={setDays}
          options={lives.map((life) => ({ value: String(life), label: life === 0 ? t('tokens.endless') : t('tokens.days', { count: life }) }))}
          help={days === '0' ? t('tokens.endlessHelp') : undefined}
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t('tokens.create')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function CreateToken({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const [created, setCreated] = useState<CreatedToken>()
  if (created) {
    return <Created created={created} onClose={onClose} />
  }
  return (
    <TokenForm
      scopes={everyScope}
      usual="viewer"
      onClose={onClose}
      onCreated={(token) => {
        setCreated(token)
        onDone()
      }}
    />
  )
}

/** The tokens of the user, in the settings. */
export function TokensSection() {
  const { t, problem } = useI18n()
  const toast = useToast()
  const tokens = useQuery(useCallback(() => call('tokensList'), []))
  const [dialog, setDialog] = useState<'create' | Token>()
  const close = () => setDialog(undefined)

  return (
    <Section title={t('tokens.title')} help={t('tokens.help')}>
      {tokens.error && !tokens.data && <FormError message={problem(tokens.error.code)} />}
      {tokens.data && tokens.data.length > 0 && <TokenList tokens={tokens.data} onDelete={setDialog} />}
      {tokens.data && (
        <div>
          <Button onClick={() => setDialog('create')}>
            <PlusIcon className="size-[18px]" />
            {t('tokens.new')}
          </Button>
        </div>
      )}
      <Modal open={dialog !== undefined} onClose={close} title={dialog === 'create' || !dialog ? t('tokens.new') : t('tokens.deleteTitle', { name: dialog.name })} ofPanel>
        {dialog === 'create' && <CreateToken onClose={close} onDone={tokens.reload} />}
        {dialog && dialog !== 'create' && (
          <Confirm
            body={t('tokens.deleteBody')}
            submit={t('tokens.deleteSubmit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('tokensDelete', { path: { id: dialog.id } })
              toast.success(t('tokens.deleted', { name: dialog.name }))
              tokens.reload()
            }}
          />
        )}
      </Modal>
    </Section>
  )
}

/** The tokens of somebody else, for an administrator: they can only be deleted. */
export function TokensOfUser({ user, onClose, onDone }: { user: User; onClose: () => void; onDone: () => void }) {
  const { t, problem } = useI18n()
  const toast = useToast()
  const tokens = useQuery(useCallback(() => call('usersTokens', { path: { id: user.id } }), [user.id]))
  const [chosen, setChosen] = useState<Token>()

  if (chosen) {
    return (
      <Confirm
        body={t('tokens.deleteOther', { name: chosen.name })}
        submit={t('tokens.deleteSubmit')}
        submitting={t('common.deleting')}
        onClose={() => setChosen(undefined)}
        onConfirm={async () => {
          await call('usersDeleteToken', { path: { id: user.id, token: chosen.id } })
          toast.success(t('tokens.deleted', { name: chosen.name }))
          tokens.reload()
          onDone()
        }}
      />
    )
  }
  return (
    <>
      <ModalBody>
        <FormError message={tokens.error && !tokens.data ? problem(tokens.error.code) : undefined} />
        {tokens.data?.length === 0 && <p className="text-sm text-muted">{t('tokens.none')}</p>}
        {tokens.data && tokens.data.length > 0 && <TokenList tokens={tokens.data} onDelete={setChosen} />}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.close')}</Button>
      </ModalFooter>
    </>
  )
}
