import type { ContainerLoad } from '../api/schema.ts'

/** What puts the containers of the list in order. */
export type Order = 'name' | 'cpu' | 'memory'

/** The use of each container that runs, by its identifier. */
export type Loads = ReadonlyMap<string, ContainerLoad>

interface Identified {
  id: string
}

/**
 * How much a container uses, as the list shows it: a difference that nobody
 * can see does not change the order. Less than zero is one without a
 * measurement, as the ones that are stopped.
 */
function useOf(load: ContainerLoad | undefined, order: Exclude<Order, 'name'>): number {
  if (!load) {
    return -1
  }
  return order === 'cpu' ? Math.round(load.cpuPercent * 10) : Number(load.memoryBytes.toPrecision(3))
}

/** The identifiers of the containers, from the one that uses more. The ones that use the same keep their order. */
export function byUse(containers: readonly Identified[], loads: Loads, order: Exclude<Order, 'name'>): string[] {
  return containers
    .map(({ id }) => ({ id, use: useOf(loads.get(id), order) }))
    .sort((a, b) => b.use - a.use)
    .map(({ id }) => id)
}

/** Puts the containers in the order of some identifiers. The ones that are not among them go last. */
export function arrange<Item extends Identified>(containers: readonly Item[], ids: readonly string[]): Item[] {
  const places = new Map(ids.map((id, index) => [id, index]))
  const place = (item: Item) => places.get(item.id) ?? ids.length
  return [...containers].sort((a, b) => place(a) - place(b))
}

/**
 * The value that fills the bars of the processor: one processor, or the
 * container that uses more when it uses several. All the bars of the list
 * have the same one, so they can be compared.
 */
export function cpuTop(loads: Loads): number {
  return Math.max(100, ...[...loads.values()].map((load) => load.cpuPercent))
}
