// metapi-go/data-table — DataTableToolbar: the filter row above a list page.
//
// Query controls and view/actions have separate wrapping groups. Expanded
// filters live below them so revealing a filter cannot displace the primary
// search field or scatter the action cluster.
//
// The toolbar owns the search *draft*, not the search value: commits are
// debounced, so between keystrokes the input shows what the user typed while
// the table still holds the last settled value.
import type { Table } from '@tanstack/react-table'
import { ChevronDown, Search, X as Cross2Icon } from 'lucide-react'
import * as React from 'react'
import { useState, type ReactNode } from 'react'
import { useTranslation } from 'react-i18next'

import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { cn } from '@/lib/utils'

import { useDebounce } from '../hooks/use-debounce'
import { DataTableFacetedFilter } from './faceted-filter'
import { DataTableViewOptions } from './view-options'

type FilterDef = {
  columnId: string
  title: string
  options: {
    label: string
    value: string
    icon?: React.ComponentType<{ className?: string }>
    iconNode?: React.ReactNode
    count?: number
  }[]
  singleSelect?: boolean
}

/**
 * What the user has typed but not yet committed. `baseValue` is the committed
 * value it was typed against, which is how a draft tells "still mine" apart
 * from "the table moved on without me" (Reset, a URL sync, another filter).
 */
type SearchDraft = {
  baseValue: string
  value: string
}

const DEFAULT_SEARCH_DEBOUNCE_MS = 300

function isEditableFocusTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  const tag = target.tagName
  if (tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT') return true
  if (target.isContentEditable) return true
  const role = target.getAttribute('role')
  return (
    role === 'textbox' ||
    role === 'combobox' ||
    role === 'listbox' ||
    role === 'searchbox'
  )
}

function hasOpenModalDialog(): boolean {
  return (
    document.querySelector(
      '[role="dialog"][aria-modal="true"], [role="alertdialog"], [data-slot="dialog-content"], [data-slot="sheet-content"]'
    ) !== null
  )
}

export type DataTableToolbarProps<TData> = {
  table: Table<TData>
  /**
   * Placeholder for the search input. Defaults to `t('Filter...')`.
   */
  searchPlaceholder?: string
  /**
   * Delay before a keystroke reaches the table's global filter. Defaults to
   * 300ms: filtering re-runs over the whole page of rows, so a page that
   * filters as you type should not pay for that per keystroke.
   */
  searchDebounceMs?: number
  /**
   * Column filter chips (faceted multi-select / single-select). A chip whose
   * `columnId` does not resolve to a column is skipped rather than rendered
   * empty.
   */
  filters?: FilterDef[]
  /**
   * Extra controls in the filter flow, after the search input — e.g. the
   * status `<Select>` and date range the proxy-log page drives from the URL.
   */
  additionalSearch?: ReactNode
  /**
   * Whether filters this toolbar does not own (`additionalSearch`,
   * `expandable`, or anything the page keeps in the URL) are active. Decides
   * Reset visibility once the table itself reports no filter.
   */
  hasAdditionalFilters?: boolean
  /**
   * Called after Reset has cleared the table's own filters, so the page can
   * clear the state it owns.
   */
  onReset?: () => void
  /**
   * Extra filter inputs behind the Expand/Collapse toggle. They join the same
   * wrapping flow when expanded.
   */
  expandable?: ReactNode
  /**
   * Highlights the collapsed toggle when an `expandable` input holds a value,
   * so a hidden filter is still visible as active.
   */
  hasExpandedActiveFilters?: boolean
  /**
   * Action buttons rendered before Reset in the right-hand cluster — the
   * page's primary entry points (Add site, Import accounts, …).
   */
  preActions?: ReactNode
  /**
   * Extra control rendered after Reset, before the column-visibility menu.
   */
  viewToggle?: ReactNode
}

