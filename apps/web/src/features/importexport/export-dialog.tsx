import { useState } from 'react'
import { Button } from '../../components/ui/button'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Label } from '../../components/ui/label'
import { useToast } from '../../components/ui/toast'
import { useJob } from '../collections/api'
import {
  downloadExportZip,
  useCreateExport,
  useExportFormats,
  type ExportFormat,
  type ExportScope,
} from './api'

/**
 * Where the export starts from (FE§2 "Import and export placement"): a page
 * ("This page" or "With subpages"), a whole space, or the workspace.
 */
export type ExportTarget =
  { kind: 'page'; pageId: string } | { kind: 'space'; spaceId: string } | { kind: 'workspace' }

/**
 * ExportDialog runs one export (M6-T01d): pick the scope and format, start
 * the job, watch it finish and download the archive. The scope comes from
 * the menu the dialog was opened from; only the page menu offers a choice.
 */
export function ExportDialog({ target, onClose }: { target: ExportTarget; onClose: () => void }) {
  const [withSubpages, setWithSubpages] = useState(false)
  const [format, setFormat] = useState<ExportFormat>('MARKDOWN_ZIP')
  const [jobId, setJobId] = useState<string | null>(null)
  const formats = useExportFormats()
  const create = useCreateExport()
  const { data: job } = useJob(jobId)
  const { toast } = useToast()

  const scope: ExportScope =
    target.kind === 'page'
      ? withSubpages
        ? 'PAGE_TREE'
        : 'PAGE'
      : target.kind === 'space'
        ? 'SPACE'
        : 'WORKSPACE'

  // HTML and PDF come with PAGE only (API§2.10); today only MARKDOWN_ZIP
  // is offered at all.
  const offered = (formats.data?.items ?? []).filter(
    (item) => item === 'MARKDOWN_ZIP' || scope === 'PAGE',
  )

  function start() {
    create.mutate(
      {
        scope,
        pageId: target.kind === 'page' ? target.pageId : undefined,
        spaceId: target.kind === 'space' ? target.spaceId : undefined,
        format,
      },
      {
        onSuccess: (id) => setJobId(id),
        onError: () => toast('Could not start the export'),
      },
    )
  }

  const status = jobId ? job?.status : undefined
  const done = status === 'SUCCEEDED' || status === 'FAILED'

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-w-md" data-testid="export-dialog">
        <DialogTitle>Export</DialogTitle>
        <DialogDescription>
          {jobId
            ? 'The export runs in the background.'
            : 'The archive is a ZIP you can open anywhere.'}
        </DialogDescription>

        <div className="mt-4 flex flex-col gap-3 text-sm" data-testid="export-status">
          {!jobId && (
            <>
              {target.kind === 'page' && (
                <div className="flex flex-col gap-1" data-testid="export-scope">
                  <label className="flex items-center gap-2">
                    <input
                      type="radio"
                      name="export-scope"
                      data-testid="export-scope-this"
                      checked={!withSubpages}
                      onChange={() => setWithSubpages(false)}
                    />
                    This page
                  </label>
                  <label className="flex items-center gap-2">
                    <input
                      type="radio"
                      name="export-scope"
                      data-testid="export-scope-tree"
                      checked={withSubpages}
                      onChange={() => setWithSubpages(true)}
                    />
                    With subpages
                  </label>
                </div>
              )}
              <div className="flex flex-col gap-1">
                <Label htmlFor="export-format">Format</Label>
                <select
                  id="export-format"
                  data-testid="export-format"
                  className="rounded-control border border-border bg-bg px-2 py-1"
                  value={format}
                  onChange={(event) => setFormat(event.target.value as ExportFormat)}
                >
                  {offered.map((item) => (
                    <option key={item} value={item}>
                      {formatLabel(item)}
                    </option>
                  ))}
                </select>
              </div>
              {create.isError && (
                <p className="text-sm text-danger" data-testid="export-error">
                  Could not start the export.
                </p>
              )}
              <Button
                className="self-start"
                data-testid="export-start"
                disabled={create.isPending || offered.length === 0}
                onClick={start}
              >
                {create.isPending ? 'Starting…' : 'Export'}
              </Button>
            </>
          )}

          {jobId && !done && (
            <p data-testid="export-running">
              {status === 'RUNNING' ? 'Exporting…' : 'Waiting in the queue…'}
            </p>
          )}

          {status === 'SUCCEEDED' && (
            <>
              <p>Export ready.</p>
              <Button
                className="self-start"
                data-testid="export-download"
                onClick={() =>
                  downloadExportZip(jobId as string).catch(() =>
                    toast('Could not download the export'),
                  )
                }
              >
                Download
              </Button>
            </>
          )}

          {status === 'FAILED' && (
            <p className="text-sm text-danger" data-testid="export-failed">
              The export failed.
            </p>
          )}
        </div>

        <div className="mt-4 flex justify-end">
          <Button variant="ghost" data-testid="export-close" onClick={onClose}>
            {done ? 'Close' : 'Cancel'}
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function formatLabel(format: string): string {
  switch (format) {
    case 'MARKDOWN_ZIP':
      return 'Markdown (ZIP)'
    case 'HTML':
      return 'HTML'
    case 'PDF':
      return 'PDF'
    default:
      return format
  }
}
