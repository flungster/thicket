import { MoreHorizontal } from 'lucide-react'
import { useState } from 'react'
import { Link } from 'react-router'
import type { components } from '../../api/schema'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '../../components/ui/dialog'
import { Tooltip, TooltipContent, TooltipTrigger } from '../../components/ui/tooltip'
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu'
import { Input } from '../../components/ui/input'
import { Button } from '../../components/ui/button'
import { useToast } from '../../components/ui/toast'
import { PROPERTY_TYPES, STATUS_DEFAULTS, WITH_OPTIONS } from './add-column'
import {
  useCollectionSchema,
  useJob,
  useSaveSchema,
  type PropertyType,
  type SchemaProperty,
} from './api'

type Job = components['schemas']['Job']

/**
 * jobResult is the result a COLLECTION_RETYPE job stores (COL§2.2):
 * converted/unconverted counts and up to 200 unconverted row ids.
 */
interface RetypeResult {
  converted: number
  unconverted: number
  unconvertedRowIds: string[]
}

function readRetypeResult(job: Job | undefined): RetypeResult | null {
  const result = job?.result
  if (!result || typeof result !== 'object') return null
  const pick = (value: unknown) => (typeof value === 'number' ? value : 0)
  return {
    converted: pick(result['converted']),
    unconverted: pick(result['unconverted']),
    unconvertedRowIds: Array.isArray(result['unconvertedRowIds'])
      ? (result['unconvertedRowIds'] as unknown[]).filter(
          (id): id is string => typeof id === 'string',
        )
      : [],
  }
}

/**
 * ColumnMenu is the ⋯ menu of one property header: rename, delete and a type
 * change (COL§2). Renames and deletes replace the schema under If-Match; a
 * type change enqueues a COLLECTION_RETYPE job whose outcome the job-result
 * dialog reports. Deleting a column only removes it from the schema — the
 * rows keep their data.
 */
export function ColumnMenu({ property, pageId }: { property: SchemaProperty; pageId: string }) {
  const schemaQuery = useCollectionSchema(pageId)
  const saveSchema = useSaveSchema(pageId)
  const { toast } = useToast()
  const [renaming, setRenaming] = useState(false)
  const [confirmingDelete, setConfirmingDelete] = useState(false)
  const [retyping, setRetyping] = useState(false)
  const [jobId, setJobId] = useState<string | null>(null)

  const properties = schemaQuery.data?.schema.properties ?? []
  const etag = schemaQuery.data?.etag ?? ''

  /** replace swaps one property in the schema and saves it under If-Match. */
  const replace = (next: SchemaProperty | null, onDone?: (jobIds: string[]) => void) => {
    saveSchema.mutate(
      {
        schema: {
          properties:
            next === null
              ? properties.filter((p) => p.key !== property.key)
              : properties.map((p) => (p.key === property.key ? next : p)),
        },
        etag,
      },
      {
        onSuccess: (data) => {
          onDone?.(data.jobIds)
          toast(`Updated ${property.name}`)
        },
        onError: () => toast('Could not update the column'),
      },
    )
  }

  return (
    <DropdownMenu>
      <Tooltip>
        <TooltipTrigger asChild>
          <DropdownMenuTrigger
            className="rounded px-1 text-text-muted hover:text-text"
            aria-label={`Column actions for ${property.name}`}
            data-testid={`column-menu-button-${property.key}`}
          >
            <MoreHorizontal className="h-4 w-4" aria-hidden />
          </DropdownMenuTrigger>
        </TooltipTrigger>
        <TooltipContent>{`Column actions for ${property.name}`}</TooltipContent>
      </Tooltip>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onSelect={() => setRenaming(true)}>Rename</DropdownMenuItem>
        <DropdownMenuItem onSelect={() => setRetyping(true)}>Change type</DropdownMenuItem>
        <DropdownMenuItem className="text-danger" onSelect={() => setConfirmingDelete(true)}>
          Delete
        </DropdownMenuItem>
      </DropdownMenuContent>

      <RenameDialog
        property={property}
        open={renaming}
        onOpenChange={setRenaming}
        onSave={(name) => {
          replace({ ...property, name }, () => setRenaming(false))
        }}
      />

      <Dialog open={confirmingDelete} onOpenChange={setConfirmingDelete}>
        <DialogContent>
          <DialogTitle>Delete column “{property.name}”?</DialogTitle>
          <DialogDescription>
            The column leaves the schema. The rows keep their data.
          </DialogDescription>
          <div className="mt-4 flex justify-end gap-2">
            <Button variant="ghost" onClick={() => setConfirmingDelete(false)}>
              Cancel
            </Button>
            <Button
              variant="danger"
              data-testid="column-delete-confirm"
              onClick={() => {
                replace(null, () => setConfirmingDelete(false))
              }}
            >
              Delete
            </Button>
          </div>
        </DialogContent>
      </Dialog>

      <TypeDialog
        property={property}
        open={retyping}
        onOpenChange={setRetyping}
        onSave={(type) => {
          // Options survive only between the optioned types (COL§2); format is
          // dropped like options. A STATUS left without them gets the shared
          // Todo/Doing/Done defaults.
          const kept =
            WITH_OPTIONS.has(property.type) && WITH_OPTIONS.has(type) ? property.options : undefined
          const options = type === 'STATUS' && !kept?.length ? STATUS_DEFAULTS : kept
          replace(
            { key: property.key, name: property.name, type, ...(options ? { options } : {}) },
            (jobIds) => {
              setRetyping(false)
              if (jobIds.length > 0) setJobId(jobIds[0])
            },
          )
        }}
      />

      {jobId && <JobResultDialog jobId={jobId} onClose={() => setJobId(null)} />}
    </DropdownMenu>
  )
}

