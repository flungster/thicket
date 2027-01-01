import { useEffect, useRef, useState, type FormEvent } from 'react'
import { markMaintenance } from '../../api/maintenance'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Skeleton } from '../../components/ui/skeleton'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { SettingsLayout } from './settings-layout'
import {
  downloadBackup,
  formatBackupDate,
  formatBackupSize,
  saveErrorMessage,
  useBackups,
  useCreateBackup,
  useDeleteBackup,
  useRestoreBackup,
  useSettings,
  useUpdateSettings,
  useUploadBackup,
  type Backup,
  type BackupList,
} from './api'

// The settings keys this page edits (CFG§2 "Backups"): the daily backup
// schedule and the scheduled Markdown export it shares the page with.
const SETTING_KEYS = [
  'backup.enabled',
  'backup.time',
  'backup.keep',
  'export.scheduled_markdown_enabled',
  'export.scheduled_markdown_time',
  'export.scheduled_markdown_keep',
] as const

const KIND_LABELS: Record<string, string> = {
  SCHEDULED: 'Scheduled',
  MANUAL: 'Manual',
  PRE_UPGRADE: 'Pre-upgrade',
  PRE_RESTORE: 'Pre-restore',
}

/**
 * BackupsPage (/settings/backups, frontend.md "Backups, maintenance and
 * system pages"): the backup and scheduled-export settings, "Back up now",
 * the archive list with download, delete, restore and upload, and the
 * outcome of the last restore.
 */
export function BackupsPage() {
  const settings = useSettings()
  const [draft, setDraft] = useState<Record<string, string>>({})
  const [dirty, setDirty] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const update = useUpdateSettings()
  const { toast } = useToast()

  useEffect(() => {
    if (!settings.data || dirty) return
    const next: Record<string, string> = {}
    for (const key of SETTING_KEYS) next[key] = String(settings.data[key] ?? '')
    setDraft(next)
  }, [settings.data, dirty])

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    const values: Record<string, unknown> = {}
    for (const key of SETTING_KEYS) {
      const raw = draft[key] ?? ''
      const current = String(settings.data?.[key] ?? '')
      if (raw === current) continue
      values[key] = key.endsWith('_enabled')
        ? raw === 'true'
        : key.endsWith('_keep')
          ? Number(raw)
          : raw
    }
    if (Object.keys(values).length === 0) return
    update.mutate(values, {
      onSuccess: () => {
        setDirty(false)
        toast('Settings saved.')
      },
      onError: (err) => setError(saveErrorMessage(err)),
    })
  }

  if (!settings.data) return null
  return (
    <SettingsLayout>
      <div data-testid="backups-page">
        <h2 className="text-lg font-semibold text-text">Backups</h2>
        <p className="mt-1 text-xs text-text-muted">
          Backups capture the database and the uploaded files. The scheduled Markdown ZIP of every
          space lands in /data/exports/scheduled on the server.
        </p>
        <form onSubmit={submit} className="mt-4 flex flex-col gap-5">
          <h3 className="text-sm font-medium text-text">Instance backups</h3>
          <label className="flex items-center gap-2 text-sm text-text">
            <input
              type="checkbox"
              data-testid="backup.enabled"
              checked={draft['backup.enabled'] === 'true'}
              onChange={(e) => {
                setDraft((d) => ({ ...d, 'backup.enabled': String(e.target.checked) }))
                setDirty(true)
              }}
            />
            Run a backup daily
          </label>
          <div className="flex flex-col gap-1">
            <Label htmlFor="backup.time">Run at</Label>
            <Input
              id="backup.time"
              data-testid="backup.time"
              type="text"
              placeholder="03:00"
              value={draft['backup.time'] ?? ''}
              onChange={(e) => {
                setDraft((d) => ({ ...d, 'backup.time': e.target.value }))
                setDirty(true)
              }}
              className="max-w-40"
            />
            <p className="text-xs text-text-muted">Time of day (24 h, server time zone).</p>
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="backup.keep">Keep</Label>
            <Input
              id="backup.keep"
              data-testid="backup.keep"
              type="number"
              min={1}
              max={365}
              value={draft['backup.keep'] ?? ''}
              onChange={(e) => {
                setDraft((d) => ({ ...d, 'backup.keep': e.target.value }))
                setDirty(true)
              }}
              className="max-w-40"
            />
            <p className="text-xs text-text-muted">
              Number of daily backups to keep, 1-365. Manual backups are never deleted.
            </p>
          </div>

          <h3 className="text-sm font-medium text-text">Scheduled Markdown export</h3>
          <label className="flex items-center gap-2 text-sm text-text">
            <input
              type="checkbox"
              data-testid="export.scheduled_markdown_enabled"
              checked={draft['export.scheduled_markdown_enabled'] === 'true'}
              onChange={(e) => {
                setDraft((d) => ({
                  ...d,
                  'export.scheduled_markdown_enabled': String(e.target.checked),
                }))
                setDirty(true)
              }}
            />
            Run the scheduled export daily
          </label>
          <div className="flex flex-col gap-1">
            <Label htmlFor="export.scheduled_markdown_time">Run at</Label>
            <Input
              id="export.scheduled_markdown_time"
              data-testid="export.scheduled_markdown_time"
              type="text"
              placeholder="04:00"
              value={draft['export.scheduled_markdown_time'] ?? ''}
              onChange={(e) => {
                setDraft((d) => ({ ...d, 'export.scheduled_markdown_time': e.target.value }))
                setDirty(true)
              }}
              className="max-w-40"
            />
            <p className="text-xs text-text-muted">Time of day (24 h, server time zone).</p>
          </div>
          <div className="flex flex-col gap-1">
            <Label htmlFor="export.scheduled_markdown_keep">Keep</Label>
            <Input
              id="export.scheduled_markdown_keep"
              data-testid="export.scheduled_markdown_keep"
              type="number"
              min={1}
              max={30}
              value={draft['export.scheduled_markdown_keep'] ?? ''}
              onChange={(e) => {
                setDraft((d) => ({ ...d, 'export.scheduled_markdown_keep': e.target.value }))
                setDirty(true)
              }}
              className="max-w-40"
            />
            <p className="text-xs text-text-muted">
              Number of archives to keep, 1-30. Older ones are deleted.
            </p>
          </div>
          {error && (
            <p className="text-sm text-danger" data-testid="settings-error">
              {error}
            </p>
          )}
          <Button type="submit" className="self-start" disabled={update.isPending || !dirty}>
            Save
          </Button>
        </form>

        <Archives />
      </div>
    </SettingsLayout>
  )
}

