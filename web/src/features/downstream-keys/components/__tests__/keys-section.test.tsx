// Behavior test for the downstream API key Sheet's EDIT mode branching.
//
// KeysSection renders a single KeySheetForm sub-component that doubles as
// create and edit:
//   - editingKey === null  → create branch (full schema incl. secret `key`)
//   - editingKey !== null  → edit branch (editKeySchema omits `key`, calls
//                            api.updateDownstreamApiKey(id, partial))
//
// The edit branch was added in a separate commit; this test locks the
// pre-fill, the update call, and the secret-field suppression so the
// branching cannot silently regress to the create path. KeySheetForm is
// rendered inside a minimal <Sheet open><SheetContent> wrapper (the same
// context KeysSection provides in production) so the base-ui Dialog parts
// (SheetTitle/SheetDescription/SheetFooter) have their Root context, plus a
// fresh QueryClientProvider for useQueryClient/useMutation.

import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import type { ReactElement } from 'react'
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest'

import { Sheet, SheetContent } from '@/components/ui/sheet'
import i18n from '@/i18n/config'

import { KeyModelPolicyCell, KeyUsageCell } from '../key-cells'
import { KeySheetForm } from '../key-sheet-form'

// vi.hoisted keeps the mock fn identities stable across the factory's
// re-evaluation, so the vi.mock below can reference them by closure.
const {
  mockCreateKey,
  mockUpdateKey,
  mockGetSites,
  mockToastSuccess,
  mockToastError,
} = vi.hoisted(() => ({
  mockCreateKey: vi.fn(),
  mockUpdateKey: vi.fn(),
  mockGetSites: vi.fn(),
  mockToastSuccess: vi.fn(),
  mockToastError: vi.fn(),
}))

// Mock only the two API methods KeySheetForm actually calls. The rest of the
// `api` barrel stays absent because the form touches nothing else.
vi.mock('@/lib/api', () => ({
  api: {
    createDownstreamApiKey: mockCreateKey,
    updateDownstreamApiKey: mockUpdateKey,
    getSites: mockGetSites,
    getImportedUpstreams: vi.fn().mockResolvedValue({
      items: [
        { id: 7, name: 'Production direct', enabled: true },
        { id: 8, name: 'Backup direct', enabled: false },
      ],
      members: [{ modelName: 'gpt-6' }],
    }),
    getAccountsSnapshot: vi
      .fn()
      .mockResolvedValue({ accounts: [], sites: [], generatedAt: '' }),
    getAccountTokens: vi.fn().mockResolvedValue([]),
  },
}))

// Avoid real sonner side effects (DOM portal + timers) under jsdom.
vi.mock('@/lib/toast', () => ({
  toast: {
    success: mockToastSuccess,
    error: mockToastError,
  },
}))

beforeAll(() => {
  Element.prototype.scrollIntoView = vi.fn()
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  // Radix/base-ui primitives query matchMedia on render; jsdom leaves it
  // undefined otherwise and the form layout crashes.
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

beforeEach(() => {
  mockCreateKey.mockReset()
  mockUpdateKey.mockReset()
  mockGetSites.mockReset()
  mockGetSites.mockResolvedValue([])
  mockToastSuccess.mockReset()
  mockToastError.mockReset()
  // Both mutations resolve successfully so onSuccess → onDone fires.
  mockCreateKey.mockResolvedValue({})
  mockUpdateKey.mockResolvedValue({})
})

afterEach(() => cleanup())

// KeySheetForm needs a QueryClientProvider (useQueryClient + useMutation)
// AND a Sheet/Dialog.Root context — SheetTitle/SheetDescription/SheetFooter
// are base-ui Dialog parts that throw without <Sheet><SheetContent>. The
// react-dom createPortal mock in vitest.setup inlines SheetContent's portal
// so the form lands in the test DOM. A fresh QueryClient per render keeps
// cache state from leaking between cases.
function renderKeySheetForm(props: {
  editingKey: Parameters<typeof KeySheetForm>[0]['editingKey']
  onDone?: () => void
  onCreated?: (target: { id: number; name: string; keyMasked?: string }) => void
  onDirtyChange?: (dirty: boolean) => void
  candidateModels?: string[]
}) {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: 0 },
      mutations: { retry: false },
    },
  })
  const onDone = props.onDone ?? vi.fn()
  const onCreated = props.onCreated ?? vi.fn()
  return {
    onDone,
    onCreated,
    ...render(
      (
        <QueryClientProvider client={queryClient}>
          <Sheet open onOpenChange={() => {}}>
            <SheetContent>
              <KeySheetForm
                editingKey={props.editingKey}
                onDone={onDone}
                onCreated={onCreated}
                onDirtyChange={props.onDirtyChange}
                candidateModels={props.candidateModels}
              />
            </SheetContent>
          </Sheet>
        </QueryClientProvider>
      ) as ReactElement
    ),
  }
}

