/** frontend.md §1: server data only through the hooks in features/<x>/api.ts. */
import { describe, expect, it } from 'vitest'

const sources = import.meta.glob<string>(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}'], {
  query: '?raw',
  import: 'default',
  eager: true,
})

function filesMatching(pattern: RegExp, allowed: RegExp) {
  return Object.entries(sources)
    .filter(([path, source]) => !allowed.test(path) && pattern.test(source))
    .map(([path]) => path)
}

describe('server data', () => {
  it('is only fetched and changed in feature api files', () => {
    const calls = /api\.(GET|POST|PUT|PATCH|DELETE)\(|use(Query|InfiniteQuery|Mutation)\(/
    expect(filesMatching(calls, /\/api\.ts$|^\.\/client\.ts$/)).toEqual([])
  })

  it('takes its query keys from query-key.ts', () => {
    expect(filesMatching(/queryKey: \[\s*'/, /query-key\.ts$/)).toEqual([])
  })
})
