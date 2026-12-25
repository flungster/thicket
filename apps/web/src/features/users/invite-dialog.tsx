import { useState, type FormEvent } from 'react'
import { Dialog, DialogContent, DialogTitle, DialogTrigger } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Button } from '../../components/ui/button'
import { useToast } from '../../components/ui/toast'
import { copyToClipboard } from '../../lib/clipboard'
import { useCreateInvite } from './api'

/**
 * InviteDialog (/settings/users): creates an invite and shows its link once
 * (API§2.8), with a copy button. The link carries the token, so it never
 * comes back from the server afterwards.
 */
export function InviteDialog() {
  const [open, setOpen] = useState(false)
  const [role, setRole] = useState<'ADMIN' | 'MEMBER'>('MEMBER')
  const [email, setEmail] = useState('')
  const [link, setLink] = useState<string | null>(null)
  const createInvite = useCreateInvite()
  const { toast } = useToast()

  function submit(e: FormEvent) {
    e.preventDefault()
    createInvite.mutate(
      {
        role,
        ...(email.trim() ? { email: email.trim() } : {}),
      },
      {
        onSuccess: (created) => setLink(created.url),
        onError: () => toast('Could not create invite.'),
      },
    )
  }

  function close(next: boolean) {
    setOpen(next)
    if (!next) {
      setLink(null)
      setEmail('')
      setRole('MEMBER')
    }
  }

  async function copy() {
    if (!link) return
    const copied = await copyToClipboard(link) // modern API, execCommand fallback (R5-F25)
    toast(copied ? 'Link copied.' : 'Could not copy the link.')
  }

  return (
    <Dialog open={open} onOpenChange={close}>
      <DialogTrigger asChild>
        <Button type="button" variant="primary" data-testid="invite-button">
          Invite user
        </Button>
      </DialogTrigger>
      <DialogContent>
        <DialogTitle className="text-base font-semibold">Invite user</DialogTitle>
        {link ? (
          <div className="mt-3 flex flex-col gap-3" data-testid="invite-link-view">
            <p className="text-sm text-text-muted">
              Send this link once; it cannot be shown again.
            </p>
            <code
              className="rounded-control border border-border bg-bg-hover px-3 py-2 text-sm break-all"
              data-testid="invite-link"
            >
              {link}
            </code>
            <div className="flex justify-end gap-2">
              <Button type="button" onClick={copy} data-testid="copy-link">
                Copy
              </Button>
              <Button type="button" variant="primary" onClick={() => close(false)}>
                Done
              </Button>
            </div>
          </div>
        ) : (
          <form onSubmit={submit} className="mt-3 flex flex-col gap-3">
            <label className="flex flex-col gap-1 text-sm" htmlFor="invite-role">
              Role
              <select
                id="invite-role"
                value={role}
                onChange={(e) => setRole(e.target.value as 'ADMIN' | 'MEMBER')}
                className="rounded-control border border-border bg-bg px-2 py-1 text-sm"
              >
                <option value="MEMBER">Member</option>
                <option value="ADMIN">Admin</option>
              </select>
            </label>
            <label className="flex flex-col gap-1 text-sm" htmlFor="invite-email">
              Restrict to email (optional)
              <Input
                id="invite-email"
                type="email"
                value={email}
                onChange={(e) => setEmail(e.target.value)}
                placeholder="Anyone with the link"
              />
            </label>
            <Button
              type="submit"
              variant="primary"
              className="self-end"
              disabled={createInvite.isPending}
            >
              {createInvite.isPending ? 'Creating…' : 'Create invite'}
            </Button>
          </form>
        )}
      </DialogContent>
    </Dialog>
  )
}
