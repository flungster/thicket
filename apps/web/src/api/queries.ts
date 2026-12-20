/**
 * Shared TanStack Query keys (specs/frontend.md §1). Features add their own
 * factories on top of these roots.
 */
export const queryKeys = {
  me: ['me'] as const,
  spaces: ['spaces'] as const,
  space: (slug: string) => ['spaces', { slug }] as const,
  page: (id: string) => ['pages', { id }] as const,
  search: (q: string) => ['search', { q }] as const,
}