// A representative editing target: every optional field is populated so the
// pre-fill assertions can cover the inputs that actually render a value.
// NonNullable<...> narrows away the `null` create-mode value so `knownKey.id`
// is usable in the update-call assertion without a null guard.
const knownKey = {
  id: 42,
  name: 'My downstream key',
  keyMasked: 'sk-…abc',
  groupName: 'prod',
  enabled: true,
  maxRequests: 1000,
  maxCost: 50,
  usedRequests: 10,
  usedCost: 5,
  expiresAt: null,
  supportedModels: '["gpt-5.5","gpt-*","re:^claude-"]',
} as NonNullable<Parameters<typeof KeySheetForm>[0]['editingKey']>

describe('KeySheetForm — edit mode', () => {
  it('pre-fills form fields from the editing key', () => {
    renderKeySheetForm({ editingKey: knownKey })

    expect(screen.getByLabelText('Name')).toHaveValue('My downstream key')
    expect(screen.getByLabelText('Group name')).toHaveValue('prod')
    // Numeric inputs report valueAsNumber; assert against numbers, not strings.
    expect(screen.getByLabelText('Max requests')).toHaveValue(1000)
    expect(screen.getByLabelText('Max cost')).toHaveValue(50)
    expect(screen.getByText('gpt-5.5')).toBeInTheDocument()
    expect(screen.getByText('gpt-*')).toBeInTheDocument()
    expect(screen.getByText('re:^claude-')).toBeInTheDocument()
    expect(screen.getByTestId('model-policy-form-summary')).toHaveTextContent(
      '3 rules'
    )
  })

  it('hides the secret `key` field (and Generate button) in edit mode', () => {
    renderKeySheetForm({ editingKey: knownKey })

    // The `key` FormField is conditionally null in edit mode — the label,
    // input, and placeholder must all be absent.
    expect(screen.queryByLabelText('Key')).toBeNull()
    expect(screen.queryByPlaceholderText('sk-…')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Generate' })).toBeNull()
  })

  it('calls updateDownstreamApiKey (not create) with a key-less payload on submit', async () => {
    const { onDone } = renderKeySheetForm({ editingKey: knownKey })

    const form = document.querySelector('form')
    if (!form) {
      throw new Error('KeySheetForm did not render its <form>')
    }
    fireEvent.submit(form)

    await waitFor(() => {
      expect(mockUpdateKey).toHaveBeenCalledTimes(1)
    })

    // First arg is the editing key's id; second is the partial payload that
    // must omit `key` and `description` (rotation/description are separate
    // surfaces and the backend treats absent fields as "preserve as-is").
    expect(mockUpdateKey).toHaveBeenCalledWith(
      knownKey.id,
      expect.objectContaining({
        name: 'My downstream key',
        groupName: 'prod',
        maxRequests: 1000,
        maxCost: 50,
        enabled: true,
        expiresAt: '',
        supportedModels: ['gpt-5.5', 'gpt-*', 're:^claude-'],
      })
    )
    const updatePayload = mockUpdateKey.mock.calls[0][1] as Record<
      string,
      unknown
    >
    expect(updatePayload).not.toHaveProperty('key')
    expect(updatePayload).not.toHaveProperty('description')

    // The create path must not have been touched by the edit submit.
    expect(mockCreateKey).not.toHaveBeenCalled()

    // onSuccess invalidates + toasts + calls onDone; assert onDone so the
    // full success side-effect is locked (not just the network call).
    await waitFor(() => {
      expect(onDone).toHaveBeenCalledTimes(1)
    })
    expect(mockToastSuccess).toHaveBeenCalledTimes(1)
    expect(mockToastError).not.toHaveBeenCalled()
  })
})

describe('KeySheetForm — create mode', () => {
  it('shows the key field and calls createDownstreamApiKey (not update) on submit', async () => {
    const { onDone } = renderKeySheetForm({ editingKey: null })

    // Create mode renders the secret `key` field + Generate button.
    expect(screen.getByLabelText('Key')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Generate' })).toBeInTheDocument()

    expect(screen.getByTestId('model-policy-form-summary')).toHaveTextContent(
      'No models authorized'
    )

    // Fill the two required fields (name non-empty, key ≥ 8 chars) so the
    // zodResolver passes and the submit reaches the mutation.
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'New key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-12345678' },
    })

    const form = document.querySelector('form')
    if (!form) {
      throw new Error('KeySheetForm did not render its <form>')
    }
    fireEvent.submit(form)

    await waitFor(() => {
      expect(mockCreateKey).toHaveBeenCalledTimes(1)
    })

    // Create payload carries the full form values, INCLUDING the `key`
    // field — the mirror of the edit-mode omission assertion.
    expect(mockCreateKey).toHaveBeenCalledWith(
      expect.objectContaining({
        name: 'New key',
        key: 'sk-12345678',
        supportedModels: [],
      })
    )
    const createPayload = mockCreateKey.mock.calls[0][0] as Record<
      string,
      unknown
    >
    expect(createPayload).toHaveProperty('key')

    expect(mockUpdateKey).not.toHaveBeenCalled()
    await waitFor(() => {
      expect(onDone).toHaveBeenCalledTimes(1)
    })
    expect(mockToastSuccess).toHaveBeenCalledTimes(1)
  })

  it('opens the created key without overlaying the dialog with a toast', async () => {
    mockCreateKey.mockResolvedValue({
      success: true,
      item: { id: 99, name: 'New key', keyMasked: 'sk-n****y' },
    })
    const { onCreated } = renderKeySheetForm({ editingKey: null })

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'New key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-12345678' },
    })
    const form = document.querySelector('form')
    if (!form) throw new Error('KeySheetForm did not render its <form>')
    fireEvent.submit(form)

    await waitFor(() => {
      expect(mockCreateKey).toHaveBeenCalledTimes(1)
    })
    const createdTarget = { id: 99, name: 'New key', keyMasked: 'sk-n****y' }
    await waitFor(() => expect(onCreated).toHaveBeenCalledTimes(1))
    expect(onCreated).toHaveBeenCalledWith(createdTarget)
    expect(mockToastSuccess).not.toHaveBeenCalled()
  })

  it('sends expiresAt as RFC3339 UTC so the server actually enforces it', async () => {
    // The backend skips the expiry check entirely when it cannot parse
    // expires_at (auth/downstream.go parseISO8601 → parseErr → skip), and a
    // bare datetime-local value parses nowhere in that chain. Lock the wire
    // format end to end, not just in the mapper unit test.
    renderKeySheetForm({ editingKey: null })

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'Expiring key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-expiring-key' },
    })
    fireEvent.change(screen.getByLabelText('Expires at'), {
      target: { value: '2030-01-02T03:04' },
    })

    const form = document.querySelector('form')
    if (!form) throw new Error('KeySheetForm did not render its <form>')
    fireEvent.submit(form)

    await waitFor(() => {
      expect(mockCreateKey).toHaveBeenCalledTimes(1)
    })
    expect(mockCreateKey).toHaveBeenCalledWith(
      expect.objectContaining({
        expiresAt: new Date('2030-01-02T03:04').toISOString(),
      })
    )
    // Seconds + explicit offset = parseable by both Go parsers.
    const sent = (mockCreateKey.mock.calls[0][0] as { expiresAt: string })
      .expiresAt
    expect(sent).toMatch(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z$/)
  })

  it('persists exact, glob, and regex rules selected from inventory or entered manually', async () => {
    renderKeySheetForm({
      editingKey: null,
      candidateModels: ['gpt-5.5', 'gpt-5-mini', 'claude-sonnet-4.5'],
    })

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'Pattern key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-pattern-key' },
    })

    // #1300: the field id now names the group, not this sub-control. The
    // add-rule input carries its own aria-label ("Model rule").
    const modelRuleInput = screen.getByLabelText('Model rule')
    fireEvent.change(modelRuleInput, { target: { value: 'gpt-5.5' } })
    fireEvent.click(screen.getByRole('option', { name: '+ gpt-5.5' }))

    fireEvent.change(modelRuleInput, { target: { value: 'claude-*' } })
    fireEvent.click(screen.getByRole('button', { name: 'Add' }))

    fireEvent.change(modelRuleInput, { target: { value: 're:^deepseek-' } })
    fireEvent.keyDown(modelRuleInput, { key: 'Enter', code: 'Enter' })

    expect(screen.getByText('gpt-5.5')).toBeInTheDocument()
    expect(screen.getByText('claude-*')).toBeInTheDocument()
    expect(screen.getByText('re:^deepseek-')).toBeInTheDocument()
    expect(screen.getByTestId('model-policy-form-summary')).toHaveTextContent(
      '3 rules'
    )

    const form = document.querySelector('form')
    if (!form) throw new Error('KeySheetForm did not render its <form>')
    fireEvent.submit(form)

    await waitFor(() => {
      expect(mockCreateKey).toHaveBeenCalledTimes(1)
    })
    expect(mockCreateKey).toHaveBeenCalledWith(
      expect.objectContaining({
        supportedModels: ['gpt-5.5', 'claude-*', 're:^deepseek-'],
      })
    )
  })

  it('requires an explicit wildcard rule to authorize all models', async () => {
    renderKeySheetForm({ editingKey: null })

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'All models key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-all-models' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Allow all' }))

    expect(screen.getByTestId('model-policy-form-summary')).toHaveTextContent(
      'All models'
    )
    expect(screen.getByText('*')).toBeInTheDocument()

    const form = document.querySelector('form')
    if (!form) throw new Error('KeySheetForm did not render its <form>')
    fireEvent.submit(form)

    await waitFor(() => {
      expect(mockCreateKey).toHaveBeenCalledTimes(1)
    })
    expect(mockCreateKey).toHaveBeenCalledWith(
      expect.objectContaining({ supportedModels: ['*'] })
    )
  })

  it('reports the created key to onCreated so KeysSection can auto-open Connect', async () => {
    // The real backend envelope: POST /api/downstream-keys re-reads the
    // inserted row and answers { success, item }.
    mockCreateKey.mockResolvedValue({
      success: true,
      item: { id: 7, name: 'New key', keyMasked: 'sk-…5678' },
    })

    const { onDone, onCreated } = renderKeySheetForm({ editingKey: null })

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'New key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-12345678' },
    })

    const form = document.querySelector('form')
    if (!form) {
      throw new Error('KeySheetForm did not render its <form>')
    }
    fireEvent.submit(form)

    await waitFor(() => {
      expect(onCreated).toHaveBeenCalledWith({
        id: 7,
        name: 'New key',
        keyMasked: 'sk-…5678',
      })
    })
    // The sheet still closes exactly once — Connect opens as the sheet
    // dismisses, not instead of it.
    await waitFor(() => {
      expect(onDone).toHaveBeenCalledTimes(1)
    })
  })

  it('skips onCreated (keeps toast-only feedback) when the response lacks the created row', async () => {
    // Legacy/empty envelope: nothing to build a dialog target from, and
    // nothing may be fabricated.
    mockCreateKey.mockResolvedValue({ success: true })

    const { onDone, onCreated } = renderKeySheetForm({ editingKey: null })

    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'New key' },
    })
    fireEvent.change(screen.getByLabelText('Key'), {
      target: { value: 'sk-12345678' },
    })

    const form = document.querySelector('form')
    if (!form) {
      throw new Error('KeySheetForm did not render its <form>')
    }
    fireEvent.submit(form)

    await waitFor(() => {
      expect(onDone).toHaveBeenCalledTimes(1)
    })
    expect(mockToastSuccess).toHaveBeenCalledTimes(1)
    expect(onCreated).not.toHaveBeenCalled()
  })

  it('applies a non-sensitive client policy preset without touching the secret key and clears empty-model warnings', async () => {
    renderKeySheetForm({ editingKey: null })

    expect(
      screen.getByTestId('key-policy-intersection-warnings')
    ).toHaveTextContent(
      'Model access list is empty (all models denied unless route grants exist).'
    )

    fireEvent.click(screen.getByRole('button', { name: 'Policy presets' }))
    fireEvent.click(
      await screen.findByRole('menuitem', { name: 'Restricted sandbox' })
    )

    expect(screen.getByLabelText('Key')).toHaveValue('')
    expect(screen.getByLabelText('Max requests')).toHaveValue(100)
    expect(screen.getByLabelText('Max cost')).toHaveValue(1)
    expect(screen.getByText('gpt-4o-mini')).toBeInTheDocument()
    expect(
      screen.queryByTestId('key-policy-intersection-warnings')
    ).not.toBeInTheDocument()
  })
})

