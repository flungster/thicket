import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover'
import { useCollectionSchema } from './api'

/** One sort key of the view definition (COL§3 `sort`). */
export interface SortKey {
  property: string
  direction: 'ASC' | 'DESC'
}

export const MAX_SORT_KEYS = 3

/**
 * SortMenu edits the view's sort keys in the draft (COL§3): up to three,
 * each a property (the reserved `title` plus the schema's) with a direction.
 * Changes stay local until "Save to view" (COL§3.2).
 */
export function SortMenu({
  pageId,
  sort,
  onChange,
}: {
  pageId: string
  sort: SortKey[]
  onChange: (sort: SortKey[]) => void
}) {
  const { data } = useCollectionSchema(pageId)
  const properties = [
    { key: 'title', name: 'Title' },
    ...(data?.schema.properties ?? []).map((p) => ({ key: p.key, name: p.name })),
  ]

  const set = (index: number, patch: Partial<SortKey>) =>
    onChange(sort.map((s, i) => (i === index ? { ...s, ...patch } : s)))

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
          data-testid="sort-button"
        >
          Sort{sort.length > 0 ? ` · ${sort.length}` : ''}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-80">
        <p className="mb-2 text-xs font-semibold text-text">Sort by</p>
        <div className="flex flex-col gap-2">
          {sort.map((s, index) => (
            <div key={index} className="flex items-center gap-1">
              <select
                className="min-w-0 flex-1 rounded-control border border-border bg-bg px-2 py-1 text-sm"
                aria-label={`Sort property ${index + 1}`}
                data-testid={`sort-property-${index}`}
                value={s.property}
                onChange={(event) => set(index, { property: event.target.value })}
              >
                {properties.map((p) => (
                  <option key={p.key} value={p.key}>
                    {p.name}
                  </option>
                ))}
              </select>
              <select
                className="rounded-control border border-border bg-bg px-2 py-1 text-sm"
                aria-label={`Sort direction ${index + 1}`}
                data-testid={`sort-direction-${index}`}
                value={s.direction}
                onChange={(event) =>
                  set(index, { direction: event.target.value as 'ASC' | 'DESC' })
                }
              >
                <option value="ASC">Ascending</option>
                <option value="DESC">Descending</option>
              </select>
              <button
                type="button"
                className="rounded px-1 text-text-muted hover:text-danger"
                aria-label={`Remove sort ${index + 1}`}
                data-testid={`sort-remove-${index}`}
                onClick={() => onChange(sort.filter((_, i) => i !== index))}
              >
                ✕
              </button>
            </div>
          ))}
          <button
            type="button"
            className="self-start rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text disabled:opacity-50"
            data-testid="add-sort"
            disabled={sort.length >= MAX_SORT_KEYS}
            onClick={() =>
              onChange([...sort, { property: properties[0]?.key ?? 'title', direction: 'ASC' }])
            }
          >
            + Add sort
          </button>
        </div>
      </PopoverContent>
    </Popover>
  )
}

/** Property types a view can group by (COL§3 `groupBy`). */
const GROUPABLE = new Set(['SELECT', 'STATUS', 'PERSON', 'CHECKBOX'])

/**
 * GroupMenu picks the view's `groupBy` property in the draft (COL§3): only
 * SELECT, STATUS, PERSON and CHECKBOX properties group, or no grouping.
 * Changes stay local until "Save to view" (COL§3.2).
 */
export function GroupMenu({
  pageId,
  groupBy,
  onChange,
}: {
  pageId: string
  groupBy: string | null
  onChange: (groupBy: string | null) => void
}) {
  const { data } = useCollectionSchema(pageId)
  const groupable = (data?.schema.properties ?? []).filter((p) => GROUPABLE.has(p.type))
  const current = groupable.find((p) => p.key === groupBy)

  return (
    <Popover>
      <PopoverTrigger asChild>
        <button
          type="button"
          className="rounded-control border border-border px-2 py-1 text-xs text-text-muted hover:text-text"
          data-testid="group-button"
        >
          Group{current ? ` · ${current.name}` : ''}
        </button>
      </PopoverTrigger>
      <PopoverContent className="w-56 p-1">
        <button
          type="button"
          className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-sm hover:bg-bg-hover"
          data-testid="group-none"
          onClick={() => onChange(null)}
        >
          <span className="w-3 text-xs">{groupBy === null ? '✓' : ''}</span>
          No grouping
        </button>
        {groupable.map((property) => (
          <button
            key={property.key}
            type="button"
            className="flex w-full items-center gap-2 rounded px-2 py-1 text-left text-sm hover:bg-bg-hover"
            data-testid={`group-${property.key}`}
            onClick={() => onChange(property.key)}
          >
            <span className="w-3 text-xs">{groupBy === property.key ? '✓' : ''}</span>
            {property.name}
          </button>
        ))}
      </PopoverContent>
    </Popover>
  )
}