function RenameDialog({
  property,
  open,
  onOpenChange,
  onSave,
}: {
  property: SchemaProperty
  open: boolean
  onOpenChange: (open: boolean) => void
  onSave: (name: string) => void
}) {
  const [name, setName] = useState(property.name)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>Rename column</DialogTitle>
        <Input
          className="mt-3"
          value={name}
          data-testid="column-rename-input"
          onChange={(event) => setName(event.target.value)}
          autoFocus
        />
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            variant="primary"
            disabled={name.trim() === ''}
            data-testid="column-rename-save"
            onClick={() => onSave(name.trim())}
          >
            Save
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

function TypeDialog({
  property,
  open,
  onOpenChange,
  onSave,
}: {
  property: SchemaProperty
  open: boolean
  onOpenChange: (open: boolean) => void
  onSave: (type: PropertyType) => void
}) {
  const [type, setType] = useState<PropertyType>(property.type)
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogTitle>Change type of “{property.name}”</DialogTitle>
        <DialogDescription>
          Existing values convert where possible; values that do not convert stay as they are and
          are reported.
        </DialogDescription>
        <select
          className="mt-3 w-full rounded-control border border-border bg-bg px-2 py-1.5 text-sm"
          value={type}
          data-testid="column-type-select"
          onChange={(event) => setType(event.target.value as PropertyType)}
        >
          {PROPERTY_TYPES.map((entry) => (
            <option key={entry.key} value={entry.key}>
              {entry.label}
            </option>
          ))}
        </select>
        <div className="mt-4 flex justify-end gap-2">
          <Button variant="ghost" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            variant="primary"
            disabled={type === property.type}
            data-testid="column-type-confirm"
            onClick={() => onSave(type)}
          >
            Change type
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}

/**
 * JobResultDialog reports the COLLECTION_RETYPE outcome: while the job runs
 * it polls GET /jobs/{jobId}; once it finished it shows the converted and
 * unconverted counts and links to the rows that did not convert (COL§2.2).
 */
export function JobResultDialog({ jobId, onClose }: { jobId: string; onClose: () => void }) {
  const { data: job, isError } = useJob(jobId)
  const status = job?.status
  const running = status === undefined || status === 'QUEUED' || status === 'RUNNING'
  const result = status === 'SUCCEEDED' ? readRetypeResult(job) : null

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogTitle>Change type</DialogTitle>
        <DialogDescription className="sr-only">The type-change job outcome.</DialogDescription>
        {isError && <p className="mt-3 text-sm text-danger">Could not load the job.</p>}
        {running && !isError && (
          <p className="mt-3 text-sm text-text-muted" data-testid="retype-running">
            Converting values…
          </p>
        )}
        {status === 'FAILED' && (
          <p className="mt-3 text-sm text-danger" data-testid="retype-failed">
            {job?.error ?? 'The job failed.'}
          </p>
        )}
        {result && (
          <div className="mt-3 flex flex-col gap-2 text-sm" data-testid="retype-result">
            <p>
              {result.converted} value{result.converted === 1 ? '' : 's'} converted
              {result.unconverted > 0
                ? `, ${result.unconverted} did not convert and keep their old value`
                : '.'}
            </p>
            {result.unconvertedRowIds.length > 0 && (
              <div className="flex flex-col gap-1">
                {result.unconvertedRowIds.map((rowId) => (
                  <Link
                    key={rowId}
                    to={`/p/${rowId}`}
                    className="text-accent hover:underline"
                    data-testid={`retype-unconverted-${rowId}`}
                  >
                    Row {rowId.slice(0, 8)}…
                  </Link>
                ))}
              </div>
            )}
          </div>
        )}
        <div className="mt-4 flex justify-end">
          <Button variant="primary" onClick={onClose} data-testid="retype-close">
            Done
          </Button>
        </div>
      </DialogContent>
    </Dialog>
  )
}