describe('KeySheetForm — dirty reporting', () => {
  it('reports dirty state changes through onDirtyChange', () => {
    const onDirtyChange = vi.fn()
    renderKeySheetForm({ editingKey: null, onDirtyChange })

    // Initial mount reports a clean form.
    expect(onDirtyChange).toHaveBeenLastCalledWith(false)

    // Editing a field flips the report to dirty.
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'My new key' },
    })
    expect(onDirtyChange).toHaveBeenLastCalledWith(true)
  })
})

// KeyUsageCell locks the 24h usage line rendering: when the backend returns
// usage24h the requests/tokens and formatted USD costs surface; when the field is
// absent (older server or failed aggregate) the line degrades to zeros
// instead of rendering "undefined".
describe('KeyUsageCell — 24h usage line', () => {
  const baseItem = {
    id: 1,
    name: 'usage key',
    enabled: true,
    usedRequests: 10,
    maxRequests: 100,
    usedCost: 2,
    maxCost: 50,
  } as const

  it('renders the 24h request/token/cost summary with adaptive precision and full 6-decimal tooltip', () => {
    render(
      <KeyUsageCell
        item={{
          ...baseItem,
          usage24h: { requests: 7, tokens: 1234, cost: 0.42 },
        }}
      />
    )

    const line24h = screen.getByText('24h: 7 req · 1234 tok · $0.42')
    expect(line24h).toBeInTheDocument()
    expect(line24h).toHaveAttribute('title', '$0.420000')
  })

  it('formats fractional costs with adaptive precision (4 digits sub-cent, 2 digits >= $0.01) and 6-decimal tooltips', () => {
    render(
      <KeyUsageCell
        item={{
          ...baseItem,
          usedCost: 0.004216000000000005,
          maxCost: 0.30000000000000004,
          usage24h: { requests: 1, tokens: 42, cost: 0.004216000000000005 },
        }}
      />
    )

    const costLine = screen.getByText('Cost: $0.0042 / $0.30')
    expect(costLine).toBeInTheDocument()
    expect(costLine).toHaveAttribute('title', '$0.004216 / $0.300000')
    const line24h = screen.getByText('24h: 1 req · 42 tok · $0.0042')
    expect(line24h).toBeInTheDocument()
    expect(line24h).toHaveAttribute('title', '$0.004216')
  })

  it('renders costs for the Chinese interface language code', async () => {
    const previousLanguage = i18n.language
    try {
      await i18n.changeLanguage('zhCN')
      render(
        <KeyUsageCell
          item={{
            ...baseItem,
            usedCost: 0.044216000000000005,
            maxCost: 0.30000000000000004,
          }}
        />
      )
      const costLine = screen.getByText('成本：$0.04 / $0.30')
      expect(costLine).toBeInTheDocument()
      expect(costLine).toHaveAttribute('title', '$0.044216 / $0.300000')
    } finally {
      cleanup()
      await i18n.changeLanguage(previousLanguage)
    }
  })

  it('keeps a zero cost limit distinct from an unlimited limit', () => {
    const { rerender } = render(
      <KeyUsageCell item={{ ...baseItem, maxCost: 0 }} />
    )
    expect(screen.getByText('Cost: $2.00 / $0')).toBeInTheDocument()

    rerender(<KeyUsageCell item={{ ...baseItem, maxCost: null }} />)
    expect(screen.getByText('Cost: $2.00 / unlimited')).toBeInTheDocument()
  })

  it('falls back to zeros when usage24h is absent', () => {
    render(<KeyUsageCell item={baseItem} />)

    expect(screen.getByText('24h: 0 req · 0 tok · $0')).toBeInTheDocument()
  })
})

