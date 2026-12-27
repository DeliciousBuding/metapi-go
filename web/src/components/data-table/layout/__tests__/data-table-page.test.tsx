// Regression test for the table page's background-refetch indicator. While
// `isFetching`, the container may dim slightly but must never carry
// `pointer-events-none` — rows stay rendered (placeholderData) and every
// click must still land (issue #889).
import '@testing-library/jest-dom/vitest'
import {
  getCoreRowModel,
  getPaginationRowModel,
  useReactTable,
  type ColumnDef,
} from '@tanstack/react-table'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type * as React from 'react'

import '@/i18n/config'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'

import { DataTablePage } from '../data-table-page'

type ProbeRow = { id: number; name: string }

const probeRows: ProbeRow[] = [
  { id: 1, name: 'alpha' },
  { id: 2, name: 'beta' },
]

const probeColumns: ColumnDef<ProbeRow, unknown>[] = [
  { accessorKey: 'name', header: 'Name' },
]

beforeAll(() => {
  // useMediaQuery queries matchMedia under jsdom; report desktop so the
  // desktop table branch renders.
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches: false,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  })
})

afterEach(() => cleanup())

/**
 * The bordered container the desktop table renders into.
 *
 * Scoped deliberately: the pagination footer is a *sibling* of it, and its
 * lucide chevrons carry `pointer-events-none` the way every icon in the app
 * does — an icon must not eat the click of the button it sits in. What #889 was
 * about is the table region itself never becoming click-proof while a
 * background refetch dims it.
 */
function tableRegion(container: HTMLElement) {
  const region = container.querySelector('.overflow-hidden.rounded-lg.border')
  if (!region) throw new Error('the table region did not render')
  return region
}

function renderDataTablePage(options: {
  isFetching?: boolean
  isPlaceholderData?: boolean
}) {
  function Harness() {
    const table = useReactTable({
      data: probeRows,
      columns: probeColumns,
      getCoreRowModel: getCoreRowModel(),
      getPaginationRowModel: getPaginationRowModel(),
    })
    return (
      <DataTablePage
        table={table}
        isFetching={options.isFetching}
        isPlaceholderData={options.isPlaceholderData}
        toolbarProps={null}
      />
    )
  }
  return render(<Harness />)
}

describe('DataTablePage background refetch indicator', () => {
  it('keeps full opacity during quiet background polling without pulsing', () => {
    const { container } = renderDataTablePage({
      isFetching: true,
      isPlaceholderData: false,
    })

    expect(screen.getByText('alpha')).toBeInTheDocument()
    expect(screen.getByText('beta')).toBeInTheDocument()
    expect(
      tableRegion(container).querySelector('.pointer-events-none')
    ).toBeNull()
    expect(container.querySelector('.opacity-80')).toBeNull()
  })

  it('dims gently during user-driven placeholder transitions without blocking pointer events', () => {
    const { container } = renderDataTablePage({
      isFetching: true,
      isPlaceholderData: true,
    })

    // Rows stay visible through the page/filter transition.
    expect(screen.getByText('alpha')).toBeInTheDocument()
    expect(screen.getByText('beta')).toBeInTheDocument()

    // No element in the table region may swallow clicks while transitioning.
    expect(
      tableRegion(container).querySelector('.pointer-events-none')
    ).toBeNull()
    expect(container.querySelector('.opacity-80')).not.toBeNull()
  })

  it('renders at full opacity when idle', () => {
    const { container } = renderDataTablePage({ isFetching: false })

    expect(screen.getByText('alpha')).toBeInTheDocument()
    expect(
      tableRegion(container).querySelector('.pointer-events-none')
    ).toBeNull()
    expect(container.querySelector('.opacity-80')).toBeNull()
  })
})

