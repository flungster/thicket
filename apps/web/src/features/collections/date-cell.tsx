import { CalendarDays, ChevronLeft, ChevronRight } from 'lucide-react'
import { useState } from 'react'
import type { components } from '../../api/schema'
import { Popover, PopoverContent, PopoverTrigger } from '../../components/ui/popover'
import { IconTip } from '../../components/ui/tooltip'
import { cn } from '../../lib/cn'
import { useSetProperty, useUnsetProperty, type SchemaProperty } from './api'
import { InvalidMark } from './invalid-mark'

type CollectionRow = components['schemas']['CollectionRow']

const WEEKDAYS = ['Mo', 'Tu', 'We', 'Th', 'Fr', 'Sa', 'Su']
const MONTHS = [
  'January',
  'February',
  'March',
  'April',
  'May',
  'June',
  'July',
  'August',
  'September',
  'October',
  'November',
  'December',
]

/** isDateValue: a real YYYY-MM-DD day, or an RFC 3339 datetime (COL§2.1). */
export function isDateValue(value: unknown): value is string {
  if (typeof value !== 'string') return false
  // A bare day, or a datetime carrying its calendar part up front (COL§2.1).
  const shape = /^\d{4}-\d{2}-\d{2}(T\d{2}:\d{2}(?::\d{2}(?:\.\d+)?)?(?:Z|[+-]\d{2}:\d{2})?)?$/
  if (!shape.test(value)) return false
  const day = value.slice(0, 10)
  const parsed = new Date(`${day}T00:00:00Z`)
  return !Number.isNaN(parsed.getTime()) && parsed.toISOString().slice(0, 10) === day
}

/** datePart: the YYYY-MM-DD shown and picked for a stored value (COL§2.1). */
export function datePart(value: string): string {
  return value.slice(0, 10) // datetimes display their day; bare days are unchanged.
}

/** monthMatrix: the day grid for one month, Mondays first, 0 = outside. */
export function monthMatrix(year: number, month: number): number[][] {
  const first = new Date(Date.UTC(year, month, 1))
  // getUTCDay: 0 = Sunday; the grid starts Monday.
  const offset = (first.getUTCDay() + 6) % 7
  const daysInMonth = new Date(Date.UTC(year, month + 1, 0)).getUTCDate()
  const weeks: number[][] = []
  let day = 1 - offset
  for (let week = 0; week < 6 && day <= daysInMonth; week++) {
    const row: number[] = []
    for (let i = 0; i < 7; i++, day++) {
      row.push(day < 1 || day > daysInMonth ? 0 : day)
    }
    weeks.push(row)
  }
  return weeks
}

/**
 * DateCell is the DATE cell (M5-T05c-2): typing a valid YYYY-MM-DD saves on
 * Enter or blur, a calendar button opens a Radix Popover with a simple
 * in-house month grid, and clearing removes the key. Values that are not a
 * real date are kept, outlined and flagged (COL§2.1).
 */
export function DateCell({
  property,
  row,
  pageId,
  canEdit = true,
}: {
  property: SchemaProperty
  row: CollectionRow
  pageId: string
  canEdit?: boolean
}) {
  const value = row.properties[property.key]
  const invalid =
    row.invalid.includes(property.key) || (value != null && value !== '' && !isDateValue(value))
  const setProperty = useSetProperty(pageId, row.id)
  const unsetProperty = useUnsetProperty(pageId, row.id)
  const [open, setOpen] = useState(false)
  const [draft, setDraft] = useState<string | null>(null)

  const shown = draft ?? (isDateValue(value) ? datePart(value) : value == null ? '' : String(value))

  const commit = () => {
    if (draft === null) return
    setDraft(null)
    if (draft.trim() === '') {
      void unsetProperty.mutate({ version: row.version, key: property.key })
      return
    }
    if (!isDateValue(draft.trim())) return // kept as stored until it is a date
    if (draft.trim() === value) return
    void setProperty.mutate({
      version: row.version,
      key: property.key,
      value: draft.trim(),
    })
  }

  const pick = (year: number, month: number, day: number) => {
    const iso = `${String(year).padStart(4, '0')}-${String(month + 1).padStart(2, '0')}-${String(day).padStart(2, '0')}`
    setOpen(false)
    setDraft(null)
    void setProperty.mutate({
      version: row.version,
      key: property.key,
      value: iso,
    })
  }

  if (!canEdit) {
    // Viewers see the date but no input or calendar. `shown` here is
    // the stored value: draft stays null without an input.
    return (
      <div
        className="flex items-center gap-1 px-2 py-1"
        data-testid={`cell-${property.key}`}
        data-invalid={invalid || undefined}
      >
        {invalid && <InvalidMark className="text-sm" />}
        <span className="truncate text-sm">{shown || '—'}</span>
      </div>
    )
  }

  return (
    <div
      className="flex items-center gap-1 px-1 py-0.5"
      data-testid={`cell-${property.key}`}
      data-invalid={invalid || undefined}
    >
      {invalid && <InvalidMark className="text-sm" />}
      <input
        className={cn(
          'w-full bg-transparent px-1 text-sm text-text outline-none focus-visible:ring-2 focus-visible:ring-accent',
          invalid && 'outline outline-1 -outline-offset-1 outline-danger',
        )}
        placeholder="YYYY-MM-DD"
        aria-label={property.name}
        data-testid={`cell-editor-${property.key}`}
        value={shown}
        onChange={(event) => setDraft(event.target.value)}
        onBlur={commit}
        onKeyDown={(event) => {
          if (event.key === 'Enter') commit()
          if (event.key === 'Escape') setDraft(null)
        }}
      />
      <DateCalendar
        selected={isDateValue(value) ? datePart(value) : null}
        onPick={pick}
        onClear={() => {
          setOpen(false)
          void unsetProperty.mutate({ version: row.version, key: property.key })
        }}
        open={open}
        onOpenChange={setOpen}
      />
    </div>
  )
}

