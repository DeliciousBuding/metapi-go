import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import '@testing-library/jest-dom/vitest'
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import { api } from '@/lib/api'
import '@/i18n/config'

import type { RouteDecision } from '../../types'
import { RouteWorkspace } from '../route-workspace'
import {
  readTokenRoutesSearch,
  buildTokenRoutesHref,
} from '../use-token-routes-url-state'
import { render } from './diagnostic-render'

vi.mock('@/lib/api', () => ({
  api: {
    getDownstreamApiKeys: vi.fn(),
    getRouteDecision: vi.fn(),
    getGatewayRequests: vi.fn(async () => ({ items: [] })),
    getRouteDecisionKeyContext: vi.fn(),
    getModelsMarketplace: vi.fn(),
  },
}))

const getKeys = vi.mocked(api.getDownstreamApiKeys)
const getDecision = vi.mocked(api.getRouteDecision)
const getKeyDecision = vi.mocked(api.getRouteDecisionKeyContext)
const getModelsMarketplace = vi.mocked(api.getModelsMarketplace)

const route: RouteDecision = {
  mode: 'adminPreview',
  requestedModel: 'gpt-4o',
  actualModel: 'gpt-4o',
  matched: true,
  routeId: 12,
  modelPattern: 'gpt-4o',
  checkedAt: '2026-10-15T10:00:00Z',
  requiredUpstreamProtocol: 2,
  allowUpstreamProtocolConversion: true,
  routingStrategy: 'weighted',
  candidates: [
    {
      channelId: 42,
      accountId: 7,
      username: 'primary',
      label: 'Primary account',
      candidateRef: { kind: 'account', id: 42, accountId: 7, siteId: 3 },
      actualModel: 'gpt-4o',
      eligibility: 'eligible',
      blockers: [],
      probability: 0,
      probabilityEvaluated: false,
    },
  ],
}

const keyContextResult = {
  success: true,
  keyContext: {
    keyId: 7,
    name: 'prod',
    admission: {
      verdict: 'deny' as const,
      blockers: [
        {
          dimension: 'policy' as const,
          code: 'access_policy',
          message: 'The source key is blocked.',
        },
      ],
      notes: [],
      ip: { checked: false, allowed: false },
    },
  },
  decision: route,
}

function renderWorkspace(
  overrides: {
    model?: string
    keyId?: string
    onOpenRoute?: (id: number) => void
    onOpenKeyLogs?: (id: number) => void
    onOpenKeyEdit?: (id: number, locateField: string | null) => void
  } = {}
) {
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false, staleTime: 0 } },
  })
  return render(
    <QueryClientProvider client={client}>
      <RouteWorkspace
        filters={{
          workspaceModel: overrides.model ?? 'gpt-4o',
          workspaceEndpoint: '/v1/chat/completions',
          workspaceKeyId: overrides.keyId ?? '',
          workspaceClientIp: '',
        }}
        onFiltersChange={vi.fn()}
        onOpenRoute={overrides.onOpenRoute ?? vi.fn()}
        onOpenKeyLogs={overrides.onOpenKeyLogs ?? vi.fn()}
        onOpenKeyEdit={overrides.onOpenKeyEdit ?? vi.fn()}
      />
    </QueryClientProvider>
  )
}

beforeEach(() => {
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  Element.prototype.scrollIntoView = vi.fn()
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  })
  getKeys.mockReset().mockResolvedValue({
    items: [{ id: 7, name: 'prod', enabled: true }],
  } as never)
  getModelsMarketplace
    .mockReset()
    .mockResolvedValue({ models: [{ name: 'gpt-4o' }] } as never)
  vi.mocked(api.getGatewayRequests).mockClear()
  getDecision.mockReset()
  getKeyDecision.mockReset()
})

afterEach(() => cleanup())