describe('DataTablePage error contract', () => {
  function renderWithError(options: {
    placement?: 'replace' | 'inline'
    onRetry?: () => void
    data?: ProbeRow[]
  }) {
    function Harness({ failed = true }: { failed?: boolean }) {
      const table = useReactTable({
        data: options.data ?? probeRows,
        columns: probeColumns,
        getCoreRowModel: getCoreRowModel(),
        getPaginationRowModel: getPaginationRowModel(),
      })
      return (
        <DataTablePage
          table={table}
          error={failed ? new Error('boom') : null}
          errorMessageKey='sites.page.loadError'
          onErrorRetry={options.onRetry}
          errorPlacement={options.placement}
          toolbarProps={{ searchPlaceholder: 'Search widgets' }}
          emptyTitle='No widgets'
          emptyAction={<button type='button'>Add widget</button>}
        />
      )
    }
    const { rerender } = render(<Harness />)
    return () => rerender(<Harness failed={false} />)
  }

  it('replace placement swaps the whole table region for the banner', () => {
    renderWithError({})

    expect(screen.getByRole('alert')).toHaveTextContent('boom')
    // Stale rows must not read as current data.
    expect(screen.queryByText('alpha')).not.toBeInTheDocument()
  })

  it('inline placement keeps the rows visible under the banner', () => {
    renderWithError({ placement: 'inline' })

    expect(screen.getByRole('alert')).toHaveTextContent('boom')
    expect(screen.getByText('Showing previously loaded data.')).toBeVisible()
    expect(screen.getByText('alpha')).toBeInTheDocument()
  })

  it('keeps the toolbar but never claims an inline failure is an empty list', () => {
    const recover = renderWithError({ placement: 'inline', data: [] })
    expect(screen.getByRole('alert')).toHaveTextContent('boom')
    const search = screen.getByRole('textbox', { name: 'Search widgets' })
    search.focus()
    fireEvent.change(search, { target: { value: 'new draft' } })
    expect(screen.queryByText('No widgets')).toBeNull()
    expect(screen.queryByText('Add widget')).toBeNull()
    expect(screen.queryByText('Showing previously loaded data.')).toBeNull()
    recover()
    expect(screen.queryByRole('alert')).toBeNull()
    expect(screen.getByRole('textbox')).toHaveValue('new draft')
    expect(search).toHaveFocus()
  })

  it('banner Retry invokes onErrorRetry', () => {
    const onRetry = vi.fn()
    renderWithError({ onRetry })

    fireEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(onRetry).toHaveBeenCalledTimes(1)
  })
})

describe('empty-state contract (#1356)', () => {
  function renderEmpty(options: { emptyIcon?: React.ReactNode }) {
    function Harness() {
      const table = useReactTable({
        data: [] as ProbeRow[],
        columns: probeColumns,
        getCoreRowModel: getCoreRowModel(),
        getPaginationRowModel: getPaginationRowModel(),
      })
      return (
        <DataTablePage
          table={table}
          toolbarProps={null}
          emptyTitle='Nothing here'
          emptyIcon={options.emptyIcon}
        />
      )
    }
    return render(<Harness />)
  }

  it('hides the pagination footer when the first page has zero rows', () => {
    renderEmpty({})

    // A zero-row first page has nothing to page through; the footer (Total +
    // nav) must not render at all.
    expect(screen.queryByText('Total:')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Go to first page' })
    ).not.toBeInTheDocument()
  })

  it('shows the pagination footer when rows exist', () => {
    function Harness() {
      const table = useReactTable({
        data: probeRows,
        columns: probeColumns,
        getCoreRowModel: getCoreRowModel(),
        getPaginationRowModel: getPaginationRowModel(),
      })
      return <DataTablePage table={table} toolbarProps={null} />
    }
    render(<Harness />)

    expect(screen.getByText('Total:')).toBeInTheDocument()
  })

  it('renders the per-entity empty icon when given, the fallback otherwise', () => {
    const { unmount } = renderEmpty({
      emptyIcon: <svg data-testid='entity-icon' />,
    })
    expect(screen.getByTestId('entity-icon')).toBeInTheDocument()
    unmount()

    renderEmpty({})
    expect(screen.queryByTestId('entity-icon')).not.toBeInTheDocument()
    // The fallback database glyph keeps rendering (lucide svg).
    expect(screen.getByText('Nothing here')).toBeInTheDocument()
    expect(screen.queryByText(/adjusting your filters/i)).toBeNull()
  })
})
