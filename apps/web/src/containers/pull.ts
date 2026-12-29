import { follow } from '../api/stream.ts'
import type { PullProgress } from '../api/schema.ts'

/** The progress of the download of an image, for all its layers together. */
export interface PullState {
  layers: number
  done: number
  /** From 0 to 100. */
  percent: number
}

/**
 * How much each step of a layer counts. Docker only knows the size of a layer
 * while it downloads or extracts it, so a percentage of bytes would jump back
 * each time that it finds another one.
 */
const steps: Record<PullProgress['step'], [from: number, to: number]> = {
  waiting: [0, 0],
  downloading: [0, 0.7],
  verifying: [0.7, 0.7],
  extracting: [0.7, 1],
  done: [1, 1],
}

/** Adds up the progress of the layers. It never goes back. */
export function progressOf(layers: ReadonlyMap<string, PullProgress>, before = 0): PullState {
  let sum = 0
  let done = 0
  for (const layer of layers.values()) {
    const [from, to] = steps[layer.step]
    const part = layer.total > 0 ? Math.min(layer.current / layer.total, 1) : 0
    sum += from + (to - from) * part
    done += layer.step === 'done' ? 1 : 0
  }
  const percent = layers.size === 0 ? 0 : (sum / layers.size) * 100
  return { layers: layers.size, done, percent: Math.max(before, percent) }
}

/** Downloads an image to a server. It fails with the error of the API, or when the signal ends it. */
export async function pullImage(server: number, image: string, signal: AbortSignal, onProgress: (state: PullState) => void): Promise<void> {
  const layers = new Map<string, PullProgress>()
  let percent = 0
  await follow('imagesPull', { path: { server }, body: { image } }, {
    signal,
    onEvent: (progress) => {
      layers.set(progress.layer, progress)
      const state = progressOf(layers, percent)
      percent = state.percent
      onProgress(state)
    },
  })
}
