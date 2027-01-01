import { useState } from 'react'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '../../components/ui/dialog'
import { Skeleton } from '../../components/ui/skeleton'
import { Input } from '../../components/ui/input'
import { useToast } from '../../components/ui/toast'
import {
  useMemberCandidates,
  useSpaceMemberRemove,
  useSpaceMemberUpsert,
  useSpaceMembers,
  useUpdateSpace,
} from './api'

type SpaceVisibility = 'PRIVATE' | 'MEMBERS'

/**
 * The space settings dialog: name, icon, visibility and members. The
 * caller gates it — only the space owner and admins may manage a space
 * (API§2.3). `PUBLIC` visibility is deliberately not offered (Q-021).
 *
 * Without `open` the dialog owns its state and renders its trigger button
 * (the space page); with `open`/`onOpenChange` the caller controls it (the
 * Space menu, FE§8.3) and no trigger is rendered.
 */
export function SpaceSettingsDialog({
  spaceId,
  spaceName,
  spaceIcon,
  spaceVisibility,
  open: openProp,
  onOpenChange,
}: {
  spaceId: string
  spaceName: string
  spaceIcon?: string | null
  spaceVisibility: 'PRIVATE' | 'MEMBERS' | 'PUBLIC'
  open?: boolean
  onOpenChange?: (open: boolean) => void
}) {
  const { toast } = useToast()
  const [internalOpen, setInternalOpen] = useState(false)
  const open = openProp ?? internalOpen
  const setOpen = onOpenChange ?? setInternalOpen
  const [name, setName] = useState(spaceName)
  const [icon, setIcon] = useState(spaceIcon ?? '')
  // PUBLIC is not offered (Q-021); a legacy PUBLIC space normalises to
  // MEMBERS the next time its owner saves.
  const [visibility, setVisibility] = useState<SpaceVisibility>(
    spaceVisibility === 'PUBLIC' ? 'MEMBERS' : spaceVisibility,
  )

  // Only load the member lists while the dialog is open.
  const loadedId = open ? spaceId : undefined
  const members = useSpaceMembers(loadedId)
  const candidates = useMemberCandidates(loadedId)
  const upsert = useSpaceMemberUpsert(spaceId)
  const remove = useSpaceMemberRemove(spaceId)
  const update = useUpdateSpace()

  const save = () => {
    update.mutate(
      { id: spaceId, name: name.trim(), icon: icon.trim() || null, visibility },
      {
        onSuccess: () => {
          toast('Space updated')
          setOpen(false)
        },
        onError: () => toast('Could not save space'),
      },
    )
  }

  return (
    <Dialog open={open} onOpenChange={setOpen}>
      {openProp === undefined && (
        <DialogTrigger asChild>
          <button
            type="button"
            className="rounded-control px-2 py-1 text-sm text-text-muted hover:bg-bg-hover hover:text-text"
            aria-label="Space settings"
            data-testid="space-settings-button"
          >
            Settings
          </button>
        </DialogTrigger>
      )}
      <DialogContent className="max-w-md">
        <DialogTitle className="mb-3 text-base font-semibold">Space settings</DialogTitle>

        <form
          onSubmit={(event) => {
            event.preventDefault()
            save()
          }}
          className="flex flex-col gap-3"
        >
          <label className="flex flex-col gap-1 text-sm">
            Name
            <Input value={name} maxLength={100} onChange={(event) => setName(event.target.value)} />
          </label>
          <label className="flex flex-col gap-1 text-sm">
            Icon
            <Input
              value={icon}
              maxLength={32}
              placeholder="Optional emoji"
              onChange={(event) => setIcon(event.target.value)}
            />
          </label>
          <label className="flex flex-col gap-1 text-sm">
            Visibility
            <select
              value={visibility}
              onChange={(event) => setVisibility(event.target.value as SpaceVisibility)}
              className="rounded-control border border-border-strong bg-raised px-2 py-1.5 text-sm"
              data-testid="space-visibility"
            >
              <option value="PRIVATE">Private — only members can see it</option>
              <option value="MEMBERS">Members — any signed-in user can see it</option>
            </select>
          </label>
          <Button type="submit" disabled={!name.trim() || update.isPending}>
            Save
          </Button>
        </form>

        <div className="mt-5 border-t border-border pt-4">
          <h3 className="mb-2 text-sm font-semibold">Members</h3>
          {members.isLoading ? (
            <Skeleton />
          ) : (
            <ul className="flex flex-col gap-1.5" data-testid="member-list">
              {members.data?.map((member) => (
                <li key={member.user.id} className="flex items-center gap-2 text-sm">
                  <span className="flex-1 truncate">
                    {member.user.displayName}
                    {member.user.username ? ` @${member.user.username}` : ''}
                  </span>
                  {member.role === 'OWNER' ? (
                    <span className="text-xs text-text-muted">Owner</span>
                  ) : (
                    <>
                      <select
                        value={member.role}
                        onChange={(event) =>
                          upsert.mutate(
                            {
                              userId: member.user.id,
                              role: event.target.value as 'EDITOR' | 'VIEWER',
                            },
                            { onError: () => toast('Could not change role') },
                          )
                        }
                        className="rounded-control border border-border-strong bg-raised px-1 py-0.5 text-xs"
                        aria-label={`Role of ${member.user.displayName}`}
                      >
                        <option value="EDITOR">Editor</option>
                        <option value="VIEWER">Viewer</option>
                      </select>
                      <button
                        type="button"
                        className="text-xs text-text-muted hover:text-danger"
                        aria-label={`Remove ${member.user.displayName}`}
                        onClick={() =>
                          remove.mutate(member.user.id, {
                            onError: () => toast('Could not remove member'),
                          })
                        }
                      >
                        Remove
                      </button>
                    </>
                  )}
                </li>
              ))}
            </ul>
          )}

          {candidates.data && candidates.data.length > 0 && (
            <div className="mt-3">
              <p className="mb-1 text-xs text-text-muted">Add a member</p>
              <div className="flex flex-wrap gap-1.5">
                {candidates.data.map((candidate) => (
                  <button
                    key={candidate.id}
                    type="button"
                    className="rounded-control border border-border px-2 py-0.5 text-xs hover:bg-bg-hover"
                    onClick={() =>
                      upsert.mutate(
                        { userId: candidate.id, role: 'EDITOR' },
                        { onError: () => toast('Could not add member') },
                      )
                    }
                  >
                    + {candidate.displayName}
                  </button>
                ))}
              </div>
            </div>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}
