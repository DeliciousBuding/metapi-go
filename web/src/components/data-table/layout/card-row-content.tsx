// metapi-go/data-table — CardRowContent: one row rendered as a card.
//
// Two layouts, chosen per table by `tableHasCompactMeta`:
//
//   compact    a column declared `mobileTitle` / `mobileBadge`, so the card gets
//              a header row — title left, badge right — and the rest of the
//              fields wrap into two columns beneath it. Actions sit beside the
//              badge when requested, otherwise below the fields.
//   condensed  no column declared either, so every field renders as a
//              label/value line. Used by tables that were never given a card
//              design and still have to be readable on a phone.
//
// `mobileHidden` is honoured by both, and `mobileOrder` decides field order.

import type { Cell, Row } from '@tanstack/react-table'

import { ExpandableText } from '@/components/common/expandable-text'
import { cn } from '@/lib/utils'

import { getCellLabel, renderCellContent } from './card-cell-utils'

type CardCells<TData> = {
  actions: Cell<TData, unknown> | undefined
  badge: Cell<TData, unknown> | undefined
  fields: Cell<TData, unknown>[]
  title: Cell<TData, unknown> | undefined
}

/**
 * Splits a row's visible cells into the roles the card layout needs.
 *
 * The list owns selection. Keep actions out of the grid of data fields. Title
 * and badge are only looked for in the compact layout: in the condensed one they
 * are ordinary fields, which is what makes the two layouts share this function.
 */
function cardCells<TData>(row: Row<TData>, compact: boolean): CardCells<TData> {
  const cells = row.getVisibleCells().filter((cell) => {
    const meta = cell.column.columnDef.meta
    return (
      cell.column.id !== 'select' &&
      !meta?.mobileHidden &&
      !meta?.mobileHideWhen?.(row.original)
    )
  })
  const actions = cells.find((cell) => cell.column.id === 'actions')
  const title = compact
    ? cells.find((cell) => cell.column.columnDef.meta?.mobileTitle)
    : undefined
  const badge = compact
    ? cells.find((cell) => cell.column.columnDef.meta?.mobileBadge)
    : undefined

  const fields = inMobileOrder(
    cells.filter((cell) => cell !== title && cell !== badge && cell !== actions)
  )

  return { actions, badge, fields, title }
}

/**
 * Fields by `mobileOrder`, unordered ones last. `Array.prototype.sort` is
 * stable, so "no order declared" keeps the table's own column order rather than
 * reshuffling it.
 */
function inMobileOrder<TData>(cells: Cell<TData, unknown>[]) {
  return [...cells].sort((a, b) => {
    const left = a.column.columnDef.meta?.mobileOrder
    const right = b.column.columnDef.meta?.mobileOrder

    if (left == null && right == null) return 0
    if (left == null) return 1
    if (right == null) return -1
    return left - right
  })
}

function renderField<TData>(cell: Cell<TData, unknown>) {
  const content = renderCellContent(cell) ?? '-'
  if (!cell.column.columnDef.meta?.mobileFullWidth) return content
  const value = cell.getValue()
  // The value determines disclosure length only. Always display the column's
  // own renderer, including safe external links and formatted values.
  return typeof value === 'string' ? (
    <ExpandableText text={value}>{content}</ExpandableText>
  ) : (
    content
  )
}

/**
 * Header row plus a two-column field grid. The grid is what keeps a card with
 * six fields short: fields wrap into columns instead of squeezing onto one line.
 */
function CompactContent<TData>({ row }: { row: Row<TData> }) {
  const { actions, badge, fields, title } = cardCells(row, true)
  const actionsInHeader = actions?.column.columnDef.meta?.mobileActionsInHeader

  return (
    <>
      <div className='flex flex-wrap items-start gap-x-2 gap-y-1'>
        {title && (
          <div className='min-w-0 flex-1 basis-36 self-center text-sm leading-snug font-semibold wrap-anywhere [&_span.truncate]:line-clamp-2 [&_span.truncate]:max-w-full [&_span.truncate]:whitespace-normal'>
            {renderCellContent(title)}
          </div>
        )}
        {(badge || (actionsInHeader && actions)) && (
          <div className='ms-auto flex max-w-full flex-wrap items-center justify-end gap-1.5'>
            {badge && <div>{renderCellContent(badge)}</div>}
            {actionsInHeader && actions && renderCellContent(actions)}
          </div>
        )}
      </div>

      {fields.length > 0 && (
        <div className='mt-1.5 grid grid-cols-2 gap-x-3 gap-y-1.5'>
          {fields.map((cell) => {
            const label = getCellLabel(cell)

            return (
              <div
                key={cell.id}
                className={cn(
                  'min-w-0 flex-1 overflow-hidden',
                  cell.column.columnDef.meta?.mobileFullWidth &&
                    'col-span-2 [&_a]:max-w-full [&_span.truncate]:max-w-full [&_span.truncate]:whitespace-normal'
                )}
              >
                {label && (
                  <div className='text-muted-foreground mb-0.5 text-xs leading-snug font-medium select-none'>
                    {label}
                  </div>
                )}
                <div className='text-foreground min-w-0 overflow-hidden text-sm leading-normal [overflow-wrap:anywhere]'>
                  {renderField(cell)}
                </div>
              </div>
            )
          })}
        </div>
      )}

      {actions && !actionsInHeader && (
        <div className='mt-1 -mb-0.5 flex justify-end'>
          {renderCellContent(actions)}
        </div>
      )}
    </>
  )
}

/**
 * One label/value line per field. A field with no label takes the whole width
 * and right-aligns, which is how a lone status or icon column stays readable
 * without an empty label gutter beside it.
 */
function CondensedContent<TData>({ row }: { row: Row<TData> }) {
  const { actions, fields } = cardCells(row, false)

  return (
    <>
      {fields.map((cell) => {
        const label = getCellLabel(cell)

        if (!label) {
          return (
            <div
              key={cell.id}
              className='flex justify-end overflow-hidden wrap-anywhere'
            >
              {renderCellContent(cell)}
            </div>
          )
        }

        return (
          <div
            key={cell.id}
            className='flex items-start justify-between gap-2 overflow-hidden'
          >
            <span className='text-muted-foreground max-w-1/2 shrink-0 text-xs leading-snug font-medium wrap-anywhere select-none'>
              {label}
            </span>
            <div className='text-foreground flex min-w-0 flex-1 items-center justify-end overflow-hidden text-right text-sm leading-normal [overflow-wrap:anywhere]'>
              {renderCellContent(cell) ?? '-'}
            </div>
          </div>
        )
      })}

      {actions && (
        <div className='-mb-0.5 flex justify-end pt-0.5'>
          {renderCellContent(actions)}
        </div>
      )}
    </>
  )
}

/**
 * A single row's card content.
 *
 * `compact` is decided once per table by the caller (`tableHasCompactMeta`), not
 * per row: every card in a list has to have the same shape, and recomputing the
 * scan for each row would be pure waste.
 */
export function CardRowContent<TData>({
  row,
  compact,
}: {
  row: Row<TData>
  compact: boolean
}) {
  return compact ? <CompactContent row={row} /> : <CondensedContent row={row} />
}
