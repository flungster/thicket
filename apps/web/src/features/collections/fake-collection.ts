import type { components } from '../../api/schema'
import type { SchemaProperty, ViewDefinition } from './api'
import type { FilterNode } from './filter-menu'

/**
 * An in-memory collection behind the API client, for component tests. Unlike a
 * canned response it applies the filter, groups, paging and `rowIds`, so a test
 * edits a row and sees what the server would answer. Use it with
 * `vi.mock('../../api/client', async () => (await import('./fake-collection')).client)`.
 */

export type FakeRow = components['schemas']['CollectionRow']
type View = components['schemas']['CollectionView']
interface Request {
  params?: { path?: Record<string, string> }
  body?: Record<string, unknown>
}

export const server = {
  rows: [] as FakeRow[],
  properties: [] as SchemaProperty[],
  views: [] as View[],
  /** Titles the server resolves for page links. */
  linkTitles: {} as Record<string, string>,
  /** How many requests came in, of any kind. */
  requests: 0,
  /** Every query body, in order. */
  queries: [] as Record<string, unknown>[],
  /** While set, cell writes wait here for the test to release them. */
  heldWrites: undefined as (() => void)[] | undefined,
  /** Every properties patch, in order. */
  patches: [] as { set?: Record<string, unknown>; unset?: string[] }[],
}

export function resetServer(properties: SchemaProperty[], definition: ViewDefinition = {}) {
  server.rows = []
  server.properties = properties
  server.views = [{ id: 'v1', name: 'All', type: 'TABLE', definition, version: 1 } as View]
  server.linkTitles = {}
  server.queries = []
  server.patches = []
  server.heldWrites = undefined
}

export function addRow(title: string, properties: Record<string, unknown> = {}): FakeRow {
  const row = {
    id: `row-${title}`,
    title,
    icon: null,
    position: `a${String(server.rows.length).padStart(4, '0')}`,
    properties,
    invalid: [],
    updatedAt: '2026-01-01T00:00:00Z',
    version: 1,
  } as FakeRow
  server.rows.push(row)
  return row
}

function matches(row: FakeRow, node: FilterNode | null | undefined): boolean {
  if (!node) return true
  if ('property' in node) {
    const value = node.property === 'title' ? row.title : row.properties[node.property]
    if (node.op === 'EQ') return value === node.value
    if (node.op === 'NEQ') return value !== node.value
    if (node.op === 'IS_EMPTY') return value === undefined || value === ''
    throw new Error(`the fake server does not know ${node.op}`)
  }
  if (node.and) return node.and.every((child) => matches(row, child))
  return (node.or ?? []).some((child) => matches(row, child))
}

const groupOf = (row: FakeRow, key: string) => (row.properties[key] as string | undefined) ?? null

function definitionOf(body: Record<string, unknown>): ViewDefinition {
  if (body.definition) return body.definition as ViewDefinition
  return (server.views.find((view) => view.id === body.viewId)?.definition ?? {}) as ViewDefinition
}

function query(body: Record<string, unknown>) {
  server.queries.push(body)
  const { filter, groupBy, sort } = definitionOf(body)
  const group = body.group as { value: unknown } | undefined
  const ids = body.rowIds as string[] | undefined
  const found = server.rows.filter(
    (row) =>
      matches(row, filter) &&
      (!ids || ids.includes(row.id)) &&
      (!group || !groupBy || groupOf(row, groupBy) === group.value),
  )
  const key = sort?.[0]
  if (key) {
    const text = (row: FakeRow) => String(row.properties[key.property] ?? '')
    found.sort((a, b) => text(a).localeCompare(text(b)) * (key.direction === 'DESC' ? -1 : 1))
  }
  const start = Number(body.cursor ?? 0)
  const end = start + Number(body.limit ?? 50)
  return {
    items: found.slice(start, end).map((row) => ({ ...row })),
    pageLinks: Object.entries(server.linkTitles).map(([pageId, title]) => ({ pageId, title })),
    total: found.length,
    ...(end < found.length ? { nextCursor: String(end) } : {}),
  }
}

function groups(body: Record<string, unknown>) {
  const { filter, groupBy } = definitionOf(body)
  const totals = new Map<string | null, number>()
  for (const row of server.rows.filter((r) => matches(r, filter))) {
    const value = groupOf(row, groupBy ?? '')
    totals.set(value, (totals.get(value) ?? 0) + 1)
  }
  return { items: [...totals].map(([value, total]) => ({ value, total })) }
}

/** Postgres stores jsonb objects with their keys in its own order. */
function asJsonb<T>(value: T): T {
  return JSON.parse(JSON.stringify(value), (_key, v: unknown) =>
    v && typeof v === 'object' && !Array.isArray(v)
      ? Object.fromEntries(Object.entries(v).sort(([a], [b]) => a.length - b.length))
      : v,
  ) as T
}

function answer(method: string, path: string, { params, body = {} }: Request): unknown {
  const at = `${method} ${path}`
  switch (at) {
    case 'GET /collections/{pageId}/schema':
      return { properties: [...server.properties] }
    case 'GET /collections/{pageId}/views':
      return { items: [...server.views] }
    case 'GET /pages/{pageId}':
      return { id: 'p1', spaceId: 's1', title: 'Collection', isCollection: true }
    case 'GET /spaces':
      return { items: [{ id: 's1', myRole: 'EDITOR' }] }
    case 'GET /me':
      return { role: 'MEMBER' }
    case 'POST /collections/{pageId}/query':
      return query(body)
    case 'POST /collections/{pageId}/groups':
      return groups(body)
    case 'POST /collections/{pageId}/rows':
      return { ...addRow(body.title as string, (body.properties ?? {}) as FakeRow['properties']) }
    case 'PATCH /pages/{pageId}/properties': {
      const patch = body as (typeof server.patches)[number]
      server.patches.push(patch)
      const row = server.rows.find((r) => r.id === params?.path?.pageId)
      if (!row) throw new Error('not found')
      row.properties = { ...row.properties, ...patch.set }
      for (const key of patch.unset ?? []) delete row.properties[key]
      row.version++
      return { version: row.version }
    }
    case 'PUT /views/{viewId}': {
      const view = server.views.find((v) => v.id === params?.path?.viewId)
      if (!view) throw new Error('not found')
      const next = { ...view, definition: asJsonb(body.definition), version: view.version + 1 }
      server.views = server.views.map((v) => (v === view ? (next as View) : v))
      return next
    }
    default:
      throw new Error(`the fake server has no ${at}`)
  }
}

const call =
  (method: string) =>
  async (path: string, request: Request = {}) => {
    server.requests++
    if (method === 'PATCH' && server.heldWrites) {
      await new Promise<void>((release) => server.heldWrites?.push(release))
    }
    return {
      data: answer(method, path, request),
      error: undefined,
      response: { ok: true, status: 200, headers: { get: () => '"1"' } },
    }
  }

export const client = {
  api: {
    GET: call('GET'),
    POST: call('POST'),
    PUT: call('PUT'),
    PATCH: call('PATCH'),
    DELETE: call('DELETE'),
  },
  unwrap: async (request: Promise<{ data: unknown }>) => (await request).data,
  toApiError: () => undefined,
  ApiError: class extends Error {},
}