/** The archive list with its actions (API§2.11). */
function Archives() {
  const backups = useBackups()
  const create = useCreateBackup()
  const remove = useDeleteBackup()
  const upload = useUploadBackup()
  const restore = useRestoreBackup()
  const { toast } = useToast()
  const fileInput = useRef<HTMLInputElement>(null)

  const [toDelete, setToDelete] = useState<Backup | null>(null)
  const [toRestore, setToRestore] = useState<Backup | null>(null)
  const [confirmText, setConfirmText] = useState('')
  // While a manual backup runs, the listing refreshes until the archive shows.
  const [waitFor, setWaitFor] = useState(0)

  const items = backups.data?.items ?? []
  useEffect(() => {
    if (waitFor === 0 || items.length >= waitFor) {
      if (waitFor !== 0 && items.length >= waitFor) setWaitFor(0)
      return
    }
    const id = window.setInterval(() => void backups.refetch(), 2_000)
    return () => window.clearInterval(id)
  }, [waitFor, items.length, backups])

  function backUpNow() {
    setWaitFor(items.length + 1)
    create.mutate(undefined, {
      onSuccess: () => toast('Backup started.'),
      onError: (err) => toast(err instanceof Error ? err.message : 'Backup failed.'),
    })
  }

  function onUploadSelected(files: FileList | null) {
    const file = files?.[0]
    if (!file) return
    upload.mutate(file, {
      onSuccess: () => toast('Backup uploaded.'),
      onError: (err) =>
        toast(err instanceof Error ? err.message : 'The archive is not a valid backup.'),
    })
    if (fileInput.current) fileInput.current.value = ''
  }

  const last = backups.data?.lastRestore

  return (
    <section className="mt-8 flex flex-col gap-3" data-testid="backup-archives">
      <h3 className="text-sm font-medium text-text">Archives</h3>
      <div className="flex flex-wrap items-center gap-2">
        <Button
          data-testid="backup-now"
          onClick={backUpNow}
          disabled={create.isPending || waitFor > 0}
        >
          {waitFor > 0 ? 'Backing up…' : 'Back up now'}
        </Button>
        <Button
          data-testid="upload-backup"
          onClick={() => fileInput.current?.click()}
          disabled={upload.isPending}
        >
          {upload.isPending ? 'Uploading…' : 'Upload backup'}
        </Button>
        <input
          ref={fileInput}
          type="file"
          accept=".zip"
          className="hidden"
          data-testid="upload-backup-file"
          onChange={(e) => onUploadSelected(e.target.files)}
        />
      </div>

      {last && <LastRestore last={last} />}

      {backups.isPending && <Skeleton />}
      {backups.data && items.length === 0 && (
        <p className="text-sm text-text-muted">No backups yet.</p>
      )}
      <ul className="flex flex-col gap-2">
        {items.map((item) => (
          <li
            key={item.name}
            data-testid="backup-item"
            className="flex flex-wrap items-center gap-3 rounded border border-border bg-bg-subtle px-3 py-2"
          >
            <div className="flex min-w-0 flex-1 flex-col">
              <span className="truncate text-sm text-text" title={item.name}>
                {formatBackupDate(item.createdAt)}
              </span>
              <span className="text-xs text-text-muted">
                {KIND_LABELS[item.kind] ?? item.kind} · {formatBackupSize(item.sizeBytes)} ·{' '}
                {item.appVersion}
              </span>
            </div>
            <div className="flex gap-2">
              <Button onClick={() => void downloadBackup(item.name)}>Download</Button>
              <Button onClick={() => setToDelete(item)}>Delete</Button>
              <Button onClick={() => setToRestore(item)}>Restore backup</Button>
            </div>
          </li>
        ))}
      </ul>

      <Dialog open={toDelete !== null} onOpenChange={(open) => !open && setToDelete(null)}>
        <DialogContent className="max-w-md">
          <DialogTitle>Delete backup</DialogTitle>
          <DialogDescription>Delete {toDelete?.name}? This cannot be undone.</DialogDescription>
          <div className="flex justify-end gap-2">
            <Button onClick={() => setToDelete(null)}>Cancel</Button>
            <Button
              data-testid="confirm-delete"
              disabled={remove.isPending}
              onClick={() =>
                toDelete &&
                remove.mutate(toDelete.name, {
                  onSuccess: () => {
                    toast('Backup deleted.')
                    setToDelete(null)
                  },
                  onError: (err) => toast(err instanceof Error ? err.message : 'Delete failed.'),
                })
              }
            >
              Delete
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <Dialog
        open={toRestore !== null}
        onOpenChange={(open) => {
          if (!open) {
            setToRestore(null)
            setConfirmText('')
          }
        }}
      >
        <DialogContent className="max-w-md">
          <DialogTitle>Restore backup</DialogTitle>
          <DialogDescription>
            Restoring {toRestore?.name} replaces the whole installation: everything since the backup
            is lost, everyone is signed out, and published links, users and space members return as
            they were, so check them afterwards. The instance is offline while the restore runs.
          </DialogDescription>
          <div className="flex flex-col gap-2">
            <Label htmlFor="restore-confirm">Type RESTORE to continue</Label>
            <Input
              id="restore-confirm"
              data-testid="restore-confirm"
              value={confirmText}
              onChange={(e) => setConfirmText(e.target.value)}
            />
          </div>
          <div className="flex justify-end gap-2">
            <Button
              onClick={() => {
                setToRestore(null)
                setConfirmText('')
              }}
            >
              Cancel
            </Button>
            <Button
              data-testid="confirm-restore"
              disabled={confirmText !== 'RESTORE' || restore.isPending}
              onClick={() =>
                toRestore &&
                restore.mutate(
                  { name: toRestore.name, confirm: confirmText },
                  {
                    onSuccess: () => {
                      setToRestore(null)
                      setConfirmText('')
                      // The server is already in maintenance; show the screen now.
                      markMaintenance()
                      toast('Restore started. The instance will be back shortly.')
                    },
                    onError: (err) => toast(err instanceof Error ? err.message : 'Restore failed.'),
                  },
                )
              }
            >
              Restore
            </Button>
          </div>
        </DialogContent>
      </Dialog>
    </section>
  )
}

/** The outcome of the last restore, when the journal has one. */
function LastRestore({ last }: { last: NonNullable<BackupList['lastRestore']> }) {
  const text =
    last.state === 'running'
      ? `Restore of ${last.backupName} is running.`
      : last.state === 'committed'
        ? `Restored ${last.backupName}${last.finishedAt ? ` at ${formatBackupDate(last.finishedAt)}` : ''}.`
        : `Restore of ${last.backupName} failed${last.error ? `: ${last.error}` : '.'}`
  return (
    <p className="text-sm text-text-muted" data-testid="last-restore" data-state={last.state}>
      {text}
    </p>
  )
}
