import { useState } from 'react'
import { queryKeys } from '../../api/query-key'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { useQueryClient } from '@tanstack/react-query'
import {
  invalidateViewsAfterJob,
  readImportReport,
  useJob,
  usePreviewImport,
  useStartImport,
  type ImportReport,
} from './api'
import { PROPERTY_TYPES } from './add-column'

/**
 * CsvImportDialog imports a CSV file into a collection (COL§7): pick the
 * file, see the preview, then choose once — update the matching rows or
 * create every line as new. The import runs as a background job; the dialog
 * polls it and shows the report.
 */
export function CsvImportDialog({ pageId, onClose }: { pageId: string; onClose: () => void }) {
  const qc = useQueryClient()
  // Preview and start run as mutations; failures stay in the dialog with the
  // server's message instead of a generic toast. (R6-F52)
  const previewImport = usePreviewImport(pageId)
  const startImport = useStartImport(pageId)
  const [file, setFile] = useState<File | null>(null)
  const preview = !previewImport.isPending && !previewImport.isError ? previewImport.data : null
  const [jobId, setJobId] = useState<string | null>(null)
  const { data: job } = useJob(jobId)
  const report = readImportReport(job)

  const pick = (picked: File) => {
    setFile(picked)
    previewImport.mutate(picked) // a new pick replaces the old preview or error.
  }

  const start = (updateMatching: boolean) => {
    if (!file || !preview) return // the buttons are disabled without a fresh preview...
    startImport.mutate(
      // ... and both send the file that was just previewed.
      { file, updateMatching },
      {
        onSuccess: (id) => {
          setJobId(id)
          // Refresh the grid when the job ends, even if this dialog closes first.
          void invalidateViewsAfterJob(qc, pageId, id)
        },
      },
    )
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
                  if (picked) pick(picked)
                }}
              />
              {previewImport.isPending && <p data-testid="import-previewing">Reading the file…</p>}
              {previewImport.isError && (
                <p className="text-danger" data-testid="import-preview-error">
                  {previewImport.error?.message ?? 'Could not read the file'}
                </p>
              )}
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
                      {preview.newProperties
                        .map(
                          (entry) =>
                            `${entry.name} (${PROPERTY_TYPES.find((t) => t.key === entry.type)?.label ?? entry.type})`,
                        )
                        .join(', ')}
                    </p>
                  )}
                </div>
              )}
              {startImport.isError && (
                <p className="text-danger" data-testid="import-start-error">
                  {startImport.error?.message ?? 'Could not start the import'}
                </p>
              )}
            </>
          )}

          {jobId && !done && <p data-testid="import-running">Importing…</p>}
          {job?.status === 'FAILED' && (
            <p className="text-danger" data-testid="import-failed">
              The import failed{job.error ? `: ${job.error}` : '.'}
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
                onClick={() => start(false)}
              >
                Create all as new
              </Button>
              <Button
                disabled={!preview}
                data-testid="import-update-matching"
                onClick={() => start(true)}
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
