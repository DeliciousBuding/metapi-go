// Regression test: `DataTablePage`'s `emptyAction` slot must reach the
// mobile card list empty state (audit #1029 batch B). Previously the CTA
// rendered on desktop only — mobile fell back to a plain empty state with
// no action button, stranding empty-state CTAs on 8 entity pages.
import '@testing-library/jest-dom/vitest'
import {
  getCoreRowModel,
  getFilteredRowModel,
  getPaginationRowModel,
  useReactTable,
  type ColumnDef,
  type RowSelectionState,
} from '@tanstack/react-table'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'

import '@/i18n/config'
import { SafeExternalLink } from '@/components/common/safe-external-link'
import { Checkbox } from '@/components/ui/checkbox'

import { TruncatedCell } from '../../core/truncated-cell'
import { DataTablePage } from '../data-table-page'

type ProbeRow = { id: number; name: string }

const probeColumns: ColumnDef<ProbeRow, unknown>[] = [
  { accessorKey: 'name', header: 'Name' },
]

function setMediaQuery(matches: boolean) {
  Object.defineProperty(window, 'matchMedia', {
    writable: true,
    value: vi.fn().mockImplementation((query: string) => ({
      matches,
      media: query,
      onchange: null,
      addListener: vi.fn(),
      removeListener: vi.fn(),
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
      dispatchEvent: vi.fn(),
    })),
  })
}

afterEach(() => cleanup())

function renderEmptyPage() {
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
        emptyTitle='No widgets'
        emptyAction={<button type='button'>Create widget</button>}
        toolbarProps={null}
      />
    )
  }
  return render(<Harness />)
}

describe('DataTablePage emptyAction on mobile', () => {
  it('renders the empty action in the mobile card list', () => {
    setMediaQuery(true)
    renderEmptyPage()

    expect(screen.getByText('No widgets')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Create widget' })
    ).toBeInTheDocument()
  })

  it('renders the empty action on desktop', () => {
    setMediaQuery(false)
    renderEmptyPage()

    expect(screen.getByText('No widgets')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Create widget' })
    ).toBeInTheDocument()
  })
})

describe('external-filter empty state', () => {
  it.each([true, false])(
    'keeps a reset on toolbar-less lists on mobile=%s',
    (mobile) => {
      setMediaQuery(mobile)
      function Harness() {
        const table = useReactTable({
          data: [{ id: 1, name: 'Alpha' }],
          columns: probeColumns,
          initialState: { columnFilters: [{ id: 'name', value: 'missing' }] },
          getCoreRowModel: getCoreRowModel(),
          getFilteredRowModel: getFilteredRowModel(),
        })
        return <DataTablePage table={table} />
      }
      render(<Harness />)
      expect(screen.getByText('No results')).toBeVisible()
      fireEvent.click(screen.getByRole('button', { name: 'Reset filters' }))
      expect(screen.getByText('Alpha')).toBeVisible()
    }
  )

  it.each([true, false])('clears page-owned filters on mobile=%s', (mobile) => {
    setMediaQuery(mobile)
    function Harness() {
      const [filtered, setFiltered] = useState(true)
      const table = useReactTable({
        data: filtered ? [] : [{ id: 1, name: 'Restored result' }],
        columns: probeColumns,
        getCoreRowModel: getCoreRowModel(),
        getPaginationRowModel: getPaginationRowModel(),
      })
      return (
        <DataTablePage
          table={table}
          emptyTitle='No widgets'
          emptyAction={<button type='button'>Create widget</button>}
          toolbarProps={{
            hasAdditionalFilters: filtered,
            onReset: () => setFiltered(false),
          }}
        />
      )
    }
    render(<Harness />)
    expect(screen.queryByText('No widgets')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Create widget' })
    ).not.toBeInTheDocument()
    const search = screen.getByRole('textbox')
    fireEvent.change(search, { target: { value: 'unfinished' } })
    expect(screen.getAllByRole('button', { name: /Reset/ })).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: 'Reset filters' }))
    expect(search).toHaveValue('')
    expect(search).toHaveFocus()
    expect(screen.getByText('Restored result')).toBeInTheDocument()
  })
})

