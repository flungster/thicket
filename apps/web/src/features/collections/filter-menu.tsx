import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover'
import { useCollectionSchema, type SchemaProperty } from './api'
import { useSpaceMembers } from '../spaces/api'

/**
 * The filter tree of a view definition (COL§3): a node is an `and`/`or`
 * group or a condition `{ property, op, value? }`, max depth 3 and max 20
 * conditions.
 */
export type FilterNode =
  { property: string; op: string; value?: unknown } | { and?: FilterNode[]; or?: FilterNode[] }

/** A filter group: `and`/`or` over child nodes (COL§3). */
export type FilterGroup = { and?: FilterNode[]; or?: FilterNode[] }

export const MAX_FILTER_DEPTH = 3
export const MAX_FILTER_CONDITIONS = 20

export function isCondition(node: FilterNode): node is {
  property: string
  op: string
  value?: unknown
} {
  return 'property' in node
}

/** The number of conditions under a node, for the menu's badge. */
export function countConditions(node: FilterNode | null | undefined): number {
  if (!node) return 0
  if (isCondition(node)) return 1
  return [...(node.and ?? []), ...(node.or ?? [])].reduce(
    (sum, child) => sum + countConditions(child),
    0,
  )
}

/**
 * pruneFilter drops conditions that take a value but still have none, and the
 * empty groups they leave behind: `IS_EMPTY`/`IS_NOT_EMPTY` never take one,
 * every other op does (`false` counts). A cleared input sends `''`, which is
 * missing for non-text properties, and an unticked list sends `[]`; the schema
 * properties tell which is which. The menu keeps the unpruned draft; only
 * queries, groups and saves get this result. One survivor in a group unwraps to
 * the bare condition; none leaves null (no filter).
 */
export function pruneFilter(
  node: FilterNode | null | undefined,
  properties?: SchemaProperty[],
): FilterNode | null {
  const result = pruneNode(node, properties)
  return result ?? null
}

/** The property types that hold text; `title` is one too (COL§3). */
const TEXT_TYPES = new Set(['TEXT', 'URL'])

/** Whether a condition carries its value (COL§3): `IS_EMPTY` never needs one. */
function hasValue(
  node: { property: string; op: string; value?: unknown },
  properties?: SchemaProperty[],
): boolean {
  if (NO_VALUE.has(node.op)) return true // never takes a value.
  const v = node.value
  if (v === undefined) return false // needs one, has none.
  const type =
    node.property === 'title' ? 'TEXT' : properties?.find((p) => p.key === node.property)?.type
  if (Array.isArray(v) && v.length === 0) return false // nothing ticked.
  if (v === '' && type !== undefined && !TEXT_TYPES.has(type)) return false // cleared input.
  return true
}

function pruneNode(
  node: FilterNode | null | undefined,
  properties?: SchemaProperty[],
): FilterNode | undefined {
  if (!node) return undefined // a missing node is nothing to send.
  if (isCondition(node)) {
    return hasValue(node, properties) ? node : undefined // dead: needs a value.
  }
  const kind: 'and' | 'or' = node.and ? 'and' : 'or' // a group has one key.
  const children = kind === 'and' ? (node.and ?? []) : (node.or ?? [])
  let touched = false // a child died or was rewritten inside.
  const kept: FilterNode[] = []
  for (const child of children) {
    const pruned = pruneNode(child, properties) // dead nodes become undefined.
    if (pruned === undefined) {
      // one child went: the group is touched.
      touched = true
      continue
    }
    if (pruned !== child) touched = true // rewritten inside.
    kept.push(pruned)
  }
  if (kept.length === 0) return undefined // an empty group dies.
  if (!touched) return node // nothing died: keep the original shape.
  if (kind === 'and') {
    return kept.length === 1 ? kept[0] : ({ and: kept } as FilterNode) // one survivor unwraps.
  }
  return kept.length === 1 ? kept[0] : ({ or: kept } as FilterNode)
}

