import { useEffect, useState } from 'react'
import type { Input } from '../api/client.ts'
import type { StackCheckService } from '../api/schema.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/**
 * The services of the file that a person chose or is writing, to know the one
 * of a domain. Without an answer, as when nobody asks for a domain, there are
 * none. A file with a mistake keeps the ones of before.
 */
export function useServices(text: Omit<Input<'stacksCheck'>['body'], 'name'> | undefined): readonly StackCheckService[] {
  const { call } = useServer()
  const [services, setServices] = useState<readonly StackCheckService[]>([])
  // The form makes another object each time, and most times it says the same.
  const asked = text && JSON.stringify(text)
  useEffect(() => {
    if (asked === undefined) {
      return
    }
    let active = true
    const timer = setTimeout(() => {
      // The name changes nothing in the services. What is wrong with the file is for its review.
      call('stacksCheck', { body: { ...(JSON.parse(asked) as NonNullable<typeof text>), name: 'stack' } }).then(
        (check) => active && setServices(check.services),
        () => undefined,
      )
    }, 500)
    return () => {
      active = false
      clearTimeout(timer)
    }
  }, [call, asked])
  return asked === undefined ? [] : services
}