describe('KeyModelPolicyCell — fail-closed summaries', () => {
  it('does not describe an empty policy as all models', () => {
    render(<KeyModelPolicyCell supportedModels={[]} />)

    expect(screen.getByText('No models authorized')).toBeInTheDocument()
    expect(screen.queryByText('All models')).toBeNull()
  })

  it('distinguishes an explicit wildcard from a finite rule set', () => {
    render(
      <div>
        <KeyModelPolicyCell supportedModels={['*']} />
        <KeyModelPolicyCell supportedModels={['gpt-5.5', 'claude-*']} />
        <KeyModelPolicyCell supportedModels={[]} allowedRouteIds={[12, 13]} />
      </div>
    )

    expect(screen.getByText('All models')).toBeInTheDocument()
    expect(screen.getByText('2 rules')).toBeInTheDocument()
    expect(screen.getByText('2 route grants')).toBeInTheDocument()
  })
})

describe('ModelPolicyEditor accessible name (#1300)', () => {
  it('names the group via its label and gives the add-rule input its own name', () => {
    renderKeySheetForm({ editingKey: null })

    // The field is a group named "Model access". Before #1300 the FormControl id
    // was spread onto the inner add-rule <Input>, so the field-level name landed
    // on a sub-control and the group itself had none.
    const group = screen.getByRole('group', { name: 'Model access' })
    expect(group).toHaveAttribute('aria-invalid', 'false')

    // The add-rule input is a sub-control with its OWN accessible name and must
    // not carry the field-level id (that id belongs to the group).
    const input = screen.getByLabelText('Model rule')
    expect(group).toContainElement(input)
    const groupId = group.getAttribute('id')
    expect(groupId).toBeTruthy()
    expect(input).not.toHaveAttribute('id', groupId ?? '')
  })
})

