import { useEffect, useState, type FormEvent } from 'react'
import { ApiError } from '../../api/client'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { SettingsLayout } from './settings-layout'
import { useSettings, useUpdateSettings } from './api'

/**
 * GeneralPage (/settings/general): the workspace name (CFG§2 "General").
 * The Users, Backups and System sections live on their own routes.
 */
export function GeneralPage() {
  const settings = useSettings()
  const [name, setName] = useState('')
  const [dirty, setDirty] = useState(false)
  const [error, setError] = useState<string | null>(null)
  const update = useUpdateSettings()
  const { toast } = useToast()

  const serverName = settings.data?.['workspace.name']
  useEffect(() => {
    if (typeof serverName === 'string' && !dirty) setName(serverName)
  }, [serverName, dirty])

  function submit(e: FormEvent) {
    e.preventDefault()
    setError(null)
    update.mutate(
      { 'workspace.name': name.trim() },
      {
        onSuccess: () => {
          setDirty(false)
          toast('Settings saved.')
        },
        onError: (err) => setError(err instanceof ApiError ? err.message : 'Could not save.'),
      },
    )
  }

  if (!settings.data) return null
  return (
    <SettingsLayout>
      <div data-testid="general-page">
        <form onSubmit={submit} className="flex flex-col gap-3">
          <div className="flex flex-col gap-1">
            <Label htmlFor="workspace-name">Workspace name</Label>
            <Input
              id="workspace-name"
              data-testid="workspace-name"
              value={name}
              maxLength={100}
              onChange={(e) => {
                setName(e.target.value)
                setDirty(true)
              }}
            />
            <p className="text-xs text-text-muted">
              The name shown in the sidebar and in exports. 1-100 characters.
            </p>
          </div>
          {error && (
            <p className="text-sm text-danger" data-testid="settings-error">
              {error}
            </p>
          )}
          <Button
            type="submit"
            className="self-start"
            disabled={update.isPending || !dirty || name.trim() === ''}
          >
            Save
          </Button>
        </form>
      </div>
    </SettingsLayout>
  )
}
