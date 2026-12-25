import type { SchemaProperty } from './api'
import type { FilterNode } from './filter-menu'

/**
 * prefillFromFilter derives the values a new row takes from the view's
 * filter (COL§3.3): only `EQ` conditions that must all hold — `and` chains
 * — plus `CONTAINS` on MULTI_SELECT. Conditions under an `or`, values that
 * are relative date tokens (TODAY…) and non-EQ operators are ignored. The
 * reserved `title` comes back separately: a row's title is not a property.
 */
export function prefillFromFilter(
  filter: FilterNode | null | undefined,
  byKey: Map<string, SchemaProperty>,
): { title?: string; properties: Record<string, unknown> } {
  const properties: Record<string, unknown> = {}
  let title: string | undefined

  const visit = (node: FilterNode | null | undefined) => {
    if (!node) return
    if ('property' in node) {
      const { property, op, value } = node
      const type = property === 'title' ? 'title' : byKey.get(property)?.type
      const takes = op === 'EQ' || (op === 'CONTAINS' && type === 'MULTI_SELECT')
      if (!takes || value === undefined || value === null) return
      // Relative date tokens (TODAY, TODAY-7…) are not a clear value.
      if (typeof value === 'string' && /^TODAY([+-]\d+)?$/.test(value)) return
      if (property === 'title') {
        if (typeof value === 'string' && title === undefined) title = value
        return
      }
      if (properties[property] === undefined) properties[property] = value
      return
    }
    // Only `and` chains give one clear value; `or` subtrees are ignored.
    for (const child of node.and ?? []) visit(child)
  }
  visit(filter)

  return { title, properties }
}
