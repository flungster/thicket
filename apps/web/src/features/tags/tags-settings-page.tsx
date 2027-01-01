import { useEffect, useState, type FormEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { queryKeys } from '../../api/query-key'
import { ApiError } from '../../api/client'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { Skeleton } from '../../components/ui/skeleton'
import { useJob } from '../collections/api'
import { useDeleteTag, useMergeTags, useRenameTag, useTags } from './api'
import { SettingsLayout } from '../settings/settings-layout'

/** The text of a failed action: the server's message when there is one. */
function actionErrorMessage(err: unknown): string {
  if (err instanceof ApiError) return err.message
  return 'The tag change could not start.'
}

/**
 * TagsSettingsPage (/settings/tags, polish.md story 34): the admin table of
 * tags with rename, merge and delete. Each action enqueues a TAG_CHANGE
 * job (API§2.6); the page polls it and refreshes the list when it finishes.
 */
export function TagsSettingsPage() {
  const tags = useTags()
  const qc = useQueryClient()
  const { toast } = useToast()

  // The running tag-change job, if any; the table refreshes when it ends.
  const [jobId, setJobId] = useState<string | null>(null)
  const job = useJob(jobId)
  useEffect(() => {
    const status = job.data?.status
    if (!status || status === 'QUEUED' || status === 'RUNNING') return
    void qc.invalidateQueries({ queryKey: queryKeys.tags })
    if (status === 'FAILED') toast(job.data?.error || 'The tag change failed.')
    setJobId(null)
  }, [job.data, qc, toast])

  // Inline rename state: the tag being edited and its draft value.
  const [renaming, setRenaming] = useState<string | null>(null)
  const [renameTo, setRenameTo] = useState('')
  // Merge and delete dialogs.
  const [merging, setMerging] = useState<string | null>(null)
  const [mergeInto, setMergeInto] = useState('')
  const [deleting, setDeleting] = useState<string | null>(null)
  // The last failed action's message, shown above the table.
  const [actionError, setActionError] = useState<string | null>(null)

  const rename = useRenameTag()
  const merge = useMergeTags()
  const remove = useDeleteTag()
  const pending = rename.isPending || merge.isPending || remove.isPending

  function start(id: string) {
    setJobId(id)
  }

  function onError(err: unknown) {
    setActionError(actionErrorMessage(err))
  }

  function submitRename(e: FormEvent) {
    e.preventDefault()
    if (!renaming || renameTo.trim() === '' || pending) return
    setActionError(null)
    rename.mutate(
      { name: renaming, to: renameTo.trim() },
      {
        onSuccess: (res) => {
          setRenaming(null)
          setRenameTo('')
          start(res.jobId)
        },
        onError,
      },
    )
  }

  function submitMerge() {
    if (!merging || mergeInto === '' || pending) return
    setActionError(null)
    merge.mutate(
      { name: merging, into: mergeInto },
      {
        onSuccess: (res) => {
          setMerging(null)
          setMergeInto('')
          start(res.jobId)
        },
        onError,
      },
    )
  }

  function submitDelete() {
    if (!deleting || pending) return
    setActionError(null)
    remove.mutate(
      { name: deleting },
      {
        onSuccess: (res) => {
          setDeleting(null)
          start(res.jobId)
        },
        onError,
      },
    )
  }

  const items = tags.data ?? []

  return (
    <SettingsLayout>
      <section className="flex flex-col gap-4" data-testid="tags-settings">
        <div>
          <h2 className="text-base font-semibold text-text">Tags</h2>
          <p className="mt-1 text-sm text-text-muted">
            Tags are shared by all spaces. Renaming and merging rewrite the pages that carry a tag;
            pages open in the editor are left alone until the editor leaves.
          </p>
        </div>

        {actionError !== null && (
          <p role="alert" className="text-sm text-danger" data-testid="tag-action-error">
            {actionError}
          </p>
        )}

        {tags.isPending ? (
          <Skeleton />
        ) : (
          <table className="w-full text-sm" data-testid="tags-table">
            <thead>
              <tr className="border-b border-border text-left text-text-muted">
                <th className="py-2 font-medium">Tag</th>
                <th className="py-2 font-medium">Pages</th>
                <th className="py-2" />
              </tr>
            </thead>
            <tbody>
              {items.map((tag) => (
                <tr key={tag.name} className="border-b border-border" data-tag-name={tag.name}>
                  <td className="py-2" data-testid={`tag-name-${tag.name}`}>
                    {renaming === tag.name ? (
                      <form className="flex items-center gap-2" onSubmit={submitRename}>
                        <Label className="sr-only" htmlFor={`rename-${tag.name}`}>
                          New name for {tag.name}
                        </Label>
                        <Input
                          id={`rename-${tag.name}`}
                          value={renameTo}
                          onChange={(e) => setRenameTo(e.target.value)}
                          className="h-8 w-48"
                          data-testid="rename-input"
                          autoFocus
                        />
                        <Button type="submit" disabled={pending} data-testid="rename-save">
                          Save
                        </Button>
                        <Button
                          type="button"
                          variant="ghost"
                          data-testid="rename-cancel"
                          onClick={() => {
                            setRenaming(null)
                            setRenameTo('')
                          }}
                        >
                          Cancel
                        </Button>
                      </form>
                    ) : (
                      tag.name
                    )}
                  </td>
                  <td className="py-2 text-text-muted">{tag.pageCount}</td>
                  <td className="py-2">
                    <div className="flex justify-end gap-1">
                      <Button
                        variant="ghost"
                        data-testid={`rename-button-${tag.name}`}
                        onClick={() => {
                          setRenaming(tag.name)
                          setRenameTo(tag.name)
                        }}
                      >
                        Rename
                      </Button>
                      <Button
                        variant="ghost"
                        data-testid={`merge-button-${tag.name}`}
                        onClick={() => {
                          setMerging(tag.name)
                          setMergeInto('')
                        }}
                      >
                        Merge
                      </Button>
                      <Button
                        variant="ghost"
                        data-testid={`delete-button-${tag.name}`}
                        onClick={() => setDeleting(tag.name)}
                      >
                        Delete
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>

      <Dialog open={merging !== null} onOpenChange={(open) => !open && setMerging(null)}>
        <DialogContent>
          <DialogTitle>Merge “{merging}”</DialogTitle>
          <DialogDescription>
            Every page tagged “{merging}” will carry the target tag instead.
          </DialogDescription>
          <div className="flex flex-col gap-2">
            <Label htmlFor="merge-into">Merge into</Label>
            <select
              id="merge-into"
              className="h-9 rounded-control border border-border-strong bg-raised px-2 text-sm text-text"
              value={mergeInto}
              data-testid="merge-select"
              onChange={(e) => setMergeInto(e.target.value)}
            >
              <option value="">Choose a tag…</option>
              {items
                .filter((t) => t.name !== merging)
                .map((t) => (
                  <option key={t.name} value={t.name}>
                    {t.name}
                  </option>
                ))}
            </select>
          </div>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setMerging(null)}>
              Cancel
            </Button>
            <Button
              disabled={mergeInto === '' || pending}
              data-testid="merge-confirm"
              onClick={submitMerge}
            >
              Merge
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog open={deleting !== null} onOpenChange={(open) => !open && setDeleting(null)}>
        <DialogContent>
          <DialogTitle>Delete “{deleting}”?</DialogTitle>
          <DialogDescription>
            The tag is removed from every page. This cannot be undone from the app.
          </DialogDescription>
          <div className="flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setDeleting(null)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              data-testid="delete-confirm"
              disabled={pending}
              onClick={submitDelete}
            >
              Delete
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </SettingsLayout>
  )
}
