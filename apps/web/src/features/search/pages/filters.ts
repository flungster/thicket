/**
 * The search page's URL filters (V1.2-T12, specs/polish.md story 33): space,
 * tag and updated date, each kept in the address so a filtered search
 * survives a reload and can be shared. `updated` maps to the API's
 * `updatedAfter` (an RFC 3339 timestamp, API§2.6) at request time.
 */

export type UpdatedFilter = '' | 'today' | 'week' | 'month'

export interface SearchFilters {
  spaceId?: string
  tag?: string
  updated: UpdatedFilter
}

const UPDATED_VALUES: UpdatedFilter[] = ['', 'today', 'week', 'month']

/** Reads the three filters from the address, ignoring unknown values. */
export function readFilters(params: URLSearchParams): SearchFilters {
  const updated = params.get('updated') ?? ''
  return {
    spaceId: params.get('spaceId') || undefined,
    tag: params.get('tag') || undefined,
    updated: UPDATED_VALUES.includes(updated as UpdatedFilter) ? (updated as UpdatedFilter) : '',
  }
}

/** The API's updatedAfter for an updated filter, or undefined for "any time". */
export function updatedAfterFor(updated: UpdatedFilter, now: Date): string | undefined {
  if (updated === 'today') {
    const start = new Date(now)
    start.setHours(0, 0, 0, 0)
    return start.toISOString()
  }
  if (updated === 'week') {
    return new Date(now.getTime() - 7 * 24 * 60 * 60 * 1000).toISOString()
  }
  if (updated === 'month') {
    return new Date(now.getTime() - 30 * 24 * 60 * 60 * 1000).toISOString()
  }
  return undefined
}
