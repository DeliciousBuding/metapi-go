// metapi-go/data-table — DataTablePage: the list-page composition.
//
// The structure every list page in the app has, in one place: toolbar → desktop
// table *or* mobile card list → pagination, with the loading skeleton, the empty
// state, the error banner and the bulk-action bar all wired to the same table.
//
// A page hands over a TanStack table (from `useDataTable`) plus its copy, and
// this file owns the rest — including the responsive split, so no page has to
// call `useMediaQuery` itself. The two escape hatches are narrow on purpose:
// `toolbarProps` configures the standard toolbar, `renderRow` replaces a row.
// Between them they cover expanded rows and row navigation, which is everything
// the current pages need; a third hatch would only be a way to fork the layout.
import type { Row, Table as TanstackTable } from '@tanstack/react-table'
import * as React from 'react'
import { useTranslation } from 'react-i18next'

import { QueryErrorBanner } from '@/components/common/query-error-banner'
import { useMediaQuery } from '@/hooks/use-media-query'
import { TABLE_MOBILE_MEDIA_QUERY } from '@/lib/breakpoints'
import { cn } from '@/lib/utils'

import { DataTableView } from '../core/data-table-view'
import { DataTablePagination } from '../core/pagination'
import type {
  DataTableRenderRowHelpers,
  DataTableRowDisclosure,
} from '../core/types'
import { DataTableToolbar } from '../toolbar/toolbar'
import { MobileCardList } from './mobile-card-list'

/**
 * Pass-through configuration for the default {@link DataTableToolbar}.
 */
type DataTablePageToolbarProps<TData> = Omit<
  React.ComponentProps<typeof DataTableToolbar<TData>>,
  'table'
>

/**
 * The shared list-page error contract: hand the list query's error to the page
 * and the banner renders through {@link QueryErrorBanner}. The union makes
 * `errorMessageKey` a compile-time requirement next to `error`, so a page cannot
 * render the banner with no message to show.
 */
type DataTablePageErrorProps =
  | {
      error?: null
      errorMessageKey?: undefined
      onErrorRetry?: undefined
      isErrorRetrying?: undefined
      errorPlacement?: undefined
    }
  | {
      /**
       * List-query error. Non-null renders the shared QueryErrorBanner:
       * 'replace' (default) swaps the whole table region for the banner;
       * 'inline' keeps stale rows visible under the banner.
       */
      error: Error | null
      /**
       * i18n key whose template interpolates `{{message}}`
       * (e.g. `accounts.page.loadError`).
       */
      errorMessageKey: string
      /** Retry handler for the banner — typically `() => query.refetch()`. */
      onErrorRetry?: () => void
      /** True while the retry request is in flight. */
      isErrorRetrying?: boolean
      /**
       * 'replace' (default): banner replaces toolbar/table/pagination.
       * 'inline': banner renders above the table so placeholderData rows
       * stay visible (e.g. oauth, proxy-logs).
       */
      errorPlacement?: 'replace' | 'inline'
    }

export type DataTablePageProps<TData> = DataTablePageErrorProps & {
  /** TanStack table instance, normally the one `useDataTable` returned. */
  table: TanstackTable<TData>

  /** First load — renders the skeleton body / skeleton cards. */
  isLoading?: boolean

  /**
   * Active refetch flag from TanStack Query. Quiet background polls stay at
   * full opacity so auto-refreshing pages never pulse every few seconds; pair
   * with `isPlaceholderData` to dim only during user-driven page/filter
   * transitions.
   */
  isFetching?: boolean

  /**
   * True when TanStack Query is showing previous-page/filter placeholder rows
   * while fetching the next view. Triggers a subtle non-blocking dim (`opacity-80`)
   * without pulsing on silent background polls (`isFetching && !isPlaceholderData`).
   */
  isPlaceholderData?: boolean

  /** Empty-state copy, used by both the desktop table and the mobile list. */
  emptyTitle?: string
  emptyDescription?: string

  /** Empty-state extra content — e.g. a "Create" button under the message. */
  emptyAction?: React.ReactNode

  /** Per-entity empty-state icon (defaults to a generic database glyph). */
  emptyIcon?: React.ReactNode

  /**
   * Configuration for the default {@link DataTableToolbar}. Omit it or pass
   * `null` for a page with no toolbar at all.
   */
  toolbarProps?: DataTablePageToolbarProps<TData> | null

  /**
   * Bulk-action bar, typically a wrapped {@link DataTableBulkActions}. It owns
   * its own visibility. Rendered on mobile too: the card list surfaces row
   * selection whenever the table has a `select` column, so bulk
   * enable/disable/delete stay reachable on touch.
   */
  bulkActions?: React.ReactNode

  /**
   * Replaces the default desktop row mapping — for expanded rows, aggregate
   * rows, or click-on-row navigation. The helper carries the pinned-column
   * class resolver, so a custom row still looks pinned where a default one
   * would. Mobile keeps rendering cards either way.
   */
  renderRow?: (
    row: Row<TData>,
    helpers: DataTableRenderRowHelpers
  ) => React.ReactNode
  /** Feature-owned expansion state and lazily mounted content. */
  rowDisclosure?: DataTableRowDisclosure<TData>

  /** React key prefix for skeleton rows; distinct per table when two share a page. */
  skeletonKeyPrefix?: string

  /** Class for the toolbar+table column. */
  className?: string

  /**
   * Let the desktop table take the available page height and scroll inside its
   * body while the header stays pinned. Defaults to `true`; a short embedded
   * list (the downstream keys section) turns it off and grows with its rows.
   */
  fixedHeight?: boolean

  /** Hide the heading row visually while retaining table semantics. */
  srOnlyHeader?: boolean
}

