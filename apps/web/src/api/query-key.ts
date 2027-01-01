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
  /** The space's recently updated pages with excerpts (FE§3.2). */
  spaceRecent: (spaceId: string) => ['spaces', spaceId, 'recent'] as const,
  /** Children of one tree node (parentId omitted = space root). */
  treeChildren: (spaceId: string, parentId?: string) =>
    ['spaces', spaceId, 'children', parentId ?? 'root'] as const,
  search: (q: string) => ['search', { q }] as const,
  suggest: (q: string, limit: number) => ['search', 'suggest', q, limit] as const,
  settings: ['settings'] as const,
  /** The latest PURGE job's result for the retention page (Q-015). */
  purgeStats: ['settings', 'purge-stats'] as const,
  users: ['users'] as const,
  invites: ['invites'] as const,
  signupInfo: (invite: string) => ['auth', 'signup-info', invite] as const,
  backlinks: (id: string) => ['pages', { id }, 'backlinks'] as const,
  /** A collection's saved views, in tab order. */
  collectionViews: (pageId: string) => ['collections', pageId, 'views'] as const,
  /** The root of every collection cache: rows hang under the views keys. */
  collectionRoot: ['collections'] as const,
  /** A collection's schema document (COL§2). */
  collectionSchema: (pageId: string) => ['collections', pageId, 'schema'] as const,
  /** A background job (api.md §2.10); collection jobs report retype outcomes. */
  job: (jobId: string) => ['jobs', jobId] as const,
  /** The export formats the instance offers (api.md §2.10). */
  exportFormats: ['exports', 'formats'] as const,
  tags: ['tags'] as const,
  tagPages: (name: string) => ['tags', { name }, 'pages'] as const,
  favorites: ['me', 'favorites'] as const,
  trash: ['trash'] as const,
  spaceMembers: (spaceId: string) => ['spaces', spaceId, 'members'] as const,
  spaceCandidates: (spaceId: string) => ['spaces', spaceId, 'member-candidates'] as const,
  revisions: (pageId: string) => ['pages', { id: pageId }, 'revisions'] as const,
  revision: (pageId: string, revisionId: string) =>
    ['pages', { id: pageId }, 'revisions', revisionId] as const,
  presence: (pageId: string) => ['presence', pageId] as const,
  shares: (pageId: string) => ['shares', pageId] as const,
  /** The backup listing and its last-restore state (api.md §2.11). */
  backups: ['backups'] as const,
  /** GET /system/status with its health checks (api.md §2.11). */
  systemStatus: ['system', 'status'] as const,
  /** GET /system/jobs, one page (api.md §2.11). */
  systemJobs: (params: { status?: string; kind?: string; cursor?: string }) =>
    ['system', 'jobs', params] as const,
  /** GET /system/logs filtered by level (api.md §2.11). */
  systemLogs: (level: string) => ['system', 'logs', { level }] as const,
  /** GET /system/update, the cached releases check (api.md §2.11). */
  systemUpdate: ['system', 'update'] as const,
}
