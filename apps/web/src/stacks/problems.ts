import { ApiError } from '../api/client.ts'
import type { StackAccess, StackPort, StackProblem } from '../api/schema.ts'
import { lineOfField } from '../editor/yaml.ts'
import type { MessageKey, Params } from '../i18n/messages.ts'
import { isExplained } from '../lib/dockerWords.ts'

/** Something wrong in a text. */
export interface Spot {
  /** The line where it is, when it is known. */
  line: number | undefined
  /** What it is about, as "services.web.build". It can be empty. */
  field: string
  message: string
  /** What the server says about it, when it adds something to the message. */
  detail: string | undefined
}

/** What is wrong with a stack that a person wrote. */
export interface StackErrors {
  /** What is not about a part of the form. */
  form: string | undefined
  detail: string | undefined
  name: string | undefined
  file: readonly Spot[]
  variables: readonly Spot[]
}

export const noStackErrors: StackErrors = { form: undefined, detail: undefined, name: undefined, file: [], variables: [] }

export interface Texts {
  t: (key: MessageKey, params?: Params) => string
  problem: (code: string) => string
  fieldProblem: (field: string, code: string) => string
}

/** The codes whose detail says more than the message, as the name of a volume. */
const precise = new Set(['invalid', 'unsupported_value', 'undefined', 'too_many', 'too_large'])

/** The names that a stack can have. They are the ones of the API. */
export const stackName = /^[a-z0-9][a-z0-9_-]{0,62}$/

/** The reasons of an option that gives access to the server, in words. */
export function reasonsOf(detail: string, { t }: Texts): string {
  return detail
    .split(', ')
    .map((reason) => {
      const key = `containers.hostAccess.${reason}` as MessageKey
      const text = t(key)
      return text === key ? reason : text
    })
    .join(', ')
}

/** The access to the server that a stack needs somebody to accept, as an error says it. */
export function accessIn(error: unknown): readonly StackAccess[] {
  if (!(error instanceof ApiError) || error.code !== 'stack.needs_approval') {
    return []
  }
  const reasons = new Map<string, string[]>()
  for (const { field, code } of error.problem?.errors ?? []) {
    reasons.set(field, [...(reasons.get(field) ?? []), code])
  }
  return [...reasons].map(([field, codes]) => ({ field, reasons: codes }))
}

/**
 * Finds the line that the parser is talking about. It says it in different
 * ways: "line 4: ...", "services.web.image: ..." and 'service "web" ...'.
 */
function lineIn(text: string, detail: string, isFile: boolean): number | undefined {
  const line = /\bline (\d+)/.exec(detail)?.[1]
  if (line !== undefined) {
    // It counts one more when the text ends without what it expected.
    return Math.min(Number(line), text.trimEnd().split('\n').length)
  }
  if (!isFile) {
    return undefined
  }
  const field = /\b(?:services|networks|volumes|configs|secrets)\.[^\s:]+/.exec(detail)?.[0].replace(/\.$/, '')
  const service = /\bservice "([^"]+)"/.exec(detail)?.[1]
  const about = field ?? (service === undefined ? undefined : `services.${service}`)
  return about === undefined ? undefined : lineOfField(text, about)
}

/** Turns an error of the API about a stack into what the form shows, and where. */
export function stackErrors(error: unknown, source: { file: string; variables: string }, texts: Texts): StackErrors {
  if (!(error instanceof ApiError)) {
    return { ...noStackErrors, form: texts.problem('unknown') }
  }
  const file: Spot[] = []
  const variables: Spot[] = []
  let name: string | undefined
  let unplaced = false
  const inVariables = error.code === 'stack.invalid_variables'

  if (error.code === 'stack.name_taken') {
    return { ...noStackErrors, name: texts.fieldProblem('stackName', 'taken') }
  }
  for (const problem of error.problem?.errors ?? []) {
    if (error.code === 'request.invalid') {
      if (problem.field === 'name') {
        name = texts.fieldProblem('stackName', problem.code)
      } else if (problem.field === 'file' || problem.field === 'variables') {
        const list = problem.field === 'file' ? file : variables
        list.push({ line: undefined, field: '', message: texts.fieldProblem('stackFile', problem.code), detail: undefined })
      } else {
        unplaced = true
      }
      continue
    }
    // The code of a field that Docker refused is one of the errors of the API.
    const ofDocker = problem.code.includes('.')
    const detail =
      problem.code === 'container.host_access'
        ? reasonsOf(problem.detail ?? '', texts)
        : ofDocker
          ? isExplained(problem.code) && problem.detail
          : precise.has(problem.code) && problem.detail
    const spot: Spot = {
      line: inVariables ? undefined : problem.field === '' ? undefined : lineOfField(source.file, problem.field),
      field: problem.field,
      message: ofDocker ? texts.problem(problem.code) : texts.fieldProblem('stack', problem.code),
      detail: detail || undefined,
    }
    ;(inVariables ? variables : file).push(spot)
  }
  if (file.length + variables.length === 0 && name === undefined && (inVariables || error.code === 'stack.invalid_file')) {
    // The parser could not read the text, and says why.
    const detail = error.problem?.detail ?? ''
    const spot: Spot = {
      line: lineIn(inVariables ? source.variables : source.file, detail, !inVariables),
      field: '',
      message: texts.problem(error.code),
      detail: detail || undefined,
    }
    ;(inVariables ? variables : file).push(spot)
  }

  // As a person reads them. The server says them by the name of the service.
  file.sort((one, other) => (one.line ?? Infinity) - (other.line ?? Infinity) || 0)

  const placed = file.length + variables.length > 0 || name !== undefined
  return {
    form: placed && !unplaced ? undefined : texts.problem(error.code),
    detail: placed ? undefined : isExplained(error.code) ? error.problem?.detail || undefined : undefined,
    name,
    file,
    variables,
  }
}

/** Says what the problem of a deployment is about, as "Service web". */
export function subjectOf({ field }: Pick<StackProblem, 'field'>, { t }: Pick<Texts, 't'>): string | undefined {
  const [, kind, name] = /^(services|networks|volumes)\.(.+)$/.exec(field) ?? []
  if (kind === undefined || name === undefined) {
    return undefined
  }
  const key = { services: 'service', networks: 'network', volumes: 'volume' }[kind] as 'service' | 'network' | 'volume'
  return t(`stacks.deployment.${key}`, { name })
}

/** A port that somebody else uses, with who does. */
export function portText({ port, protocol, container }: StackPort): string {
  return `${port}${protocol === 'tcp' ? '' : `/${protocol}`} (${container})`
}
