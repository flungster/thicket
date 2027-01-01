import type { ReactNode } from 'react'
import { cn } from '../../lib/cn'

/**
 * A loading placeholder (V1.2-T10c, FE§4): pulsing blocks in `bg-hover`,
 * announced as a status. `motion-safe` drops the pulse when the system
 * asks for reduced motion; the blocks stay visible either way.
 */
export function Skeleton({
  /** Accessible name for the status; the blocks themselves are decorative. */
  label = 'Loading',
  /** Tailwind classes for the individual blocks. */
  blockClassName,
  className,
  children,
}: {
  label?: string
  blockClassName?: string
  className?: string
  /** Rows of blocks; defaults to three lines of varying width. */
  children?: ReactNode
}) {
  return (
    <div role="status" aria-label={label} className={cn('flex flex-col gap-2', className)}>
      <span className="sr-only">{label}…</span>
      {children ?? (
        <>
          <SkeletonBlock className={cn('h-4 w-2/3', blockClassName)} />
          <SkeletonBlock className={cn('h-4 w-full', blockClassName)} />
          <SkeletonBlock className={cn('h-4 w-1/3', blockClassName)} />
        </>
      )}
    </div>
  )
}

export function SkeletonBlock({ className }: { className?: string }) {
  return (
    <span
      aria-hidden
      data-testid="skeleton-block"
      className={cn('block rounded-control bg-bg-hover motion-safe:animate-pulse', className)}
    />
  )
}