/**
 * ```tsx
 * <DataTablePage
 *   table={table}
 *   isLoading={query.isLoading}
 *   isFetching={query.isFetching}
 *   error={query.error as Error | null}
 *   errorMessageKey='x.page.loadError'
 *   onErrorRetry={() => query.refetch()}
 *   isErrorRetrying={query.isFetching}
 *   emptyTitle={t('No X Found')}
 *   toolbarProps={{ searchPlaceholder: t('Filter...'), filters }}
 *   bulkActions={<MyBulkActions table={table} />}
 * />
 * ```
 */
export function DataTablePage<TData>(props: DataTablePageProps<TData>) {
  // Shared constant (lib/breakpoints): ≤640px renders the MobileCardList;
  // above it the desktop table keeps horizontal scrolling. The 641–767px
  // band intentionally still uses the mobile drawer navigation (768px
  // threshold in useIsMobile) — see lib/breakpoints for the rationale.
  const showMobile = useMediaQuery(TABLE_MOBILE_MEDIA_QUERY)
  const { t } = useTranslation()
  const rowCount = props.table.getRowModel().rows.length

  const errorBanner = props.error ? (
    <QueryErrorBanner
      error={props.error}
      messageKey={props.errorMessageKey}
      onRetry={props.onErrorRetry}
      isRetrying={props.isErrorRetrying}
    >
      {props.errorPlacement === 'inline' && rowCount > 0 && (
        <span className='text-muted-foreground text-sm'>
          {t('dataTable.staleRows')}
        </span>
      )}
    </QueryErrorBanner>
  ) : null

  // Replace placement (default): the failed load swaps the whole region —
  // toolbar, table, and pagination — so a stale cache can never read as
  // current data. Inline placement keeps the table under the banner.
  if (errorBanner && props.errorPlacement !== 'inline') {
    return errorBanner
  }

  // An inline failure without cached rows says nothing about the result set.
  // Keep the toolbar mounted through retry so focus and search drafts survive.
  const showResults = !errorBanner || rowCount > 0

  const tableState = props.table.getState()
  const isFiltered =
    (tableState.columnFilters ?? []).length > 0 ||
    Boolean(tableState.globalFilter) ||
    props.toolbarProps?.hasAdditionalFilters === true ||
    props.toolbarProps?.hasExpandedActiveFilters === true
  // The toolbar owns the draft as well as Reset. Only a toolbar-less list
  // needs a separate reset action inside the empty state.
  const clearFilters = props.toolbarProps
    ? undefined
    : () => {
        props.table.resetColumnFilters(true)
        props.table.setGlobalFilter('')
      }

  // A few rows do not need an internal scroll region. Let the table and its
  // border end with the data instead of filling the rest of a desktop viewport.
  // Loaded pages with more rows keep the sticky header and bounded scrolling.
  const fixedHeight =
    props.fixedHeight !== false &&
    !showMobile &&
    (props.isLoading || rowCount > 4)
  return (
    <>
      {errorBanner}
      <div
        className={cn(
          fixedHeight
            ? 'flex h-full min-h-0 flex-col gap-2.5 sm:gap-3'
            : 'space-y-2.5 sm:space-y-3',
          props.className
        )}
      >
        {props.toolbarProps && (
          <DataTableToolbar table={props.table} {...props.toolbarProps} />
        )}

        {showResults &&
          (showMobile ? (
            // Phone cards grow with their rows and scroll with the page. Keeping
            // the desktop's fixed-height flex region here clipped later cards
            // behind the pagination footer, leaving no scrollable way to reach
            // them.
            <MobileCardList
              table={props.table}
              isLoading={props.isLoading}
              emptyTitle={props.emptyTitle}
              emptyDescription={props.emptyDescription}
              emptyAction={props.emptyAction}
              emptyIcon={props.emptyIcon}
              isFiltered={isFiltered}
              onClearFilters={clearFilters}
              rowDisclosure={props.rowDisclosure}
            />
          ) : (
            <DataTableView
              table={props.table}
              isLoading={props.isLoading}
              emptyTitle={props.emptyTitle}
              emptyDescription={props.emptyDescription}
              emptyAction={props.emptyAction}
              emptyIcon={props.emptyIcon}
              isFiltered={isFiltered}
              onClearFilters={clearFilters}
              skeletonKeyPrefix={props.skeletonKeyPrefix}
              renderRow={props.renderRow}
              rowDisclosure={props.rowDisclosure}
              splitHeader={fixedHeight}
              srOnlyHeader={props.srOnlyHeader}
              containerClassName={cn(
                fixedHeight && 'min-h-0 flex-1',
                'transition-opacity duration-150',
                // Subtle dim only during user-driven page/filter transitions
                // (`isPlaceholderData`) — never pulse on quiet background
                // auto-polling (`isFetching && !isPlaceholderData`), and never
                // block pointer events so rows stay interactive.
                props.isPlaceholderData && !props.isLoading && 'opacity-80'
              )}
            />
          ))}
      </div>

      {showResults && props.bulkActions}
      {showResults && (
        <div className='pt-2'>
          <DataTablePagination table={props.table} />
        </div>
      )}
    </>
  )
}