describe('mobile cards', () => {
  it('preserves the rendered link when opening a long full-width field', () => {
    setMediaQuery(true)
    const url = `https://example.com/${'path/'.repeat(24)}`
    function Harness() {
      const table = useReactTable({
        data: [{ name: 'Service', url }],
        columns: [
          { accessorKey: 'name', meta: { mobileTitle: true } },
          {
            accessorKey: 'url',
            meta: { mobileFullWidth: true },
            cell: ({ row }) => (
              <SafeExternalLink url={row.original.url}>
                {row.original.url}
              </SafeExternalLink>
            ),
          },
        ],
        getCoreRowModel: getCoreRowModel(),
      })
      return <DataTablePage table={table} />
    }
    render(<Harness />)
    const show = screen.getByRole('button', { name: 'Show full text' })
    fireEvent.click(show)
    expect(show).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByRole('link', { name: url })).toHaveAttribute('href', url)
    expect(screen.getAllByText(url)).toHaveLength(1)
  })

  it('keeps identity, status and actions while exposing long text only once', () => {
    setMediaQuery(true)
    const view = vi.fn()
    const toggle = vi.fn()
    const description = 'Long model description. '.repeat(8).trim()
    function Harness() {
      const table = useReactTable({
        data: [{ id: 1, name: 'Sample model' }],
        columns: [
          {
            accessorKey: 'name',
            meta: { mobileTitle: true },
            cell: ({ row }) => (
              <>
                <button type='button' onClick={view}>
                  {row.original.name}
                </button>
                <TruncatedCell>{description}</TruncatedCell>
              </>
            ),
          },
          { id: 'status', meta: { mobileBadge: true }, cell: () => 'Online' },
          { id: 'internal', cell: () => 'User-hidden' },
          {
            id: 'notes',
            meta: { mobileHidden: true },
            cell: () => 'Desktop only',
          },
          {
            id: 'actions',
            meta: { mobileActionsInHeader: true },
            cell: () => <button type='button'>Actions</button>,
          },
        ],
        initialState: { columnVisibility: { internal: false } },
        getCoreRowModel: getCoreRowModel(),
      })
      return (
        <DataTablePage
          table={table}
          rowDisclosure={{
            isExpanded: () => false,
            onToggle: toggle,
            getContentId: () => 'details',
            getLabel: () => 'Details',
            renderContent: () => null,
          }}
        />
      )
    }
    render(<Harness />)
    expect(screen.getByText('Online')).toBeVisible()
    expect(screen.getAllByRole('listitem')).toHaveLength(1)
    expect(screen.getByRole('button', { name: 'Actions' })).toBeVisible()
    expect(screen.queryByText('User-hidden')).toBeNull()
    expect(screen.queryByText('Desktop only')).toBeNull()
    const more = screen.getByRole('button', { name: 'Show full text' })
    expect(more).toHaveAttribute('aria-expanded', 'false')
    fireEvent.click(more)
    expect(more).toHaveAttribute('aria-expanded', 'true')
    expect(more).toHaveAttribute(
      'aria-controls',
      screen.getByText(description).id
    )
    fireEvent.click(screen.getByRole('button', { name: 'Sample model' }))
    expect(view).toHaveBeenCalledOnce()
    expect(toggle).not.toHaveBeenCalled()
  })

  it('selects only from the checkbox, not a tap on the card surface', async () => {
    setMediaQuery(true)

    function Harness() {
      const [rowSelection, setRowSelection] = useState<RowSelectionState>({})
      const table = useReactTable({
        data: [{ id: 1, name: 'alpha' }],
        columns: [
          {
            id: 'select',
            cell: ({ row }) => (
              <Checkbox
                checked={row.getIsSelected()}
                onCheckedChange={(checked) =>
                  row.toggleSelected(Boolean(checked))
                }
                aria-label='Select alpha'
              />
            ),
          },
          ...probeColumns,
        ] as ColumnDef<ProbeRow, unknown>[],
        enableRowSelection: true,
        state: { rowSelection },
        onRowSelectionChange: setRowSelection,
        getCoreRowModel: getCoreRowModel(),
        getPaginationRowModel: getPaginationRowModel(),
      })
      return <DataTablePage table={table} toolbarProps={null} />
    }

    const { container } = render(<Harness />)
    const card = screen.getByText('alpha').closest('[data-mobile-card-row]')
    const checkbox = screen.getByRole('checkbox', { name: 'Select alpha' })
    if (!card) throw new Error('mobile card did not render')
    fireEvent.click(card)
    expect(checkbox).toHaveAttribute('aria-checked', 'false')
    fireEvent.click(checkbox)
    await waitFor(() =>
      expect(
        screen.getByRole('checkbox', { name: 'Select alpha' })
      ).toHaveAttribute('aria-checked', 'true')
    )
    expect(container.querySelector('[data-state=selected]')).not.toBeNull()
  })
})
