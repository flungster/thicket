import { useEffect, useRef, useState, type ChangeEvent } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Label } from '../../components/ui/label'
import { queryKeys } from '../../api/query-key'
import { useJob } from '../collections/api'
import { useCreateImport, type ImportReport, type ImportSource } from './api'

/**
 * ImportDialog (FE "Import and export placement", API§2.10): the file
 * picker and source choice, then the job's progress and, once it finishes,
 * its report. The target is the page or space the dialog was opened from;
 * "recreate" (admin, /settings/general) lets a Thicket ZIP bring its spaces
 * back instead.
 */

export type ImportTarget =
  { kind: 'page'; pageId: string } | { kind: 'space'; spaceId: string } | { kind: 'recreate' }

const SOURCES: { value: ImportSource; label: string }[] = [
  { value: 'THICKET', label: 'Thicket export' },
  { value: 'MARKDOWN', label: 'Markdown folder' },
  { value: 'OBSIDIAN', label: 'Obsidian vault' },
]

export function ImportDialog({ target, onClose }: { target: ImportTarget; onClose: () => void }) {
  const [file, setFile] = useState<File | null>(null)
  const [source, setSource] = useState<ImportSource>('THICKET')
  const [jobId, setJobId] = useState<string | null>(null)
  const create = useCreateImport()
  const { data: job } = useJob(jobId)

  const status = job?.status
  const done = status === 'SUCCEEDED' || status === 'FAILED'

  // A finished import can add pages and spaces; refresh the sidebar trees
  // and the spaces list once (the job poller itself never invalidates).
  const qc = useQueryClient()
  const refreshed = useRef(false)
  useEffect(() => {
    if (status === 'SUCCEEDED' && !refreshed.current) {
      refreshed.current = true
      void qc.invalidateQueries({ queryKey: queryKeys.spaces })
    }
  }, [status, qc])

  function start() {
    if (!file) return
    create.mutate(
      {
        file,
        source,
        ...(target.kind === 'space' ? { spaceId: target.spaceId } : {}),
        ...(target.kind === 'page' ? { parentId: target.pageId } : {}),
      },
      { onSuccess: (id) => setJobId(id) },
    )
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-md" data-testid="import-dialog">
        <DialogTitle>Import</DialogTitle>
        <DialogDescription>
          {jobId
            ? 'The import runs in the background.'
            : target.kind === 'recreate'
              ? 'A Thicket ZIP brings its spaces back as private spaces you own.'
              : 'The archive lands under this ' + (target.kind === 'page' ? 'page.' : 'space.')}
        </DialogDescription>

        <div className="mt-4 flex flex-col gap-3 text-sm" data-testid="import-status">
          {!jobId && (
            <>
              <div className="flex flex-col gap-1">
                <Label htmlFor="import-file">Archive</Label>
                <input
                  id="import-file"
                  type="file"
                  accept=".zip,application/zip"
                  data-testid="import-file"
                  className="text-sm"
                  onChange={(event: ChangeEvent<HTMLInputElement>) =>
                    setFile(event.target.files?.[0] ?? null)
                  }
                />
              </div>
              {target.kind !== 'recreate' && (
                <div className="flex flex-col gap-1">
                  <Label htmlFor="import-source">Source</Label>
                  <select
                    id="import-source"
                    data-testid="import-source"
                    className="rounded-control border border-border bg-bg px-2 py-1"
                    value={source}
                    onChange={(event) => setSource(event.target.value as ImportSource)}
                  >
                    {SOURCES.map((item) => (
                      <option key={item.value} value={item.value}>
                        {item.label}
                      </option>
                    ))}
                  </select>
                </div>
              )}
              {create.isError && (
                <p className="text-sm text-danger" data-testid="import-error">
                  Could not start the import.
                </p>
              )}
              <Button
                className="self-start"
                data-testid="import-start"
                disabled={create.isPending || !file}
                onClick={start}
              >
                {create.isPending ? 'Starting…' : 'Import'}
              </Button>
            </>
          )}

          {jobId && !done && (
            <p>
              {status === 'RUNNING' ? 'Importing…' : 'Waiting for a worker…'}
              {typeof job?.progress === 'number' && job.progress > 0
                ? ` ${Math.round(job.progress)}%`
                : ''}
            </p>
          )}

          {status === 'SUCCEEDED' && (
            <ImportReportView report={job?.result as ImportReport | undefined} />
          )}

          {status === 'FAILED' && (
            <p className="text-sm text-danger" data-testid="import-failed">
              {job?.error ?? 'The import failed.'}
            </p>
          )}
        </div>

        {done && (
          <div className="mt-2 flex justify-end">
            <Button variant="ghost" onClick={onClose} data-testid="import-close">
              Close
            </Button>
          </div>
        )}
      </DialogContent>
    </Dialog>
  )
}

/** The finished import's report: what landed and what the archive skipped. */
function ImportReportView({ report }: { report: ImportReport | undefined }) {
  if (!report) return <p data-testid="import-report">Import finished.</p>
  return (
    <div className="flex flex-col gap-1" data-testid="import-report">
      <p>
        Imported {report.pages} {report.pages === 1 ? 'page' : 'pages'}
        {report.attachments ? ` and ${report.attachments} attachments` : ''}.
      </p>
      {report.spaces && report.spaces.length > 0 && (
        <p className="text-text-muted">Spaces: {report.spaces.join(', ')}</p>
      )}
      {(report.linksResolved ?? 0) + (report.linksUnresolved ?? 0) > 0 && (
        <p className="text-text-muted">
          Links resolved {report.linksResolved ?? 0}, unresolved {report.linksUnresolved ?? 0}.
        </p>
      )}
      {report.issues && report.issues.length > 0 && (
        <div className="mt-1">
          <p className="text-text-muted">
            Skipped {report.issues.length} {report.issues.length === 1 ? 'file' : 'files'}:
          </p>
          <ul className="ml-4 list-disc text-text-muted">
            {report.issues.map((issue) => (
              <li key={issue.file}>
                {issue.file} — {issue.reason}
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  )
}
