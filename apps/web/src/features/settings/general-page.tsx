import { useEffect, useState, type FormEvent } from 'react'
import { Button } from '../../components/ui/button'
import { Input } from '../../components/ui/input'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { SettingsLayout } from './settings-layout'
import { ExportDialog } from '../importexport/export-dialog'
import { ImportDialog } from '../importexport/import-dialog'
import { saveErrorMessage, useSettings, useUpdateSettings } from './api'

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
  const [exporting, setExporting] = useState(false)
  const [recreating, setRecreating] = useState(false)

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
        onError: (err) => setError(saveErrorMessage(err)),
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

        <div className="mt-8 flex flex-col gap-1 border-t border-border pt-4">
          <h2 className="text-sm font-semibold text-text">Workspace export</h2>
          <p className="text-xs text-text-muted">Export every space as a Markdown ZIP archive.</p>
          <Button
            className="self-start"
            data-testid="workspace-export-button"
            onClick={() => setExporting(true)}
          >
            Export workspace
          </Button>
        </div>
        {exporting ? (
          <ExportDialog target={{ kind: 'workspace' }} onClose={() => setExporting(false)} />
        ) : null}

        <div className="mt-8 flex flex-col gap-1 border-t border-border pt-4">
          <h2 className="text-sm font-semibold text-text">Import</h2>
          <p className="text-xs text-text-muted">
            A Thicket ZIP brings its spaces back as private spaces you own.
          </p>
          <Button
            className="self-start"
            data-testid="recreate-spaces-button"
            onClick={() => setRecreating(true)}
          >
            Recreate spaces from a ZIP
          </Button>
        </div>
        {recreating ? (
          <ImportDialog target={{ kind: 'recreate' }} onClose={() => setRecreating(false)} />
        ) : null}
      </div>
    </SettingsLayout>
  )
}