describe('RouteWorkspace', () => {
  it('does not echo malformed key values or fall back to admin on a shared URL', async () => {
    const search =
      '?workspaceModel=gpt-4o&workspaceKeyId=synthetic-invalid&workspaceClientIp=192.0.2.9'
    const { filters } = readTokenRoutesSearch(search)
    renderWorkspace({ keyId: filters.workspaceKeyId })
    expect(await screen.findByRole('alert')).toHaveTextContent('Invalid key ID')
    expect(
      screen.getByRole('button', { name: 'Check call path' })
    ).toBeDisabled()
    expect(document.body).not.toHaveTextContent('synthetic-invalid')
    const href = buildTokenRoutesHref({ q: 'routes' }, search)
    expect(href).not.toContain('synthetic-invalid')
    expect(href).not.toContain('192.0.2.9')
    expect(
      readTokenRoutesSearch(href.split('?')[1]).filters.workspaceKeyId
    ).toBe(filters.workspaceKeyId)
    expect(getDecision).not.toHaveBeenCalled()
    expect(getKeyDecision).not.toHaveBeenCalled()
    expect(api.getGatewayRequests).not.toHaveBeenCalled()
  })
  it('distinguishes general admission from finding a route allowed for this key', async () => {
    getKeyDecision.mockResolvedValue({
      ...keyContextResult,
      decision: { requestedModel: 'gpt-4o', matched: false, candidates: [] },
      keyContext: {
        ...keyContextResult.keyContext,
        admission: {
          ...keyContextResult.keyContext.admission,
          verdict: 'allow',
          blockers: [],
        },
      },
    })
    renderWorkspace({ keyId: '7' })
    expect(await screen.findByText(/No match under this key/)).toBeVisible()
    expect(
      screen.queryByRole('button', { name: 'Open route' })
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('link', { name: 'Channel diagnostics' })
    ).not.toBeInTheDocument()
    expect(getDecision).not.toHaveBeenCalled()
  })
  it('runs the administrator preview when no downstream key is selected', async () => {
    getDecision.mockResolvedValue({ success: true, decision: route } as never)

    renderWorkspace()

    expect(
      screen.getByRole('combobox', { name: 'Client endpoint' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('combobox', { name: 'Downstream key' })
    ).toBeInTheDocument()
    expect(await screen.findByText('Primary account')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'View details: gpt-4o' })
    ).toHaveAttribute('href', '/models?model=gpt-4o')
    expect(getDecision).toHaveBeenCalledWith({
      model: 'gpt-4o',
      endpoint: '/v1/chat/completions',
    })
    expect(
      screen.getByText(/administrator route preview only/i)
    ).toBeInTheDocument()
    expect(
      screen.queryByText(/read-only admission and candidate evaluation/i)
    ).not.toBeInTheDocument()
  })

  it('evaluates key admission and route candidates in one workspace', async () => {
    getKeyDecision.mockResolvedValue(keyContextResult as never)

    renderWorkspace({ keyId: '7' })

    expect(await screen.findByText('Currently blocked')).toBeInTheDocument()
    expect(screen.getByText(/The source key is blocked/i)).toBeInTheDocument()
    expect(screen.getByText('Primary account')).toBeInTheDocument()
    expect(getKeyDecision).toHaveBeenCalledWith({
      keyId: 7,
      model: 'gpt-4o',
      endpoint: '/v1/chat/completions',
      clientIp: undefined,
    })
    expect(getDecision).not.toHaveBeenCalled()
    expect(screen.getByText(/Resolve the admission blockers/)).toBeVisible()
    expect(
      screen.queryByRole('link', { name: 'Verify in client' })
    ).not.toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Account #7' })).toHaveAttribute(
      'href',
      '/accounts?accountId=7'
    )
    expect(screen.getByRole('link', { name: 'Channel #42' })).toHaveAttribute(
      'href',
      '/channels?channelId=42'
    )
    expect(
      screen.getByRole('link', { name: 'Channel diagnostics' })
    ).toHaveAttribute(
      'href',
      '/model-tester?model=gpt-4o&targetFormat=openai&channelId=42'
    )
    expect(
      screen.getByRole('link', { name: 'Search usage logs' })
    ).toHaveAttribute('href', '/proxy-logs?q=gpt-4o&downstreamKeyId=7')
    fireEvent.change(
      screen.getByRole('textbox', { name: 'Client IP (optional)' }),
      { target: { value: '192.0.2.3' } }
    )
    expect(screen.queryByText('Currently blocked')).not.toBeInTheDocument()
    expect(screen.queryByText('Primary account')).not.toBeInTheDocument()
    expect(screen.getByText(/Inputs changed/)).toBeVisible()
    expect(getKeyDecision).toHaveBeenCalledOnce()
  })

  it('retains the public model for logs and verification when key policy remaps it', async () => {
    getKeyDecision.mockResolvedValue({
      ...keyContextResult,
      keyContext: {
        ...keyContextResult.keyContext,
        admission: {
          ...keyContextResult.keyContext.admission,
          verdict: 'allow',
          blockers: [],
          notes: ['ipRulesExistButUnchecked'],
        },
      },
    })
    renderWorkspace({ model: 'public/model + A', keyId: '7' })
    expect(await screen.findByText(/Key policy maps public/)).toBeVisible()
    expect(screen.getByText(/This key has IP rules/)).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Channel diagnostics' })
    ).toHaveAttribute(
      'href',
      '/model-tester?model=gpt-4o&targetFormat=openai&channelId=42&publicModel=public%2Fmodel+%2B+A'
    )
    for (const [name, path] of [
      [
        'Verify in client',
        '/downstream-keys?verify=7&model=public%2Fmodel+%2B+A',
      ],
      [
        'Search usage logs',
        '/proxy-logs?q=public%2Fmodel+%2B+A&downstreamKeyId=7',
      ],
    ]) {
      expect(screen.getByRole('link', { name })).toHaveAttribute('href', path)
    }
    expect(getDecision).not.toHaveBeenCalled()
  })

  it('never downgrades a failed or inconsistent key check to admin preview', async () => {
    getKeys.mockRejectedValue(new Error('forbidden'))
    getKeyDecision.mockResolvedValue(keyContextResult)
    renderWorkspace({ keyId: '8' })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Call-path check failed'
    )
    expect(
      await screen.findByText(/Unable to load downstream keys/)
    ).toBeVisible()
    expect(screen.queryByText('Currently blocked')).not.toBeInTheDocument()
    expect(screen.queryByText('Primary account')).not.toBeInTheDocument()
    expect(getDecision).not.toHaveBeenCalled()
    expect(api.getGatewayRequests).not.toHaveBeenCalled()
  })

  it('keeps the route and key log drilldowns in the same workspace', async () => {
    getKeyDecision.mockResolvedValue(keyContextResult as never)
    const onOpenRoute = vi.fn()
    const onOpenKeyLogs = vi.fn()

    renderWorkspace({ keyId: '7', onOpenRoute, onOpenKeyLogs })

    fireEvent.click(await screen.findByRole('button', { name: /Open route/i }))
    fireEvent.click(screen.getByRole('button', { name: /View key logs/i }))

    expect(onOpenRoute).toHaveBeenCalledWith(12)
    expect(onOpenKeyLogs).toHaveBeenCalledWith(7)
  })

  it('links a denied key to the matching editable admission dimension', async () => {
    getKeyDecision.mockResolvedValue(keyContextResult as never)
    const onOpenKeyEdit = vi.fn()

    renderWorkspace({ keyId: '7', onOpenKeyEdit })

    fireEvent.click(await screen.findByRole('button', { name: /Edit key/i }))

    expect(onOpenKeyEdit).toHaveBeenCalledWith(7, 'accessPolicy')
  })

  it('rechecks unchanged administrator input, hides a failed cached result and permits retry', async () => {
    getDecision
      .mockResolvedValueOnce({ success: true, decision: route } as never)
      .mockRejectedValueOnce(new Error('offline'))
      .mockResolvedValueOnce({ success: true, decision: route } as never)
    renderWorkspace()
    await screen.findByText('Primary account')
    const check = screen.getByRole('button', { name: 'Check call path' })
    fireEvent.click(check)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Call-path check failed'
    )
    expect(getDecision).toHaveBeenCalledTimes(2)
    expect(screen.queryByText('Primary account')).not.toBeInTheDocument()
    fireEvent.click(check)
    expect(await screen.findByText('Primary account')).toBeInTheDocument()
    expect(getDecision).toHaveBeenCalledTimes(3)
  })

  it('rechecks only the selected key context and removes failed admission as well as candidates', async () => {
    getKeyDecision
      .mockResolvedValueOnce(keyContextResult as never)
      .mockRejectedValueOnce(new Error('offline'))
    renderWorkspace({ keyId: '7' })
    await screen.findByText('Currently blocked')
    fireEvent.click(screen.getByRole('button', { name: 'Check call path' }))
    await screen.findByRole('alert')
    expect(screen.queryByText('Currently blocked')).not.toBeInTheDocument()
    expect(screen.queryByText('Primary account')).not.toBeInTheDocument()
    expect(getKeyDecision).toHaveBeenCalledTimes(2)
    expect(getDecision).not.toHaveBeenCalled()
  })

  it('allows selecting a custom wildcard or unlisted model via ModelPicker and shows two-column headings', async () => {
    getKeyDecision.mockResolvedValue(keyContextResult as never)
    renderWorkspace({ keyId: '7' })
    expect(
      await screen.findByRole('heading', { name: '① Downstream admission' })
    ).toBeInTheDocument()
    expect(
      screen.getByRole('heading', { name: '② Candidate routing topology' })
    ).toBeInTheDocument()

    const modelPicker = screen.getByRole('combobox', { name: 'Client model' })
    fireEvent.click(modelPicker)
    const search = await screen.findByRole('combobox', {
      name: 'Search models or providers…',
    })
    fireEvent.change(search, { target: { value: 'claude-*' } })
    const customOption = await screen.findByRole('option', {
      name: /Use custom model \/ pattern "claude-\*"/,
    })
    fireEvent.click(customOption)
    expect(modelPicker).toHaveTextContent('claude-*')
  })

  it('disables empty submissions without starting either disabled query', async () => {
    renderWorkspace({ model: '' })
    fireEvent.click(screen.getByRole('button', { name: 'Route workspace' }))
    expect(
      screen.getByRole('button', { name: 'Check call path' })
    ).toBeDisabled()
    await waitFor(() => expect(getKeys).toHaveBeenCalledOnce())
    expect(getDecision).not.toHaveBeenCalled()
    expect(getKeyDecision).not.toHaveBeenCalled()
  })
})