/** The operator list per property type, the COL§3 table. */
const OPS: Record<string, string[]> = {
  TEXT: ['EQ', 'NEQ', 'CONTAINS', 'NOT_CONTAINS', 'STARTS_WITH', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  URL: ['EQ', 'NEQ', 'CONTAINS', 'NOT_CONTAINS', 'STARTS_WITH', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  title: ['EQ', 'NEQ', 'CONTAINS', 'NOT_CONTAINS', 'STARTS_WITH', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  NUMBER: ['EQ', 'NEQ', 'GT', 'GTE', 'LT', 'LTE', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  DATE: ['EQ', 'GT', 'GTE', 'LT', 'LTE', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  SELECT: ['EQ', 'NEQ', 'IN', 'NOT_IN', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  STATUS: ['EQ', 'NEQ', 'IN', 'NOT_IN', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  PERSON: ['EQ', 'NEQ', 'IN', 'NOT_IN', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  MULTI_SELECT: ['CONTAINS', 'NOT_CONTAINS', 'IN', 'IS_EMPTY', 'IS_NOT_EMPTY'],
  CHECKBOX: ['EQ'],
  PAGE_LINK: ['CONTAINS', 'IS_EMPTY', 'IS_NOT_EMPTY'],
}

/** Ops taking no value (COL§3: `IS_EMPTY`/`IS_NOT_EMPTY` take none). */
const NO_VALUE = new Set(['IS_EMPTY', 'IS_NOT_EMPTY'])

/** True when the op stores a list of values (`IN`/`NOT_IN`). */
function isListOp(op: string) {
  return op === 'IN' || op === 'NOT_IN'
}

/**
 * FilterMenu edits the view's filter tree in the draft (COL§3): the top
 * level is a group with an and/or toggle, conditions pick a property, an
 * operator allowed for its type and a per-type value. Changes stay local
 * until "Save to view" (COL§3.2); an empty tree passes `null`.
 */
export function FilterMenu({
  pageId,
  spaceId,
  filter,
  onChange,
}: {
  pageId: string
  spaceId: string
  filter: FilterNode | null | undefined
  onChange: (filter: FilterNode | null) => void
}) {
  const { data } = useCollectionSchema(pageId)
  const properties: { key: string; name: string }[] = [
    { key: 'title', name: 'Title' },
    ...(data?.schema.properties ?? []).map((p) => ({ key: p.key, name: p.name })),
  ]
  const count = countConditions(filter)

  // The editor works on a group; a saved bare condition or `or` root is
  // kept as it is, a missing one starts as an empty `and`.
  const root: FilterNode = filter && !isCondition(filter) ? filter : { and: filter ? [filter] : [] }

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
          data-testid="filter-button"
        >
          Filter{count > 0 ? ` · ${count}` : ''}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-[26rem]">
        <p className="mb-2 text-xs font-semibold text-text">Filter rows</p>
        <GroupEditor
          node={root}
          depth={1}
          pageId={pageId}
          spaceId={spaceId}
          properties={properties}
          onChange={onChange}
          onRemove={null}
        />
      </PopoverContent>
    </Popover>
  )
}

function GroupEditor({
  node,
  depth,
  pageId,
  spaceId,
  properties,
  onChange,
  onRemove,
}: {
  node: FilterGroup
  depth: number
  pageId: string
  spaceId: string
  properties: { key: string; name: string }[]
  onChange: (filter: FilterNode | null) => void
  /** null for the root group, which cannot be removed. */
  onRemove: (() => void) | null
}) {
  const kind = node.and ? 'and' : 'or'
  const children: FilterNode[] = node.and ?? node.or ?? []

  const patch = (next: FilterGroup) => {
    if (countConditions(next) === 0) {
      onChange(null)
      return
    }
    onChange(next)
  }
  const setChildren = (list: FilterNode[]) => patch({ [kind]: list } as FilterGroup)
  const addCondition = () => {
    const first = properties[0]
    setChildren([
      ...children,
      { property: first?.key ?? 'title', op: OPS[first?.key ?? 'title']?.[0] ?? 'EQ' },
    ])
  }
  // An added group has no conditions yet: bypass the empty-tree collapse so
  // it survives until it holds a condition.
  const addGroup = () => onChange({ [kind]: [...children, { and: [] }] } as FilterGroup)

  return (
    <div
      className="flex flex-col gap-2 rounded border border-border p-2"
      data-testid={depth === 1 ? 'filter-root' : 'filter-group'}
    >
      <div className="flex items-center gap-1">
        <select
          className="rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
          aria-label="Match"
          value={kind}
          onChange={(event) => {
            const next = event.target.value === 'and' ? 'and' : 'or'
            patch(next === kind ? node : ({ [next]: children } as FilterGroup))
          }}
        >
          <option value="and">Match all</option>
          <option value="or">Match any</option>
        </select>
        {onRemove && (
          <button
            type="button"
            className="ml-auto rounded px-1 text-xs text-text-muted hover:text-danger"
            aria-label="Remove group"
            data-testid="remove-group"
            onClick={onRemove}
          >
            ✕
          </button>
        )}
      </div>
      {children.map((child, index) =>
        isCondition(child) ? (
          <ConditionRow
            key={index}
            condition={child}
            pageId={pageId}
            spaceId={spaceId}
            properties={properties}
            onChange={(next) => setChildren(children.map((c, i) => (i === index ? next : c)))}
            onRemove={() => setChildren(children.filter((_, i) => i !== index))}
          />
        ) : (
          <GroupEditor
            key={index}
            node={child}
            depth={depth + 1}
            pageId={pageId}
            spaceId={spaceId}
            properties={properties}
            onChange={(next) =>
              setChildren(
                next
                  ? children.map((c, i) => (i === index ? next : c))
                  : children.filter((_, i) => i !== index),
              )
            }
            onRemove={() => setChildren(children.filter((_, i) => i !== index))}
          />
        ),
      )}
      <div className="flex items-center gap-2">
        <button
          type="button"
          className="rounded-control border border-border px-2 py-0.5 text-xs text-text-muted hover:text-text disabled:opacity-50"
          data-testid="add-condition"
          disabled={countConditions(node) >= MAX_FILTER_CONDITIONS}
          onClick={addCondition}
        >
          + Condition
        </button>
        <button
          type="button"
          className="rounded-control border border-border px-2 py-0.5 text-xs text-text-muted hover:text-text disabled:opacity-50"
          data-testid="add-group"
          disabled={depth >= MAX_FILTER_DEPTH}
          onClick={addGroup}
        >
          + Group
        </button>
      </div>
    </div>
  )
}

function ConditionRow({
  condition,
  pageId,
  spaceId,
  properties,
  onChange,
  onRemove,
}: {
  condition: { property: string; op: string; value?: unknown }
  pageId: string
  spaceId: string
  properties: { key: string; name: string }[]
  onChange: (condition: { property: string; op: string; value?: unknown }) => void
  onRemove: () => void
}) {
  const { data } = useCollectionSchema(pageId)
  const byKey = new Map((data?.schema.properties ?? []).map((p) => [p.key, p]))
  const type = condition.property === 'title' ? 'title' : byKey.get(condition.property)?.type
  const ops = OPS[type ?? 'title'] ?? OPS.title
  const members = useSpaceMembers(spaceId)
  const property: SchemaProperty | undefined = byKey.get(condition.property)

  return (
    <div className="flex flex-col gap-1">
      <div className="flex items-center gap-1">
        <select
          className="min-w-0 flex-1 rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
          aria-label="Filter property"
          data-testid={`filter-property-${condition.property}`}
          value={condition.property}
          onChange={(event) => {
            const key = event.target.value
            const next = key === 'title' ? 'title' : (byKey.get(key)?.type ?? 'title')
            // A CHECKBOX EQ needs a boolean; false (unchecked) is the start.
            onChange({
              property: key,
              op: OPS[next]?.[0] ?? 'EQ',
              ...(next === 'CHECKBOX' ? { value: false } : {}), // R6-F33.
            })
          }}
        >
          {properties.map((p) => (
            <option key={p.key} value={p.key}>
              {p.name}
            </option>
          ))}
        </select>
        <select
          className="rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
          aria-label="Filter operator"
          data-testid={`filter-op-${condition.property}`}
          value={condition.op}
          onChange={(event) => onChange({ property: condition.property, op: event.target.value })}
        >
          {ops.map((op) => (
            <option key={op} value={op}>
              {op.replace(/_/g, ' ').toLowerCase()}
            </option>
          ))}
        </select>
        <button
          type="button"
          className="rounded px-1 text-xs text-text-muted hover:text-danger"
          aria-label="Remove condition"
          data-testid={`filter-remove-${condition.property}`}
          onClick={onRemove}
        >
          ✕
        </button>
      </div>
      {!NO_VALUE.has(condition.op) && (
        <ValueEditor
          condition={condition}
          type={type ?? 'title'}
          property={property}
          members={members.data ?? []}
          onChange={onChange}
        />
      )}
    </div>
  )
}

/**
 * ValueEditor renders the value input allowed for the condition's property
 * type and operator (COL§3): text, number, date (ISO or a TODAY token),
 * option picks, member picks, page uuids and checkbox true/false. List ops
 * (`IN`/`NOT_IN`) pick several values as a list.
 */
function ValueEditor({
  condition,
  type,
  property,
  members,
  onChange,
}: {
  condition: { property: string; op: string; value?: unknown }
  type: string
  property?: SchemaProperty
  members: { user: { id: string; username?: string } }[]
  onChange: (condition: { property: string; op: string; value?: unknown }) => void
}) {
  const setValue = (value: unknown) =>
    onChange({ property: condition.property, op: condition.op, value })

  if (isListOp(condition.op)) {
    const options =
      type === 'PERSON'
        ? members.map((m) => m.user.username).filter((u): u is string => Boolean(u))
        : (property?.options ?? []).map((o) => o.value)
    const selected = Array.isArray(condition.value) ? (condition.value as unknown[]) : []
    return (
      <div className="flex flex-wrap gap-2">
        {options.map((option) => (
          <label key={option} className="flex items-center gap-1 text-xs">
            <input
              type="checkbox"
              data-testid={`filter-value-${condition.property}-${option}`}
              checked={selected.includes(option)}
              onChange={(event) =>
                setValue(
                  event.target.checked
                    ? [...selected, option]
                    : selected.filter((v) => v !== option),
                )
              }
            />
            {option}
          </label>
        ))}
      </div>
    )
  }

  if (type === 'CHECKBOX') {
    return (
      <select
        className="rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
        aria-label="Filter value"
        data-testid={`filter-value-${condition.property}`}
        value={condition.value === true ? 'true' : 'false'}
        onChange={(event) => setValue(event.target.value === 'true')}
      >
        <option value="true">true</option>
        <option value="false">false</option>
      </select>
    )
  }

  if (type === 'SELECT' || type === 'STATUS' || type === 'MULTI_SELECT' || type === 'PERSON') {
    const options =
      type === 'PERSON'
        ? members.map((m) => m.user.username).filter((u): u is string => Boolean(u))
        : (property?.options ?? []).map((o) => o.value)
    return (
      <select
        className="rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
        aria-label="Filter value"
        data-testid={`filter-value-${condition.property}`}
        value={typeof condition.value === 'string' ? condition.value : ''}
        onChange={(event) => setValue(event.target.value)}
      >
        <option value="">—</option>
        {options.map((option) => (
          <option key={option} value={option}>
            {option}
          </option>
        ))}
      </select>
    )
  }

  if (type === 'NUMBER') {
    return (
      <input
        type="number"
        className="rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
        aria-label="Filter value"
        data-testid={`filter-value-${condition.property}`}
        value={condition.value == null ? '' : String(condition.value)}
        onChange={(event) => {
          // Number comparisons need a JSON number, not text (COL§4 rule 4).
          const raw = event.target.value
          const parsed = Number(raw)
          setValue(raw === '' || Number.isNaN(parsed) ? raw : parsed)
        }}
      />
    )
  }

  // TEXT, URL, title, DATE and PAGE_LINK: plain text. Dates also accept the
  // TODAY tokens (COL§3); a page link is a page uuid.
  return (
    <input
      type="text"
      className="rounded-control border border-border bg-bg px-1 py-0.5 text-xs"
      aria-label="Filter value"
      placeholder={type === 'DATE' ? 'YYYY-MM-DD or TODAY' : undefined}
      data-testid={`filter-value-${condition.property}`}
      value={condition.value == null ? '' : String(condition.value)}
      onChange={(event) => setValue(event.target.value)}
    />
  )
}
