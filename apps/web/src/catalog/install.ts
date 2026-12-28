import type { ContainerSummary, TemplateQuestion, TemplateText } from '../api/schema.ts'

/** What a person answers when they install a template, by the name of the variable. */
export type Answers = Readonly<Record<string, string>>

/** Why an answer cannot be used. */
export type AnswerProblem = 'required' | 'number' | 'port' | 'repeated' | 'address'

/** The addresses that a port can have, for the ones that have a name. */
export const everybody = '0.0.0.0'
export const onlyServer = '127.0.0.1'

/** The text of a template in the language of the person. */
export function textIn(locale: 'en' | 'es', text: TemplateText): string {
  return text[locale] || text.en
}

/** Turns the name of a template into one that a stack can have. */
export function stackNameFrom(name: string, taken: ReadonlySet<string>): string {
  const plain = name
    .normalize('NFD')
    .toLowerCase()
    .replace(/[\u0300-\u036f]/g, '')
    .replace(/[^a-z0-9]+/g, '-')
    .replace(/^-+/, '')
    .slice(0, 58)
    .replace(/-+$/, '')
  const base = plain || 'app'
  let out = base
  for (let next = 2; taken.has(out); next++) {
    out = `${base}-${next}`
  }
  return out
}

const letters = 'ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789'

/** Makes a password with letters and digits, which every application accepts. */
export function newPassword(length: number, random: (bytes: Uint8Array<ArrayBuffer>) => void = (bytes) => void crypto.getRandomValues(bytes)): string {
  // The bytes above the last multiple of 62 would make some letters more likely.
  const limit = 256 - (256 % letters.length)
  let out = ''
  while (out.length < length) {
    const bytes = new Uint8Array(length * 2)
    random(bytes)
    for (const byte of bytes) {
      if (byte < limit && out.length < length) {
        out += letters[byte % letters.length]
      }
    }
  }
  return out
}

/** Which container uses each port of the server. */
export function portsInUse(containers: readonly ContainerSummary[]): ReadonlyMap<number, string> {
  const out = new Map<number, string>()
  for (const container of containers) {
    for (const port of container.ports) {
      if (port.hostPort !== 0) {
        out.set(port.hostPort, container.name)
      }
    }
  }
  return out
}

function portOf(text: string): number | undefined {
  const port = /^\d{1,5}$/.test(text.trim()) ? Number(text) : 0
  return port >= 1 && port <= 65535 ? port : undefined
}

/** Answers what the template already knows: its defaults, free ports and new passwords. */
export function firstAnswers(questions: readonly TemplateQuestion[], used: ReadonlySet<number>, password = newPassword): Answers {
  const out: Record<string, string> = {}
  const taken = new Set(used)
  for (const question of questions) {
    let value = question.default
    const port = question.type === 'port' ? portOf(value) : undefined
    if (port !== undefined) {
      let free = port
      while (taken.has(free) && free < 65535) {
        free++
      }
      taken.add(free)
      value = String(free)
    } else if (question.type === 'password' && question.generate > 0 && value === '') {
      value = password(question.generate)
    } else if (question.type === 'boolean' && value === '') {
      value = 'false'
    } else if (question.type === 'choice' && value === '' && question.required) {
      value = question.choices[0] ?? ''
    }
    out[question.name] = value
  }
  return out
}

/** Finds what is wrong in the answers. What only Docker knows comes later. */
export function answerProblems(questions: readonly TemplateQuestion[], answers: Answers): Readonly<Record<string, AnswerProblem>> {
  const out: Record<string, AnswerProblem> = {}
  const ports = new Set<number>()
  for (const { name, type, required } of questions) {
    const value = (answers[name] ?? '').trim()
    if (value === '') {
      // Without an address, the default of the file could open the port to everybody.
      if (required || type === 'address') {
        out[name] = 'required'
      }
    } else if (type === 'number' && !/^-?\d{1,15}$/.test(value)) {
      out[name] = 'number'
    } else if (type === 'address' && !/^\[?[\da-f.:]+\]?$/i.test(value)) {
      out[name] = 'address'
    } else if (type === 'port') {
      const port = portOf(value)
      if (port === undefined) {
        out[name] = 'port'
      } else if (ports.has(port)) {
        out[name] = 'repeated'
      } else {
        ports.add(port)
      }
    }
  }
  return out
}

/** Writes a value so that the reader of the variables gives the same one back. */
function quoted(value: string): string {
  // U+0085 is a space for the server, and not for JavaScript.
  if (!/[$\n\u0085]|^\s|\s$|\s#|^['"]/.test(value)) {
    return value
  }
  if (!/['\\\n]/.test(value)) {
    return `'${value}'`
  }
  return `"${value.replaceAll('\\', '\\\\').replaceAll('"', '\\"').replaceAll('$', '$$$$').replaceAll('\n', '\\n')}"`
}

/** Writes the answers as the variables of a stack. An empty one leaves the default of the file. */
export function variablesOf(questions: readonly TemplateQuestion[], answers: Answers): string {
  return questions
    .flatMap(({ name, type }) => {
      const answer = answers[name] ?? ''
      // A space at the end of a password can be part of it.
      let value = type === 'password' || type === 'text' ? answer : answer.trim()
      if (type === 'address' && value.includes(':') && !value.startsWith('[')) {
        value = `[${value}]`
      }
      return value === '' ? [] : [`${name}=${quoted(value)}\n`]
    })
    .join('')
}