export function DataTableToolbar<TData>(props: DataTableToolbarProps<TData>) {
  const { t } = useTranslation()
  const searchInputRef = React.useRef<HTMLInputElement>(null)
  const [expanded, setExpanded] = useState(false)
  const [draft, setDraft] = useState<SearchDraft | null>(null)
  // True between compositionstart and compositionend. An IME builds a string
  // across several keystrokes; committing (or debouncing) the intermediate
  // text would filter on half-typed pinyin.
  const [composing, setComposing] = useState(false)

  const committed =
    (props.table.getState().globalFilter as string | undefined) ?? ''
  const liveDraft =
    draft && (composing || draft.baseValue === committed) ? draft : null
  const searchValue = liveDraft?.value ?? committed
  const debouncedSearchValue = useDebounce(
    searchValue,
    props.searchDebounceMs ?? DEFAULT_SEARCH_DEBOUNCE_MS
  )

  const isFiltered =
    (props.table.getState().columnFilters ?? []).length > 0 ||
    committed !== '' ||
    props.hasAdditionalFilters === true ||
    props.hasExpandedActiveFilters === true

  const commitSearchValue = React.useCallback(
    (value: string) => {
      if (value !== committed) {
        props.table.setGlobalFilter(value)
      }
    },
    [committed, props.table]
  )

  // The debounce has settled — the debounced value caught up with what the
  // input shows — and the table has not been told yet: publish it.
  React.useEffect(() => {
    if (composing || debouncedSearchValue !== searchValue) {
      return
    }
    commitSearchValue(debouncedSearchValue)
  }, [commitSearchValue, composing, debouncedSearchValue, searchValue])

  const handleSearchChange = (event: React.ChangeEvent<HTMLInputElement>) => {
    setDraft({ baseValue: committed, value: event.target.value })
  }

  const handleCompositionEnd = (
    event: React.CompositionEvent<HTMLInputElement>
  ) => {
    setComposing(false)
    setDraft({ baseValue: committed, value: event.currentTarget.value })
  }

  // Enter commits the draft instead of waiting out the debounce, so
  // "type → Enter" behaves like an explicit search.
  const handleSearchKeyDown = (
    event: React.KeyboardEvent<HTMLInputElement>
  ) => {
    if (
      event.key !== 'Enter' ||
      composing ||
      event.nativeEvent.isComposing ||
      event.nativeEvent.keyCode === 229
    )
      return
    event.preventDefault()
    commitSearchValue(searchValue)
  }

  const clearSearchValue = () => {
    setComposing(false)
    setDraft(null)
    commitSearchValue('')
  }

  const handleReset = () => {
    clearSearchValue()
    props.table.resetColumnFilters(true)
    props.onReset?.()
    searchInputRef.current?.focus()
  }

  // Press `/` anywhere outside editable controls and open dialogs to focus the
  // page's table search input, matching standard keyboard-first consoles.
  React.useEffect(() => {
    function handleGlobalKeyDown(event: KeyboardEvent) {
      if (
        event.key !== '/' ||
        event.metaKey ||
        event.ctrlKey ||
        event.altKey ||
        event.shiftKey ||
        event.isComposing ||
        event.keyCode === 229 ||
        event.defaultPrevented
      ) {
        return
      }
      if (isEditableFocusTarget(event.target)) return
      if (hasOpenModalDialog()) return
      const input = searchInputRef.current
      if (!input || input.disabled) return
      event.preventDefault()
      input.focus()
      input.select()
    }
    window.addEventListener('keydown', handleGlobalKeyDown)
    return () => window.removeEventListener('keydown', handleGlobalKeyDown)
  }, [])

  const placeholder = props.searchPlaceholder ?? t('Filter...')
  const hasExpandable = props.expandable != null

  return (
    <div className='space-y-3'>
      <div className='flex flex-wrap items-start gap-2 sm:gap-3'>
        <div className='flex min-w-0 flex-1 basis-full flex-wrap items-center gap-2 sm:basis-64'>
          <div className='relative w-full min-w-40 sm:w-50 lg:w-60'>
            <Search
              className='text-muted-foreground pointer-events-none absolute start-2.5 top-1/2 size-4 -translate-y-1/2'
              aria-hidden='true'
            />
            <Input
              ref={searchInputRef}
              aria-label={placeholder}
              placeholder={placeholder}
              value={searchValue}
              onChange={handleSearchChange}
              onKeyDown={handleSearchKeyDown}
              onCompositionStart={() => setComposing(true)}
              onCompositionEnd={handleCompositionEnd}
              className={cn(
                'h-8 w-full rounded-md ps-9',
                searchValue !== '' && 'pe-8'
              )}
            />
            {searchValue !== '' && (
              <Button
                type='button'
                variant='ghost'
                size='icon-xs'
                aria-label={t('Clear search')}
                onClick={clearSearchValue}
                className='text-muted-foreground hover:text-foreground absolute top-1/2 right-1 -translate-y-1/2'
              >
                <Cross2Icon className='size-3.5' />
              </Button>
            )}
          </div>

          {props.additionalSearch}

          {(props.filters ?? []).map((filter) => {
            const column = props.table.getColumn(filter.columnId)
            if (!column) return null
            return (
              <DataTableFacetedFilter
                key={filter.columnId}
                column={column}
                title={filter.title}
                options={filter.options}
                singleSelect={filter.singleSelect}
              />
            )
          })}
        </div>

        {/* `shrink-0` is deliberately absent from the cluster: an over-long
          `viewToggle` (the routes page's "show zero-channel models" switch)
          must not push the View Options button past the viewport. With
          `min-w-0` its label truncates and the button wraps to its own tight
          line instead of being clipped by the page's overflow-x hidden. */}
        <div className='ms-auto flex min-w-0 flex-wrap items-center justify-end gap-1.5 sm:gap-2'>
          {props.preActions}
          {isFiltered && (
            <Button
              variant='ghost'
              size='sm'
              onClick={handleReset}
              className='text-muted-foreground hover:text-foreground gap-1 px-2'
            >
              {t('common.resetFilters')}
              <Cross2Icon />
            </Button>
          )}
          {props.viewToggle}
          <DataTableViewOptions table={props.table} />
          {hasExpandable && (
            <Button
              variant='ghost'
              size='sm'
              onClick={() => setExpanded((previous) => !previous)}
              aria-expanded={expanded}
              className={cn(
                'text-muted-foreground hover:text-foreground gap-1 px-2',
                props.hasExpandedActiveFilters &&
                  !expanded &&
                  'text-primary hover:text-primary'
              )}
            >
              {expanded ? t('Collapse') : t('Expand')}
              <ChevronDown
                className={cn(
                  'size-3.5 transition-transform duration-200',
                  expanded && 'rotate-180'
                )}
              />
            </Button>
          )}
        </div>
      </div>
      {expanded && (
        <div className='bg-muted/30 flex flex-wrap items-center gap-2 rounded-lg border p-3'>
          {props.expandable}
        </div>
      )}
    </div>
  )
}
