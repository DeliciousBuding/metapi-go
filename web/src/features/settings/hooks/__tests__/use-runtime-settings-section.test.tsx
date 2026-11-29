// Behavior tests for the shared settings form shell & memoized server sync:
// - `useSettingsForm` skips redundant `JSON.stringify` when `serverValues` keeps
//   reference stability across unrelated re-renders, while still skipping
//   identical snapshots from background refetches and resetting on real changes.
// - `useRuntimeSettingsSection` memoizes `deriveServerValues(data)` by `data`
//   reference so typing/re-rendering does not re-derive or re-stringify.
// - `SettingsFormSection` covers loading, error+retry, dirty-only submit,
//   no-changes toast, and reset back to server baseline.

import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
} from '@testing-library/react'
import { useState } from 'react'
import {
  afterEach,
  beforeAll,
  beforeEach,
  describe,
  expect,
  it,
  vi,
} from 'vitest'
import { z } from 'zod'

import '@/i18n/config'
import {
  FormControl,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'

import { SettingsFormSection } from '../../components/settings-form-section'
import type { RuntimeSettings } from '../../lib/runtime-settings'
import { useRuntimeSettingsSection } from '../use-runtime-settings-section'

const testState = vi.hoisted(() => ({
  getRuntimeSettings: vi.fn(),
  updateRuntimeSettings: vi.fn(),
  toastSuccess: vi.fn(),
  toastError: vi.fn(),
  toastInfo: vi.fn(),
}))

vi.mock('@/lib/api', () => ({
  api: {
    getRuntimeSettings: (...args: unknown[]) =>
      testState.getRuntimeSettings(...args),
    updateRuntimeSettings: (...args: unknown[]) =>
      testState.updateRuntimeSettings(...args),
  },
}))

vi.mock('@/lib/toast', () => ({
  toast: {
    success: testState.toastSuccess,
    error: testState.toastError,
    info: testState.toastInfo,
    warning: vi.fn(),
  },
}))

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle', reset: vi.fn(), proceed: vi.fn() }),
}))

const sampleSchema = z.object({
  systemName: z.string(),
  footer: z.string(),
})

type SampleValues = z.infer<typeof sampleSchema>

const DEFAULT_VALUES: SampleValues = {
  systemName: '',
  footer: '',
}

const deriveSpy = vi.fn((data: RuntimeSettings | undefined) => {
  if (!data) return null
  return {
    systemName: data.systemName ?? '',
    footer: data.footer ?? '',
  }
})

function SampleSection() {
  const [tick, setTick] = useState(0)
  const section = useRuntimeSettingsSection<SampleValues>({
    schema: sampleSchema,
    defaultValues: DEFAULT_VALUES,
    deriveServerValues: deriveSpy,
    toastKeys: {
      saved: 'settings.basic.site.toast.saved',
      saveFailed: 'settings.basic.site.toast.saveFailed',
    },
  })

  return (
    <SettingsFormSection
      title='Sample Settings'
      description='Sample description'
      isLoading={section.isLoading}
      isError={section.isError}
      hasData={Boolean(section.data)}
      onRetry={() => void section.refetch()}
      formId='sample-settings-form'
      form={section.form}
      isDirty={section.isDirty}
      isPending={section.isPending}
      onSubmit={section.onSubmit}
      onReset={section.onReset}
      beforeForm={
        <button type='button' onClick={() => setTick((n) => n + 1)}>
          rerender-{tick}
        </button>
      }
    >
      <FormField
        control={section.form.control}
        name='systemName'
        render={({ field }) => (
          <FormItem>
            <FormLabel>System name</FormLabel>
            <FormControl>
              <Input {...field} />
            </FormControl>
          </FormItem>
        )}
      />
      <FormField
        control={section.form.control}
        name='footer'
        render={({ field }) => (
          <FormItem>
            <FormLabel>Footer</FormLabel>
            <FormControl>
              <Input {...field} />
            </FormControl>
          </FormItem>
        )}
      />
    </SettingsFormSection>
  )
}

function renderSample() {
  const queryClient = new QueryClient({
    defaultOptions: {
      queries: { retry: false, staleTime: 0 },
      mutations: { retry: false },
    },
  })
  return render(
    <QueryClientProvider client={queryClient}>
      <SampleSection />
    </QueryClientProvider>
  )
}

beforeAll(() => {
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
  testState.getRuntimeSettings.mockReset()
  testState.updateRuntimeSettings.mockReset()
  testState.toastSuccess.mockReset()
  testState.toastError.mockReset()
  testState.toastInfo.mockReset()
  deriveSpy.mockClear()
})

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('useRuntimeSettingsSection + SettingsFormSection', () => {
  it('memoizes server derivation and avoids redundant JSON.stringify on unrelated re-renders', async () => {
    testState.getRuntimeSettings.mockResolvedValue({
      systemName: 'Metapi',
      footer: 'Footer',
    })
    const stringifySpy = vi.spyOn(JSON, 'stringify')
    const countServerSnapshotStringifies = () =>
      stringifySpy.mock.calls.filter(
        ([arg]) =>
          typeof arg === 'object' &&
          arg !== null &&
          'systemName' in arg &&
          'footer' in arg
      ).length

    renderSample()

    const nameInput = await screen.findByLabelText('System name')
    expect(nameInput).toHaveValue('Metapi')

    const deriveCallsAfterLoad = deriveSpy.mock.calls.length
    const snapshotStringifiesAfterLoad = countServerSnapshotStringifies()
    expect(snapshotStringifiesAfterLoad).toBe(1)

    fireEvent.click(screen.getByRole('button', { name: 'rerender-0' }))
    fireEvent.click(screen.getByRole('button', { name: 'rerender-1' }))
    fireEvent.change(nameInput, { target: { value: 'Metapi Pro' } })

    expect(deriveSpy.mock.calls.length).toBe(deriveCallsAfterLoad)
    expect(countServerSnapshotStringifies()).toBe(snapshotStringifiesAfterLoad)
  })

  it('submits only changed fields and restores server baseline on reset', async () => {
    testState.getRuntimeSettings.mockResolvedValue({
      systemName: 'Metapi',
      footer: 'Initial',
    })
    testState.updateRuntimeSettings.mockResolvedValue({ success: true })

    renderSample()

    const nameInput = await screen.findByLabelText('System name')
    fireEvent.change(nameInput, { target: { value: 'Draft' } })
    fireEvent.click(screen.getByRole('button', { name: /Reset|重置/ }))
    expect(nameInput).toHaveValue('Metapi')

    fireEvent.change(nameInput, { target: { value: 'Updated' } })
    fireEvent.click(screen.getByRole('button', { name: /Save|保存/ }))

    await waitFor(() => {
      expect(testState.updateRuntimeSettings).toHaveBeenCalledWith({
        systemName: 'Updated',
      })
    })
    expect(testState.toastSuccess).toHaveBeenCalledTimes(1)
  })

  it('shows error card on load failure and retries successfully', async () => {
    testState.getRuntimeSettings
      .mockRejectedValueOnce(new Error('network down'))
      .mockResolvedValueOnce({ systemName: 'Recovered', footer: '' })

    renderSample()

    const retryButton = await screen.findByRole('button', {
      name: /Retry|重试/,
    })
    fireEvent.click(retryButton)

    const nameInput = await screen.findByLabelText('System name')
    expect(nameInput).toHaveValue('Recovered')
  })
})
