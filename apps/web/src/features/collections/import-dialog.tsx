import { useState } from 'react'
import type { components } from '../../api/schema'
import { queryKeys } from '../../api/query-key'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { useToast } from '../../components/ui/toast'
import { useQueryClient } from '@tanstack/react-query'
import { importCsv, previewImportCsv, readImportReport, useJob, type ImportReport } from './api'

type CollectionImportPreview = components['schemas']['CollectionImportPreview']

/**
 * CsvImportDialog imports a CSV file into a collection (COL§7): pick the
 * file, see the preview, then choose once — update the matching rows or
 * create every line as new. The import runs as a background job; the dialog
 * polls it and shows the report.
 */
export function CsvImportDialog({ pageId, onClose }: { pageId: string; onClose: () => void }) {
  const qc = useQueryClient()
  const { toast } = useToast()
  const [file, setFile] = useState<File | null>(null)
  const [preview, setPreview] = useState<CollectionImportPreview | null>(null)
  const [previewing, setPreviewing] = useState(false)
  const [jobId, setJobId] = useState<string | null>(null)
  const { data: job } = useJob(jobId)
  const report = readImportReport(job)

  const pick = async (picked: File) => {
    setFile(picked)
    setPreview(null)
    setPreviewing(true)
    try {
      setPreview(await previewImportCsv(pageId, picked))
    } catch {
      toast('Could not read the file')
      onClose()
    } finally {
      setPreviewing(false)
    }
  }

  const start = async (updateMatching: boolean) => {
    if (!file) return
    try {
      setJobId(await importCsv(pageId, file, updateMatching))
    } catch {
      toast('Could not start the import')
    }
  }

  const done = job?.status === 'SUCCEEDED' || job?.status === 'FAILED'
  const finish = () => {
    if (job?.status === 'SUCCEEDED') {
      // The rows and possibly the schema changed under the grid.
      void qc.invalidateQueries({ queryKey: queryKeys.collectionViews(pageId) })
      void qc.invalidateQueries({ queryKey: queryKeys.collectionSchema(pageId) })
    }
    onClose()
  }

  return (
    <Dialog open onOpenChange={(open) => !open && !done && onClose()}>
      <DialogContent>
        <DialogTitle>Import CSV</DialogTitle>
        <DialogDescription>
          {jobId
            ? 'The import runs in the background.'
            : 'Choose a CSV file exported from Thicket or any spreadsheet.'}
        </DialogDescription>

        <div className="mt-4 flex flex-col gap-3 text-sm">
          {!jobId && (
            <>
              <input
                type="file"
                accept=".csv,text/csv"
                data-testid="import-file-input"
                className="text-sm"
                onChange={(event) => {
                  const picked = event.target.files?.[0]
                  if (picked) void pick(picked)
                }}
              />
              {previewing && <p data-testid="import-previewing">Reading the file…</p>}
              {preview && (
                <div className="flex flex-col gap-1" data-testid="import-preview">
                  <p>
                    {preview.lines} lines: {preview.matched} match rows, {preview.created} new.
                  </p>
                  {preview.valuesCleared > 0 && (
                    <p data-testid="import-cleared">
                      {preview.valuesCleared} values will be cleared by blank cells.
                    </p>
                  )}
                  {preview.unclear.length > 0 && (
                    <p data-testid="import-unclear">
                      Unclear titles on lines {preview.unclear.join(', ')}.
                    </p>
                  )}
                  {preview.newProperties.length > 0 && (
                    <p data-testid="import-new-properties">
                      New columns:{' '}
                      {preview.newProperties.map((p) => `${p.name} (${p.type})`).join(', ')}
                    </p>
                  )}
                </div>
              )}
            </>
          )}

          {jobId && !done && <p data-testid="import-running">Importing…</p>}
          {job?.status === 'FAILED' && (
            <p className="text-danger" data-testid="import-failed">
              The import failed.
            </p>
          )}
          {report && job?.status === 'SUCCEEDED' && (
            <div className="flex flex-col gap-1" data-testid="import-report">
              <p>
                Created {report.created} rows, updated {report.updated}.
              </p>
              {report.unclear.length > 0 && (
                <p>Unclear titles on lines {report.unclear.join(', ')}.</p>
              )}
              {report.invalid.length > 0 && (
                <p data-testid="import-invalid">
                  {report.invalid.length} cells did not fit their column and were stored as text.
                </p>
              )}
            </div>
          )}
        </div>

        <div className="mt-4 flex justify-end gap-2">
          {jobId ? (
            done && (
              <Button data-testid="import-done" onClick={finish}>
                Done
              </Button>
            )
          ) : (
            <>
              <Button variant="ghost" onClick={onClose}>
                Cancel
              </Button>
              <Button
                variant="ghost"
                disabled={!preview}
                data-testid="import-create-all"
                onClick={() => void start(false)}
              >
                Create all as new
              </Button>
              <Button
                disabled={!preview}
                data-testid="import-update-matching"
                onClick={() => void start(true)}
              >
                Update matching rows
              </Button>
            </>
          )}
        </div>
      </DialogContent>
    </Dialog>
  )
}

/** The report type re-exported for tests. */
export type { ImportReport }
