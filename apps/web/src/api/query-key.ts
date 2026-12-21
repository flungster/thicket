/**
 * Shared TanStack Query keys (specs/frontend.md §1). Features add their own
 * factories on top of these roots.
 */
export const queryKeys = {
  me: ['me'] as const,
  spaces: ['spaces'] as const,
  space: (slug: string) => ['spaces', { slug }] as const,
  page: (id: string) => ['pages', { id }] as const,
  recent: ['me', 'recent'] as const,
  /** Children of one tree node (parentId omitted = space root). */
  treeChildren: (spaceId: string, parentId?: string) =>
    ['spaces', spaceId, 'children', parentId ?? 'root'] as const,
  search: (q: string) => ['search', { q }] as const,
}