async function chooseAccessOption(label: string, option: string) {
  fireEvent.mouseDown(screen.getByRole('combobox', { name: label }))
  const item = await screen.findByRole('option', { name: option })
  fireEvent.pointerDown(item)
  fireEvent.click(item)
  await waitFor(() =>
    expect(screen.getByRole('combobox', { name: label })).toHaveTextContent(
      option
    )
  )
}
function addAccessMapping() {
  const button = screen.getByText('Add entry').closest('button')
  if (!button) throw new Error('Missing mapping add button')
  fireEvent.click(button)
}
function submitKeyForm() {
  const form = document.querySelector('form')
  if (!form) throw new Error('Missing key form')
  fireEvent.submit(form)
}

describe('KeySheetForm — structured access policy', () => {
  it('preserves imported blocks, history and missing channel references on ordinary save', async () => {
    const policy = {
      allowedUpstreamChannelIds: [7, 99],
      modelIds: ['gpt-6'],
      modelMappings: [
        { from: 'client-.*', to: 'gpt-6' },
        { from: '*', to: 'fallback-model' },
      ],
      blockReason: 'source_key_missing_write_requests',
      quota: {
        requests: 10,
        totalTokens: 1000,
        cost: 0,
        period: {
          type: 'calendar_duration',
          calendarDuration: { unit: 'day' },
        },
        timezone: 'Asia/Hong_Kong',
        historyMissingBefore: 1791504000000,
      },
    }
    renderKeySheetForm({
      editingKey: { ...knownKey, accessPolicy: JSON.stringify(policy) },
    })
    expect(
      await screen.findByRole('checkbox', { name: 'Production direct' })
    ).toBeChecked()
    expect(
      screen.getByRole('checkbox', { name: 'Saved unavailable channel #99' })
    ).toBeChecked()
    expect(
      screen.getByText(
        'The source key does not have permission to send model requests.'
      )
    ).toBeVisible()
    expect(screen.getByText('Quota history needs reconciliation')).toBeVisible()
    expect(
      screen.getByRole('switch', { name: 'Enable period quota' })
    ).toHaveAttribute('aria-disabled', 'true')
    expect(
      screen.queryByRole('button', { name: 'Edit JSON' })
    ).not.toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'Renamed only' },
    })
    submitKeyForm()
    await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(1))
    expect(mockUpdateKey.mock.calls[0][1].accessPolicy).toEqual(policy)
    expect(mockUpdateKey.mock.calls[0][1]).not.toHaveProperty(
      'accessPolicyText'
    )
  })

  it('edits channels by name, exact models, ordered mappings and rolling quota as a single payload', async () => {
    renderKeySheetForm({ editingKey: knownKey, candidateModels: ['gpt-6'] })
    await chooseAccessOption(
      'Upstream channel scope',
      'Only selected direct channels'
    )
    expect(
      screen.getByText(
        'No channels selected: all upstream channels are denied.'
      )
    ).toBeVisible()
    fireEvent.click(
      await screen.findByRole('checkbox', { name: 'Production direct' })
    )
    fireEvent.change(screen.getByLabelText('Allowed exact models'), {
      target: { value: 'gpt-6' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Add exact model' }))
    addAccessMapping()
    fireEvent.change(screen.getByLabelText('Requested model or pattern'), {
      target: { value: 'client-.*' },
    })
    fireEvent.change(screen.getByLabelText('Target model'), {
      target: { value: 'gpt-6' },
    })
    addAccessMapping()
    fireEvent.change(
      screen.getAllByLabelText('Requested model or pattern')[1],
      { target: { value: 'priority-model' } }
    )
    fireEvent.change(screen.getAllByLabelText('Target model')[1], {
      target: { value: 'gpt-6' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Move mapping 2 up' }))
    fireEvent.click(screen.getByRole('switch', { name: 'Enable period quota' }))
    fireEvent.change(screen.getByLabelText('Request count'), {
      target: { value: '20' },
    })
    fireEvent.change(screen.getByLabelText('Total tokens'), {
      target: { value: '1000' },
    })
    fireEvent.change(screen.getByLabelText('Estimated cost limit'), {
      target: { value: '0' },
    })
    await chooseAccessOption('Accounting period', 'Rolling window')
    fireEvent.change(screen.getByLabelText('Look-back duration'), {
      target: { value: '5' },
    })
    await chooseAccessOption('Duration unit', 'Minutes')
    fireEvent.change(screen.getByLabelText('Period timezone (optional)'), {
      target: { value: 'Asia/Hong_Kong' },
    })
    submitKeyForm()
    await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(1))
    expect(mockUpdateKey.mock.calls[0][1].accessPolicy).toEqual({
      allowedUpstreamChannelIds: [7],
      modelIds: ['gpt-6'],
      modelMappings: [
        { from: 'priority-model', to: 'gpt-6' },
        { from: 'client-.*', to: 'gpt-6' },
      ],
      quota: {
        requests: 20,
        totalTokens: 1000,
        cost: 0,
        timezone: 'Asia/Hong_Kong',
        period: {
          type: 'past_duration',
          pastDuration: { value: 5, unit: 'minute' },
        },
      },
    })
  })

  it('selects an inventory model with the shared searchable picker', async () => {
    renderKeySheetForm({ editingKey: knownKey })
    await waitFor(() =>
      expect(
        screen.getByRole('combobox', { name: 'Choose an existing model' })
      ).toBeVisible()
    )
    fireEvent.click(
      screen.getByRole('combobox', { name: 'Choose an existing model' })
    )
    const search = await screen.findByRole('combobox', {
      name: 'Search models or providers…',
    })
    fireEvent.change(search, { target: { value: 'gpt-6' } })
    await waitFor(() => expect(screen.getAllByRole('option')).toHaveLength(1))
    fireEvent.keyDown(search, { key: 'Enter' })
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Remove model gpt-6' })
      ).toBeVisible()
    )
    submitKeyForm()
    await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(1))
    expect(mockUpdateKey.mock.calls[0][1].accessPolicy.modelIds).toEqual([
      'gpt-6',
    ])
  })

  it('keeps an empty selected channel list denied and only clears it after an explicit scope change', async () => {
    renderKeySheetForm({
      editingKey: {
        ...knownKey,
        accessPolicy: { allowedUpstreamChannelIds: [] },
      },
    })
    expect(
      screen.getByText(
        'No channels selected: all upstream channels are denied.'
      )
    ).toBeVisible()
    submitKeyForm()
    await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(1))
    expect(
      mockUpdateKey.mock.calls[0][1].accessPolicy.allowedUpstreamChannelIds
    ).toEqual([])
    await chooseAccessOption(
      'Upstream channel scope',
      'No additional channel restriction'
    )
    submitKeyForm()
    await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(2))
    expect(
      mockUpdateKey.mock.calls[1][1].accessPolicy.allowedUpstreamChannelIds
    ).toBeUndefined()
  })

  it('does not erase an unreadable imported policy while renaming a key', async () => {
    renderKeySheetForm({ editingKey: { ...knownKey, accessPolicy: '{broken' } })
    expect(screen.getByText(/The saved policy cannot be read/)).toBeVisible()
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'Rename safely' },
    })
    submitKeyForm()
    await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(1))
    expect(JSON.stringify(mockUpdateKey.mock.calls[0][1])).not.toContain(
      '"accessPolicy"'
    )
  })

  it('rejects empty enabled quota and invalid timezone without sending an update', async () => {
    renderKeySheetForm({ editingKey: knownKey })
    fireEvent.click(screen.getByRole('switch', { name: 'Enable period quota' }))
    submitKeyForm()
    await waitFor(() =>
      expect(screen.getByText(/Check the access policy:/)).toBeVisible()
    )
    expect(mockUpdateKey).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText('Request count'), {
      target: { value: '1' },
    })
    fireEvent.change(screen.getByLabelText('Period timezone (optional)'), {
      target: { value: 'not/a-timezone' },
    })
    submitKeyForm()
    await waitFor(() =>
      expect(screen.getByText(/Check the access policy:/)).toBeVisible()
    )
    expect(mockUpdateKey).not.toHaveBeenCalled()
  })
  it.each([
    ['All time', { type: 'all_time' }],
    [
      'Calendar day',
      { type: 'calendar_duration', calendarDuration: { unit: 'day' } },
    ],
    [
      'Calendar month',
      { type: 'calendar_duration', calendarDuration: { unit: 'month' } },
    ],
  ])(
    'switches to %s without dropping imported history or limits',
    async (label, period) => {
      const historyMissingBefore = 1791504000000
      renderKeySheetForm({
        editingKey: {
          ...knownKey,
          accessPolicy: {
            quota: {
              requests: 5,
              totalTokens: 600,
              cost: 1.2,
              historyMissingBefore,
              timezone: 'America/New_York',
              period: {
                type: 'past_duration',
                pastDuration: { value: 2, unit: 'hour' },
              },
            },
          },
        },
      })
      await chooseAccessOption('Accounting period', label as string)
      submitKeyForm()
      await waitFor(() => expect(mockUpdateKey).toHaveBeenCalledTimes(1))
      expect(mockUpdateKey.mock.calls[0][1].accessPolicy.quota).toEqual({
        requests: 5,
        totalTokens: 600,
        cost: 1.2,
        historyMissingBefore,
        timezone: 'America/New_York',
        period,
      })
    }
  )
})
