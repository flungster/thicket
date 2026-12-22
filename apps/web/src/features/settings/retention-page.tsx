import { useEffect, useState, type FormEvent } from 'react'
import { ApiError } from '../../api/client'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { SettingsLayout } from './settings-layout'
import { useSettings, useUpdateSettings } from './api'

/**
 * RetentionPage (/settings/retention, CFG§2 "Data retention"): the purge
 * windows with a plain-language summary per field. Values are days; 0 means
 * "never" where the setting allows it.
 */

interface RetentionField {
  key: string
  label: string
  /** Plain-language summary (CFG§2). */
  summary: string
  /** 0 is a valid value ("never"/"keep all") for these keys. */
  zeroAllowed: boolean
}

const FIELDS: RetentionField[] = [
  {
    key: 'retention.trash_days',
    label: 'Empty trash after (days)',
    summary:
      'Deleted pages are permanently removed after this many days. Set to 0 to keep them until you empty the trash.',
    zeroAllowed: true,
  },
  {
    key: 'retention.revisions_days',
    label: 'Delete old revisions after (days)',
    summary:
      "Revisions older than this many days are deleted, except each page's newest. Set to 0 to keep all revisions.",
    zeroAllowed: true,
  },
  {
    key: 'retention.sessions_days',
    label: 'Delete old sessions after (days)',
    summary: 'Expired or signed-out sessions are removed after this many days.',
    zeroAllowed: false,
  },
  {
    key: 'retention.jobs_days',
    label: 'Delete finished background jobs after (days)',
    summary: 'Finished jobs and their results are removed after this many days.',
    zeroAllowed: false,
  },
  {
    key: 'retention.page_views_days',
    label: 'Delete page view history after (days)',
    summary: 'Recorded page views older than this many days are removed.',
    zeroAllowed: false,
  },
  {
    key: 'retention.deleted_records_days',
    label: 'Delete other deleted records after (days)',
    summary:
      'Removed memberships, tags, links, invites, favorites and views are deleted after this many days. Set to 0 to keep them.',
    zeroAllowed: true,
  },
  {
    key: 'retention.purge_time',
    label: 'Run the purge daily at',
    summary: 'Time of day (24 h, server time zone) the cleanup job runs.',
    zeroAllowed: false,
  },
]

type Draft = Record<string, string>

export function RetentionPage() {
  const settings = useSettings()
  const [draft, setDraft] = useState<Draft>({})
  const [dirty, setDirty] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const update = useUpdateSettings()
  const { toast } = useToast()

  useEffect(() => {
    if (!settings.data || dirty) return
    const next: Draft = {}
    for (const field of FIELDS) {
      next[field.key] = String(settings.data[field.key] ?? '')
    }
    setDraft(next)
  }, [settings.data, dirty])

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    const values: Record<string, unknown> = {}
    for (const field of FIELDS) {
      const raw = draft[field.key] ?? ''
      const current = String(settings.data?.[field.key] ?? '')
      if (raw === current) continue
      values[field.key] = field.key === 'retention.purge_time' ? raw : Number(raw)
    }
    if (Object.keys(values).length === 0) return
    update.mutate(values, {
      onSuccess: () => {
        setDirty(false)
        toast('Settings saved.')
      },
      onError: (err) => setError(err instanceof ApiError ? err.message : 'Could not save.'),
    })
  }

  if (!settings.data) return null
  return (
    <SettingsLayout>
      <div data-testid="retention-page">
        <h2 className="text-lg font-semibold text-text">Data retention</h2>
        <form onSubmit={submit} className="flex flex-col gap-5">
          {FIELDS.map((field) => (
            <div key={field.key} className="flex flex-col gap-1">
              <Label htmlFor={field.key}>{field.label}</Label>
              <Input
                id={field.key}
                data-testid={field.key}
                type={field.key === 'retention.purge_time' ? 'text' : 'number'}
                min={field.zeroAllowed ? 0 : 1}
                max={field.key === 'retention.purge_time' ? undefined : 3650}
                value={draft[field.key] ?? ''}
                onChange={(e) => {
                  setDraft((d) => ({ ...d, [field.key]: e.target.value }))
                  setDirty(true)
                }}
                className="max-w-40"
              />
              <p className="text-xs text-text-muted">{field.summary}</p>
            </div>
          ))}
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
