// What a person writes about a new sandbox, and what the API receives.

import type { NewSandbox } from '../api/schema.ts'
import { parseEnvText } from '../lib/envText.ts'

/** The value of the list of templates for another image. */
export const otherImage = '_image'

export interface SandboxDraft {
  name: string
  template: string
  image: string
  cpus: string
  /** In MB, as a person thinks about it. */
  memory: string
  minutes: string
  internet: boolean
  runtime: string
  env: string
  port: string
  public: boolean
}

export function emptyDraft(template: string): SandboxDraft {
  return { name: '', template, image: '', cpus: '1', memory: '512', minutes: '30', internet: false, runtime: '', env: '', port: '', public: false }
}

/** Reads a number that a person wrote, also with a comma. Without one, the API says that it is wrong. */
function numberOf(text: string): number {
  const value = Number(text.trim().replace(',', '.'))
  return text.trim() === '' || Number.isNaN(value) ? -1 : value
}

export function newSandbox(draft: SandboxDraft): NewSandbox {
  const other = draft.template === otherImage
  const port = draft.internet && draft.port.trim() !== '' ? Math.trunc(numberOf(draft.port)) : 0
  return {
    ...(draft.name.trim() !== '' && { name: draft.name.trim() }),
    ...(other ? { image: draft.image.trim() } : { template: draft.template }),
    cpus: numberOf(draft.cpus),
    memory: Math.round(numberOf(draft.memory) * 1024 * 1024),
    minutes: Math.trunc(numberOf(draft.minutes)),
    internet: draft.internet,
    ...(draft.runtime !== '' && { runtime: draft.runtime }),
    ...(draft.env.trim() !== '' && { env: parseEnvText(draft.env) }),
    ...(port !== 0 && { port, public: draft.public }),
  }
}

/** The seconds that a sandbox has left. */
export function secondsLeft(endsAt: string, now: number): number {
  return Math.max(0, Math.round((new Date(endsAt).getTime() - now) / 1000))
}
