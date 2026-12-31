import { Fragment } from 'react'
import { TABLE_COL_MENU, TABLE_ROW_MENU, type BlockActionMeta } from '@thicket/editor'
import {
  AlignCenterHorizontal,
  AlignLeft,
  AlignRight,
  ArrowDown,
  ArrowLeft,
  ArrowRight,
  ArrowUp,
  Columns2PlusLeft,
  Columns2PlusRight,
  Rows2PlusBottom,
  Rows2PlusTop,
  Trash2,
  type LucideIcon,
} from 'lucide-react'
import { ContextMenuItem, ContextMenuSeparator } from '../../components/ui/context-menu'

/** The table action ids and their icons (FE§8.2: label, icon). */
const ICONS: Record<string, LucideIcon> = {
  'table:row-above': Rows2PlusTop,
  'table:row-below': Rows2PlusBottom,
  'table:row-move-up': ArrowUp,
  'table:row-move-down': ArrowDown,
  'table:col-left': Columns2PlusLeft,
  'table:col-right': Columns2PlusRight,
  'table:col-move-left': ArrowLeft,
  'table:col-move-right': ArrowRight,
  'table:align-left': AlignLeft,
  'table:align-center': AlignCenterHorizontal,
  'table:align-right': AlignRight,
  // Delete row and column share the trash icon.
  'table:row-delete': Trash2,
  'table:col-delete': Trash2,
}

/**
 * The Table row and Table column menus (FE§8.3, V1.1-T16b): drawn from the
 * editor's menu metadata, filtered to the ops the menu request carries —
 * the editor only reports what can run (FE§8.2: unavailable actions are
 * left out, never greyed out). Separators sit before the given ids, and only
 * when an item precedes them.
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
      {items.map((item, index) => {
        const Icon = ICONS[item.id]
        return (
          <Fragment key={item.id}>
            {separatorBefore.includes(item.id) && index > 0 && <ContextMenuSeparator />}
            <ContextMenuItem onSelect={() => onRun(item.id)}>
              {Icon ? <Icon className="size-4 shrink-0" aria-hidden="true" /> : null}
              {item.label}
            </ContextMenuItem>
          </Fragment>
        )
      })}
    </>
  )
}
