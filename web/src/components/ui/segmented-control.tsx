// metapi-go/ui — SegmentedControl primitive.
//
// High-contrast "track + lifted thumb" segmented button group sharing visual
// language with `TabsList`/`TabsTrigger` and `LogViewNavigation`, while keeping
// `role="group"` + `aria-pressed` semantics for state toggles (period, metric,
// filter facets) that do not own tab panels.

import { cva, type VariantProps } from 'class-variance-authority'
import type { ComponentProps } from 'react'

import { cn } from '@/lib/utils'

const segmentedControlVariants = cva(
  'bg-muted inline-flex items-center gap-0.5 rounded-lg border border-border/60 p-0.5',
  {
    variants: {
      size: {
        xs: 'min-h-7',
        sm: 'min-h-8',
      },
    },
    defaultVariants: {
      size: 'sm',
    },
  }
)

const segmentedControlItemVariants = cva(
  'focus-visible:border-ring focus-visible:ring-focus-ring inline-flex shrink-0 items-center justify-center gap-1.5 rounded-md border border-transparent font-medium whitespace-nowrap transition-[color,background-color,border-color,box-shadow] outline-none select-none focus-visible:ring-2 disabled:pointer-events-none disabled:opacity-50',
  {
    variants: {
      size: {
        xs: 'min-h-6 px-2 py-0.5 text-xs leading-snug',
        sm: 'min-h-7 px-2.5 py-1 text-xs leading-snug sm:text-sm sm:leading-5',
      },
      active: {
        true: 'bg-background text-foreground shadow-xs dark:border-border/80 dark:bg-card',
        false: 'text-muted-foreground hover:text-foreground',
      },
    },
    defaultVariants: {
      size: 'sm',
      active: false,
    },
  }
)

type SegmentedControlProps = ComponentProps<'div'> &
  VariantProps<typeof segmentedControlVariants>

function SegmentedControl({
  className,
  size,
  role = 'group',
  ...props
}: SegmentedControlProps) {
  return (
    <div
      data-slot='segmented-control'
      role={role}
      className={cn(segmentedControlVariants({ size }), className)}
      {...props}
    />
  )
}

type SegmentedControlItemProps = Omit<ComponentProps<'button'>, 'type'> &
  Omit<VariantProps<typeof segmentedControlItemVariants>, 'active'> & {
    active?: boolean
  }

function SegmentedControlItem({
  className,
  size,
  active = false,
  ...props
}: SegmentedControlItemProps) {
  return (
    <button
      type='button'
      data-slot='segmented-control-item'
      data-active={active ? 'true' : undefined}
      aria-pressed={active}
      className={cn(segmentedControlItemVariants({ size, active }), className)}
      {...props}
    />
  )
}

export { SegmentedControl, SegmentedControlItem }
