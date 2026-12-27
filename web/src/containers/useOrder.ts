import { useLayoutEffect, useRef, useState, type RefObject } from 'react'
import type { ContainerSummary } from '../api/schema.ts'
import { arrange, byUse, type Loads, type Order } from './usage.ts'

/**
 * Says whether somebody can be about to press something in the list. A touch
 * screen does not say where the finger goes, so there it is always possible.
 */
function inUse(list: HTMLElement | null): boolean {
  return (
    list !== null &&
    (!window.matchMedia('(hover: hover)').matches || list.matches(':hover') || list.querySelector(':focus-visible') !== null)
  )
}

/**
 * The containers in the order that the person chose, and the reference for
 * the element of the list.
 *
 * Each measurement can change the order, and a card must not change its
 * place under the pointer: who is about to stop a container would stop
 * another one. So a new measurement moves the cards only while nobody uses
 * the list, and choosing an order moves them always.
 */
export function useOrder(
  containers: readonly ContainerSummary[],
  loads: Loads | undefined,
  order: Order,
): { list: RefObject<HTMLUListElement | null>; ordered: readonly ContainerSummary[] } {
  const list = useRef<HTMLUListElement>(null)
  const applied = useRef<Order>('name')
  const [ids, setIds] = useState<readonly string[]>([])

  useLayoutEffect(() => {
    if (order === 'name') {
      applied.current = order
    } else if (loads && (applied.current !== order || !inUse(list.current))) {
      applied.current = order
      setIds(byUse(containers, loads, order))
    }
    // A container that comes or goes waits for the next measurement, which is
    // seconds away.
  }, [loads, order])

  return { list, ordered: order === 'name' ? containers : arrange(containers, ids) }
}
