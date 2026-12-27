import { ApiError } from '../api/client.ts'
import { dockerWords } from './dockerWords.ts'

export interface FormErrors {
  /** The message for the whole form, when the error is not about a field that it shows. */
  form: string | undefined
  /** The message of each field, by its name. */
  fields: Record<string, string>
  /** What Docker said, when it explains the message for the form. */
  detail?: string
}

export const noErrors: FormErrors = { form: undefined, fields: {} }

interface Texts {
  problem: (code: string) => string
  fieldProblem: (field: string, code: string) => string
}

/**
 * Turns an error of the API into the messages of a form. An error about a
 * field that the form shows goes next to that field. Everything else goes
 * above the form, so no error is ever hidden.
 */
export function formErrors(error: unknown, known: readonly string[], texts: Texts): FormErrors {
  if (!(error instanceof ApiError)) {
    return { form: texts.problem('unknown'), fields: {} }
  }
  const fields: Record<string, string> = {}
  let unplaced = false
  for (const problem of error.problem?.errors ?? []) {
    const name = problem.field.split('.').at(-1) ?? problem.field
    if (known.includes(name)) {
      fields[name] ??= texts.fieldProblem(problem.field, problem.code)
    } else {
      unplaced = true
    }
  }
  const explained = Object.keys(fields).length > 0 && !unplaced
  const errors: FormErrors = { form: explained ? undefined : texts.problem(error.code), fields }
  const detail = dockerWords(error)
  if (detail) {
    errors.detail = detail
  }
  return errors
}
