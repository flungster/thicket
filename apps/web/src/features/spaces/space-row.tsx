import { ChevronDown, ChevronRight, MoreHorizontal, Plus, Table } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { cn } from '../../lib/cn'
import { useToast } from '../../components/ui/toast'
import { IconTip, Tooltip, TooltipContent, TooltipTrigger } from '../../components/ui/tooltip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu'
import { useMe } from '../auth/api'
import { ActionContextMenu } from '../actions/action-context-menu'
import { ActionMenuItems } from '../actions/action-menu-items'
import { SPACE_ACTIONS, SPACE_MENU, resolveMenu, type SpaceActionTarget } from '../actions/registry'
import { useCreateCollection } from '../collections/api'
import { ExportDialog } from '../importexport/export-dialog'
import { ImportDialog } from '../importexport/import-dialog'
import { useCreatePage } from '../tree/api'
import { useCanEdit } from './api'
import { SpaceSettingsDialog } from './settings-dialog'

type Space = components['schemas']['Space']

/**
 * One space row in the sidebar (FE§3) with the Space menu (FE§8.3): right
 * click, Shift+F10, long press and the `⋯` button all open the same list,
 * rendered from SPACE_MENU through the shared action registry.
 */
export function SpaceRow({
  space,
  active,
  isCollapsed,
  onToggle,
  children,
}: {
  space: Space
  active: boolean
  isCollapsed: boolean
  onToggle: () => void
  /** The space's page tree, rendered when the row is expanded. */
  children?: ReactNode
}) {
  const { toast } = useToast()
  const createPage = useCreatePage()
  const createCollection = useCreateCollection()
  const me = useMe().data
  const { canEdit } = useCanEdit(space.id)
  // The space owner and admins manage the space (API§2.3).
  const canManage = space.myRole === 'OWNER' || me?.role === 'ADMIN'
  const [exporting, setExporting] = useState(false)
  const [importing, setImporting] = useState(false)
  const [settingsOpen, setSettingsOpen] = useState(false)

  const target: SpaceActionTarget = {
    space,
    canEdit,
    canManage,
    ops: {
      notify: toast,
      createPage: () =>
        createPage.mutate(
          { spaceId: space.id, title: 'Untitled' },
          { onError: () => toast('Could not create page') },
        ),
      createCollection: () =>
        createCollection.mutate(
          { spaceId: space.id },
          { onError: () => toast('Could not create collection') },
        ),
      openExport: () => setExporting(true),
      openImport: () => setImporting(true),
      openSettings: () => setSettingsOpen(true),
    },
  }

  // FE§8.2: a menu with nothing in it does not open and hides its trigger.
  const menuEmpty = resolveMenu(SPACE_MENU, target, SPACE_ACTIONS).length === 0

  return (
    <div className="flex flex-col" data-space-id={space.id}>
      <ActionContextMenu list={SPACE_MENU} target={target} actions={SPACE_ACTIONS}>
        <div className="flex items-center gap-1">
          <IconTip
            label={isCollapsed ? `Expand ${space.name}` : `Collapse ${space.name}`}
            side="right"
          >
            <button
              type="button"
              className="w-4 text-center text-text-muted"
              aria-label={isCollapsed ? `Expand ${space.name}` : `Collapse ${space.name}`}
              aria-expanded={!isCollapsed}
              onClick={onToggle}
            >
              {isCollapsed ? (
                <ChevronRight className="h-3.5 w-3.5" aria-hidden />
              ) : (
                <ChevronDown className="h-3.5 w-3.5" aria-hidden />
              )}
            </button>
          </IconTip>
          <Link
            to={`/s/${space.slug}`}
            className={cn(
              'flex-1 truncate rounded-control px-1 py-1 text-sm',
              active ? 'bg-accent-soft text-text' : 'text-text-muted hover:text-text',
            )}
          >
            {space.icon ? `${space.icon} ` : ''}
            {space.name}
          </Link>
          <IconTip label={`New page in ${space.name}`} side="right">
            <button
              type="button"
              className="rounded px-1 text-text-muted hover:text-text"
              aria-label={`New page in ${space.name}`}
              onClick={target.ops.createPage}
            >
              <Plus className="h-3.5 w-3.5" aria-hidden />
            </button>
          </IconTip>
          <IconTip label={`New collection in ${space.name}`} side="right">
            <button
              type="button"
              className="rounded px-1 text-text-muted hover:text-text"
              aria-label={`New collection in ${space.name}`}
              onClick={target.ops.createCollection}
            >
              <Table className="h-3.5 w-3.5" aria-hidden />
            </button>
          </IconTip>
          {!menuEmpty && (
            <DropdownMenu>
              <Tooltip>
                <TooltipTrigger asChild>
                  <DropdownMenuTrigger
                    className="rounded px-1 text-text-muted hover:text-text"
                    aria-label={`Actions for ${space.name}`}
                  >
                    <MoreHorizontal className="h-4 w-4" aria-hidden />
                  </DropdownMenuTrigger>
                </TooltipTrigger>
                <TooltipContent side="right">{`Actions for ${space.name}`}</TooltipContent>
              </Tooltip>
              <DropdownMenuContent align="end">
                <ActionMenuItems
                  list={SPACE_MENU}
                  target={target}
                  actions={SPACE_ACTIONS}
                  item={DropdownMenuItem}
                  separator={DropdownMenuSeparator}
                />
              </DropdownMenuContent>
            </DropdownMenu>
          )}
        </div>
      </ActionContextMenu>
      {!isCollapsed && children}
      {exporting && (
        <ExportDialog
          target={{ kind: 'space', spaceId: space.id }}
          onClose={() => setExporting(false)}
        />
      )}
      {importing && (
        <ImportDialog
          target={{ kind: 'space', spaceId: space.id }}
          onClose={() => setImporting(false)}
        />
      )}
      <SpaceSettingsDialog
        spaceId={space.id}
        spaceName={space.name}
        spaceIcon={space.icon}
        spaceVisibility={space.visibility}
        open={settingsOpen}
        onOpenChange={setSettingsOpen}
      />
    </div>
  )
}
