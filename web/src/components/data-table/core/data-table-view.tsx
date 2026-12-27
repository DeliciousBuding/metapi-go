// metapi-go/data-table — DataTableView: the <table> itself.
//
// Two shells, one body. Pages default to the fixed-height shell (`splitHeader`):
// the body scrolls inside a bounded container while the header stays put, which
// is what keeps column headings readable on a hundred-row page. A page that
// would rather grow with its rows turns it off and gets a plain table.
//
// Both layouts keep the same scroll container across loading and pagination,
// so its focus and scroll observers stay attached when the row count changes.
//
// Under the header there are exactly three things to render: the loading
// skeleton, the empty state, or rows — the feature's own `renderRow` when it
// needs one (expandable rows, row-level navigation), `DataTableRow` otherwise.
import type { Row, Table as TanstackTable } from '@tanstack/react-table'
import { Fragment, useEffect, useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import {
  RowDisclosureContent,
  rowDisclosureClick,
} from '@/components/common/row-disclosure'
import { TableBody, TableCell, TableRow } from '@/components/ui/table'
import { useScrollFade } from '@/hooks/use-scroll-fade'
import { formatInt } from '@/lib/format'
import { cn } from '@/lib/utils'

import { getPinnedSides, pinnedColumnClasses } from './column-pinning'
import { DataTableColgroup } from './data-table-colgroup'
import { DataTableHeader } from './data-table-header'
import { DataTableRow } from './data-table-row'
import { TableEmpty } from './table-empty'
import { getTableSizeStyle } from './table-sizing'
import { TableSkeleton } from './table-skeleton'
import type { DataTableColumnClassName, DataTableViewProps } from './types'

/**
 * A sticky header has to be opaque or the rows scrolling under it show through.
 * The colour travels as a custom property so a pinned header cell — which paints
 * its own opaque background — reads the same value instead of hardcoding a
 * second one (see `column-pinning`).
 */
const STICKY_HEADER_BACKGROUND =
  '**:data-[slot=table-header]:[--table-header-bg:var(--table-header)] **:data-[slot=table-header]:bg-(--table-header-bg)'

/**
 * The plain shell has no separate tinted header. Tell a pinned header cell so
 * explicitly, otherwise it paints `--table-header` while the rest of the row
 * stays on the page background and the empty actions column looks like a block.
 */
const PLAIN_HEADER_BACKGROUND =
  '**:data-[slot=table-header]:[--table-header-bg:var(--background)]'

/** Only add a keyboard stop when arrows can actually move the viewport. */
function useTableScrollRegion() {
  const fadeRef = useScrollFade<HTMLDivElement>()
  const [scrollable, setScrollable] = useState(false)

  useEffect(() => {
    const element = fadeRef.current
    if (!element) return
    const measure = () =>
      setScrollable(
        element.scrollWidth > element.clientWidth ||
          element.scrollHeight > element.clientHeight
      )
    measure()
    if (typeof ResizeObserver === 'undefined') return
    const observer = new ResizeObserver(measure)
    observer.observe(element)
    if (element.firstElementChild) observer.observe(element.firstElementChild)
    return () => observer.disconnect()
  }, [fadeRef])

  return { fadeRef, scrollable }
}

export function DataTableView<TData>(props: DataTableViewProps<TData>) {
  const { fadeRef, scrollable } = useTableScrollRegion()
  const { t } = useTranslation()
  const { table, splitHeader } = props
  // Read on every render rather than memoised on `table`: hiding a column in the
  // view menu changes this count while the table object keeps its identity.
  const rows = table.getRowModel().rows
  const colSpan = table.getVisibleLeafColumns().length
  const getColumnClassName = pinnedColumnClasses(getPinnedSides(table))

  const { pageIndex, pageSize } = table.getState().pagination
  const totalRows = table.getRowCount()
  const caption = t('dataTable.summary', {
    start: formatInt(totalRows === 0 ? 0 : pageIndex * pageSize + 1),
    end: formatInt(pageIndex * pageSize + rows.length),
    total: formatInt(totalRows),
  })

  // Short pages still expose resize handles and must honour saved widths.
  const sized =
    splitHeader ||
    (rows.length > 0 && table.options.enableColumnResizing === true)

  return (
    <div
      className={cn(
        'overflow-hidden rounded-lg border',
        splitHeader && 'flex flex-col',
        props.containerClassName
      )}
    >
      <div
        ref={fadeRef}
        data-slot='table-container'
        data-scroll-fade
        role={scrollable ? 'region' : undefined}
        aria-label={scrollable ? t('dataTable.scrollRegion') : undefined}
        tabIndex={scrollable ? 0 : undefined}
        className={cn(
          'relative w-full focus-visible:outline-focus-ring focus-visible:outline-2 focus-visible:-outline-offset-2',
          splitHeader
            ? 'min-h-0 flex-1 overflow-auto'
            : 'overflow-x-auto overflow-y-hidden',
          splitHeader ? STICKY_HEADER_BACKGROUND : PLAIN_HEADER_BACKGROUND
        )}
      >
        <table
          data-slot='table'
          className='w-full caption-bottom text-sm tabular-nums'
          style={sized ? getTableSizeStyle(table) : undefined}
        >
          <caption className='sr-only'>{caption}</caption>
          {sized && <DataTableColgroup table={table} />}
          <DataTableHeader
            table={table}
            className={cn(
              splitHeader && 'sticky top-0 z-10',
              props.srOnlyHeader && 'sr-only focus-within:not-sr-only'
            )}
            getColumnClassName={getColumnClassName}
          />
          <TableBody>
            {renderBody(props, rows, colSpan, getColumnClassName)}
          </TableBody>
        </table>
      </div>
    </div>
  )
}

function renderBody<TData>(
  props: DataTableViewProps<TData>,
  rows: Row<TData>[],
  colSpan: number,
  getColumnClassName: DataTableColumnClassName
): ReactNode {
  if (props.isLoading) {
    return (
      <TableSkeleton table={props.table} keyPrefix={props.skeletonKeyPrefix} />
    )
  }

  if (rows.length === 0) {
    return renderEmptyState(props, colSpan)
  }

  return rows.map((row) => {
    if (props.renderRow) {
      return props.renderRow(row, {
        // A custom row still has to look pinned where the default one would,
        // so the resolver is handed over rather than reimplemented.
        getCellClassName: (columnId, className) =>
          cn(getColumnClassName(columnId, 'cell'), className),
      })
    }
    const disclosure = props.rowDisclosure
    if (!disclosure)
      return renderDefaultRow(props.table, row, getColumnClassName)
    return (
      <Fragment key={row.id}>
        <DataTableRow
          row={row}
          getColumnClassName={getColumnClassName}
          cellRenderColumns={props.table.options.columns}
          className='cursor-pointer'
          onClick={(event) =>
            rowDisclosureClick(event, () => disclosure.onToggle(row))
          }
        />
        {disclosure.isExpanded(row) && (
          <TableRow className='hover:bg-transparent'>
            <TableCell
              colSpan={colSpan}
              className='bg-muted/15 px-3 py-2.5 sm:pl-8'
            >
              <RowDisclosureContent
                id={disclosure.getContentId(row)}
                label={disclosure.getLabel(row)}
              >
                {disclosure.renderContent(row)}
              </RowDisclosureContent>
            </TableCell>
          </TableRow>
        )}
      </Fragment>
    )
  })
}

function renderEmptyState<TData>(
  props: DataTableViewProps<TData>,
  colSpan: number
) {
  return (
    <TableEmpty
      colSpan={colSpan}
      title={props.emptyTitle}
      description={props.emptyDescription}
      icon={props.emptyIcon}
      isFiltered={props.isFiltered}
      onClearFilters={props.onClearFilters}
    >
      {props.emptyAction}
    </TableEmpty>
  )
}

function renderDefaultRow<TData>(
  table: TanstackTable<TData>,
  row: Row<TData>,
  getColumnClassName: DataTableColumnClassName
) {
  return (
    <DataTableRow
      key={row.id}
      row={row}
      getColumnClassName={getColumnClassName}
      cellRenderColumns={table.options.columns}
    />
  )
}