/** DateCalendar is the popover with the month grid, Clear and Today. */
function DateCalendar({
  selected,
  onPick,
  onClear,
  open,
  onOpenChange,
}: {
  selected: string | null
  onPick: (year: number, month: number, day: number) => void
  onClear: () => void
  open: boolean
  onOpenChange: (open: boolean) => void
}) {
  // Stored values parse as UTC midnight; with none, the calendar opens on
  // today in local time.
  const initial = selected ? new Date(`${selected}T00:00:00Z`) : null
  const [viewYear, setViewYear] = useState(
    initial ? initial.getUTCFullYear() : new Date().getFullYear(),
  )
  const [viewMonth, setViewMonth] = useState(
    initial ? initial.getUTCMonth() : new Date().getMonth(),
  )

  const shift = (delta: number) => {
    const next = new Date(Date.UTC(viewYear, viewMonth + delta, 1))
    setViewYear(next.getUTCFullYear())
    setViewMonth(next.getUTCMonth())
  }

  return (
    <Popover open={open} onOpenChange={onOpenChange}>
      <IconTip label="Pick date">
        <PopoverTrigger asChild>
          <button
            type="button"
            aria-label="Pick date"
            className="rounded px-1 text-sm text-text-muted hover:text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            data-testid="date-open"
          >
            <CalendarDays className="h-4 w-4" aria-hidden />
          </button>
        </PopoverTrigger>
      </IconTip>
      <PopoverContent className="w-64">
        <div className="mb-2 flex items-center justify-between">
          <IconTip label="Previous month">
            <button
              type="button"
              aria-label="Previous month"
              className="rounded px-1.5 py-0.5 text-sm text-text-muted hover:text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
              data-testid="date-prev-month"
              onClick={() => shift(-1)}
            >
              <ChevronLeft className="h-4 w-4" aria-hidden />
            </button>
          </IconTip>
          <span className="text-sm font-medium text-text" data-testid="date-month-label">
            {MONTHS[viewMonth]} {viewYear}
          </span>
          <IconTip label="Next month">
            <button
              type="button"
              aria-label="Next month"
              className="rounded px-1.5 py-0.5 text-sm text-text-muted hover:text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
              data-testid="date-next-month"
              onClick={() => shift(1)}
            >
              <ChevronRight className="h-4 w-4" aria-hidden />
            </button>
          </IconTip>
        </div>
        <table className="w-full border-collapse text-center">
          <thead>
            <tr>
              {WEEKDAYS.map((day) => (
                <th key={day} className="py-0.5 text-xs font-normal text-text-muted">
                  {day}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {monthMatrix(viewYear, viewMonth).map((week, wi) => (
              <tr key={wi}>
                {week.map((day, di) => (
                  <td key={di} className="p-0">
                    {day > 0 && (
                      <button
                        type="button"
                        className={cn(
                          'w-7 rounded py-0.5 text-xs hover:bg-bg-hover focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent',
                          selected !== null &&
                            day === Number(selected.slice(8, 10)) &&
                            viewMonth === Number(selected.slice(5, 7)) - 1 &&
                            viewYear === Number(selected.slice(0, 4)) &&
                            'bg-accent text-on-accent', // the primary Button's color pair (FE§4).
                        )}
                        data-testid={`date-day-${day}`}
                        onClick={() => onPick(viewYear, viewMonth, day)}
                      >
                        {day}
                      </button>
                    )}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
        <div className="mt-2 flex justify-between border-t border-border pt-2">
          <button
            type="button"
            className="rounded px-2 py-0.5 text-xs text-text-muted hover:text-danger focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            data-testid="date-clear"
            onClick={() => {
              onOpenChange(false)
              onClear()
            }}
          >
            Clear
          </button>
          <button
            type="button"
            className="rounded px-2 py-0.5 text-xs text-text-muted hover:text-text focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-accent"
            data-testid="date-today"
            onClick={() => {
              // Local calendar day: east of UTC, the UTC date is still yesterday.
              const today = new Date()
              onPick(today.getFullYear(), today.getMonth(), today.getDate())
            }}
          >
            Today
          </button>
        </div>
      </PopoverContent>
    </Popover>
  )
}
