import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '../../components/ui/button'
import { useToast } from '../../components/ui/toast'
import { saveErrorMessage, useSettings, useUpdateSettings } from './api'
import { SettingsLayout } from './settings-layout'

/**
 * SystemPage (/settings/system, CFG§2 "System"): the update check switch.
 * THICKET_UPDATE_CHECK is the server-side half; both must be on for the
 * daily GitHub releases check to run.
 */
export function SystemPage() {
  const settings = useSettings()
  const [enabled, setEnabled] = useState<string>('')
  const [dirty, setDirty] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const update = useUpdateSettings()
  const { toast } = useToast()

  useEffect(() => {
    if (settings.data && !dirty) {
      setEnabled(String(settings.data['updates.check_enabled'] ?? 'true'))
    }
  }, [settings.data, dirty])

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    const current = String(settings.data?.['updates.check_enabled'] ?? 'true')
    if (enabled === current) return
    update.mutate(
      { 'updates.check_enabled': enabled === 'true' },
      {
        onSuccess: () => {
          setDirty(false)
          toast('Settings saved.')
        },
        onError: (err) => setError(saveErrorMessage(err)),
      },
    )
  }

  if (!settings.data) return null
  return (
    <SettingsLayout>
      <div data-testid="system-page">
        <h2 className="text-lg font-semibold text-text">System</h2>
        <form onSubmit={submit} className="mt-4 flex flex-col gap-4">
          <div>
            <label className="flex items-center gap-2 text-sm text-text">
              <input
                type="checkbox"
                data-testid="updates.check_enabled"
                checked={enabled === 'true'}
                onChange={(e) => {
                  setEnabled(String(e.target.checked))
                  setDirty(true)
                }}
              />
              Check for updates daily
            </label>
            <p className="text-xs text-text-muted">
              Once a day Thicket looks up the newest release on GitHub to show the update notice. No
              identifying data is sent. Turning this off stops the check entirely.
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
