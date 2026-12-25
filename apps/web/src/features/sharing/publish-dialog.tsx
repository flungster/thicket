import { useState } from 'react'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { copyToClipboard } from '../../lib/clipboard'
import { ApiError } from '../../api/client'
import { usePage } from '../pages/api'
import {
  isExpired,
  toIsoValue,
  usePageShare,
  usePublishPage,
  useUnpublishShare,
  useUpdateShare,
} from './api'

/** Formats a share expiry for display. */
function formatExpiry(iso: string): string {
  return new Date(iso).toLocaleString()
}

/**
 * PublishDialog (FE§3, API§2.8): publishes the page, or manages its live
 * share — copy the link, set or remove the password and the expiry,
 * unpublish. Publishing also covers all subpages; the dialog says so.
 */
export function PublishDialog({ pageId, onClose }: { pageId: string; onClose: () => void }) {
  const { data: page } = usePage(pageId)
  const { data: share } = usePageShare(pageId)
  const publish = usePublishPage()
  const update = useUpdateShare(pageId)
  const unpublish = useUnpublishShare(pageId)
  const { toast } = useToast()

  const [password, setPassword] = useState('')
  const [expiry, setExpiryInput] = useState('')

  const fail = (what: string) => (err: unknown) => {
    toast(what, err instanceof ApiError ? err.message : undefined)
  }

  const publishPage = () => {
    publish.mutate(
      {
        pageId,
        ...(password !== '' ? { password } : {}),
        ...(toIsoValue(expiry) !== null ? { expiresAt: toIsoValue(expiry)! } : {}),
      },
      { onSuccess: () => onClose(), onError: fail('Could not publish the page') },
    )
  }

  const copyLink = async () => {
    if (!share) return
    const copied = await copyToClipboard(share.url) // modern API, execCommand fallback (R5-F25)
    toast(copied ? 'Link copied' : 'Could not copy the link')
  }

  const setExpiry = () => {
    if (!share) return
    const iso = toIsoValue(expiry)
    if (iso === null) return
    update.mutate(
      { shareId: share.id, body: { expiresAt: iso } },
      { onSuccess: () => setExpiryInput(''), onError: fail('Could not update the share') },
    )
  }

  const setPasswordHash = () => {
    if (!share) return
    update.mutate(
      { shareId: share.id, body: { password } },
      { onSuccess: () => setPassword(''), onError: fail('Could not update the share') },
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent data-testid="publish-dialog">
        <DialogTitle>Publish “{page?.title || 'Untitled'}”</DialogTitle>
        <DialogDescription className="text-sm text-text-muted">
          {share
            ? 'People with the link can see this page and all its subpages.'
            : 'Publishing shares this page and all its subpages with anyone who has the link.'}
        </DialogDescription>
        {page?.isCollection && (
          <p data-testid="collection-note" className="mt-1 text-sm text-text-muted">
            A published collection shows its title, body and a plain list of its rows — no columns
            or values.
          </p>
        )}

        {share ? (
          <div className="mt-3 flex flex-col gap-3">
            {isExpired(share) && (
              <p data-testid="expired-note" className="text-sm text-danger">
                This share expired on {formatExpiry(share.expiresAt!)}.
              </p>
            )}
            <div className="flex items-center gap-2">
              <Input
                data-testid="share-url"
                readOnly
                value={share.url}
                onFocus={(event) => event.target.select()}
              />
              <Button data-testid="copy-link" onClick={copyLink}>
                Copy link
              </Button>
            </div>

            <div className="flex flex-col gap-1">
              <Label>Password</Label>
              {share.hasPassword ? (
                <div className="flex items-center gap-2 text-sm">
                  <span className="text-text-muted">A password is set.</span>
                  <Button
                    variant="ghost"
                    data-testid="remove-password"
                    disabled={update.isPending}
                    onClick={() =>
                      update.mutate(
                        { shareId: share.id, body: { password: null } },
                        { onError: fail('Could not update the share') },
                      )
                    }
                  >
                    Remove
                  </Button>
                </div>
              ) : (
                <div className="flex items-center gap-2">
                  <Input
                    type="password"
                    aria-label="Share password"
                    placeholder="At least 10 characters"
                    value={password}
                    onChange={(event) => setPassword(event.target.value)}
                  />
                  <Button
                    data-testid="set-password"
                    disabled={password === '' || update.isPending}
                    onClick={setPasswordHash}
                  >
                    Set
                  </Button>
                </div>
              )}
            </div>

            <div className="flex flex-col gap-1">
              <Label>Expires</Label>
              {share.expiresAt !== null ? (
                <div className="flex items-center gap-2 text-sm">
                  <span className="text-text-muted">{formatExpiry(share.expiresAt)}</span>
                  <Button
                    variant="ghost"
                    data-testid="remove-expiry"
                    disabled={update.isPending}
                    onClick={() =>
                      update.mutate(
                        { shareId: share.id, body: { expiresAt: null } },
                        { onError: fail('Could not update the share') },
                      )
                    }
                  >
                    Remove
                  </Button>
                </div>
              ) : (
                <div className="flex items-center gap-2">
                  <Input
                    type="datetime-local"
                    aria-label="Share expiry"
                    value={expiry}
                    onChange={(event) => setExpiryInput(event.target.value)}
                  />
                  <Button
                    data-testid="set-expiry"
                    disabled={expiry === '' || update.isPending}
                    onClick={setExpiry}
                  >
                    Set
                  </Button>
                </div>
              )}
            </div>

            <Button
              variant="danger"
              data-testid="unpublish"
              disabled={unpublish.isPending}
              onClick={() =>
                unpublish.mutate(share.id, {
                  onSuccess: onClose,
                  onError: fail('Could not unpublish'),
                })
              }
            >
              Unpublish
            </Button>
          </div>
        ) : (
          <div className="mt-3 flex flex-col gap-3">
            <div className="flex flex-col gap-1">
              <Label>Password (optional)</Label>
              <Input
                type="password"
                aria-label="Share password"
                placeholder="At least 10 characters"
                value={password}
                onChange={(event) => setPassword(event.target.value)}
              />
            </div>
            <div className="flex flex-col gap-1">
              <Label>Expires (optional)</Label>
              <Input
                type="datetime-local"
                aria-label="Share expiry"
                value={expiry}
                onChange={(event) => setExpiryInput(event.target.value)}
              />
            </div>
            <Button
              variant="primary"
              data-testid="publish-button"
              disabled={publish.isPending}
              onClick={publishPage}
            >
              Publish
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}
