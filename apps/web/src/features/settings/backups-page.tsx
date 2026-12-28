import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { SettingsLayout } from './settings-layout'
import { saveErrorMessage, useSettings, useUpdateSettings } from './api'

/**
 * BackupsPage (/settings/backups, CFG§2 "Backups"): the scheduled Markdown
 * export — when it runs and how many archives it keeps. Archives land in
 * /data/exports/scheduled on the server.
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
    setDraft({
      'export.scheduled_markdown_enabled': String(
        settings.data['export.scheduled_markdown_enabled'] ?? false,
      ),
      'export.scheduled_markdown_time': String(
        settings.data['export.scheduled_markdown_time'] ?? '',
      ),
      'export.scheduled_markdown_keep': String(
        settings.data['export.scheduled_markdown_keep'] ?? '',
      ),
    })
  }, [settings.data, dirty])

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    const values: Record<string, unknown> = {}
    for (const key of [
      'export.scheduled_markdown_enabled',
      'export.scheduled_markdown_time',
      'export.scheduled_markdown_keep',
    ]) {
      const raw = draft[key] ?? ''
      const current = String(settings.data?.[key] ?? '')
      if (raw === current) continue
      values[key] =
        key === 'export.scheduled_markdown_enabled'
          ? raw === 'true'
          : key === 'export.scheduled_markdown_keep'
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
          A scheduled Markdown ZIP of every space, written to /data/exports/scheduled on the server.
        </p>
        <form onSubmit={submit} className="mt-4 flex flex-col gap-5">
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
                setDraft((d) => ({
                  ...d,
                  'export.scheduled_markdown_time': e.target.value,
                }))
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
                setDraft((d) => ({
                  ...d,
                  'export.scheduled_markdown_keep': e.target.value,
                }))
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
      </div>
    </SettingsLayout>
  )
}
