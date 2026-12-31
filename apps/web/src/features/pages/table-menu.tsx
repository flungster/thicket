import { Fragment } from 'react'
import { TABLE_COL_MENU, TABLE_ROW_MENU, type BlockActionMeta } from '@thicket/editor'
import { ContextMenuItem, ContextMenuSeparator } from '../../components/ui/context-menu'

/**
 * The Table row and Table column menus (FE§8.3, V1.1-T16b): drawn from the
 * editor's menu metadata, filtered to the ops the menu request carries —
 * the editor only reports what can run (FE§8.2: unavailable actions are
 * left out, never greyed out). Like the Link and Image menus the items are
 * label-only. Separators sit before the given ids, and only when an item
 * precedes them.
 */
export function TableRowMenuItems({
  tableOps,
  onRun,
}: {
  tableOps: string[]
  onRun: (actionId: string) => void
}) {
  return (
    <TableMenuList
      menu={TABLE_ROW_MENU}
      separatorBefore={['table:row-delete']}
      tableOps={tableOps}
      onRun={onRun}
    />
  )
}

export function TableColMenuItems({
  tableOps,
  onRun,
}: {
  tableOps: string[]
  onRun: (actionId: string) => void
}) {
  return (
    <TableMenuList
      menu={TABLE_COL_MENU}
      separatorBefore={['table:align-left', 'table:col-delete']}
      tableOps={tableOps}
      onRun={onRun}
    />
  )
}

function TableMenuList({
  menu,
  separatorBefore,
  tableOps,
  onRun,
}: {
  menu: readonly BlockActionMeta[]
  /** FE§8.3 ids a separator precedes. */
  separatorBefore: string[]
  tableOps: string[]
  onRun: (actionId: string) => void
}) {
  const items = menu.filter((item) => tableOps.includes(item.id))
  return (
    <>
      {items.map((item, index) => (
        <Fragment key={item.id}>
          {separatorBefore.includes(item.id) && index > 0 && <ContextMenuSeparator />}
          <ContextMenuItem onSelect={() => onRun(item.id)}>{item.label}</ContextMenuItem>
        </Fragment>
      ))}
    </>
  )
}
