import '@testing-library/jest-dom/vitest'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterContextProvider,
} from '@tanstack/react-router'
import {
  cleanup,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'

import i18n from '@/i18n/config'

import { ModelTesterPage } from '../components/model-tester-page'

const network = vi.hoisted(() => ({ testChatSync: vi.fn() }))
const searchState = vi.hoisted(() => ({
  value: { model: 'test-model' } as {
    model?: string
    publicModel?: string
    targetFormat?: 'openai' | 'claude' | 'responses' | 'gemini'
    channelId?: number
  },
}))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  useSearch: () => searchState.value,
}))
vi.mock('@/lib/api', () => ({ api: { testChatSync: network.testChatSync } }))
vi.mock('@/features/models', () => ({
  useModels: () => ({
    data: [{ name: 'test-model' }],
    error: null,
    isLoading: false,
  }),
}))
vi.mock('@/features/channels', () => ({
  channelsKeys: { list: () => ['channels'] },
  useChannels: () => ({
    data: [
      {
        id: 1,
        name: 'Test channel',
        enabled: true,
        site: { id: 1, name: 'Test site' },
      },
    ],
    error: null,
    isLoading: false,
  }),
}))
vi.mock('@/lib/toast', () => ({
  toast: { success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() },
}))

beforeEach(async () => {
  await i18n.changeLanguage('en')
  searchState.value = { model: 'test-model' }
  network.testChatSync.mockReset()
  vi.stubGlobal(
    'ResizeObserver',
    class {
      observe() {}
      unobserve() {}
      disconnect() {}
    }
  )
  window.matchMedia = vi.fn().mockReturnValue({
    matches: false,
    addEventListener: vi.fn(),
    removeEventListener: vi.fn(),
  })
  Element.prototype.scrollIntoView = vi.fn()
})
afterEach(cleanup)

function success(content: string) {
  return new Response(
    JSON.stringify({
      success: true,
      statusCode: 200,
      latencyMs: 123,
      error: null,
      truncatedBody: JSON.stringify({
        choices: [
          {
            message: { content, reasoning_content: 'Reasoning for this turn' },
            finish_reason: 'stop',
          },
        ],
        usage: { prompt_tokens: 10, completion_tokens: 20, total_tokens: 30 },
      }),
    })
  )
}

async function openChat(selectChannel = true) {
  const router = createRouter({
    routeTree: createRootRoute(),
    history: createMemoryHistory({ initialEntries: ['/model-tester'] }),
  })
  render(
    <RouterContextProvider router={router}>
      <QueryClientProvider client={new QueryClient()}>
        <ModelTesterPage />
      </QueryClientProvider>
    </RouterContextProvider>
  )
  if (!selectChannel) return screen.getByRole('textbox', { name: 'Prompt' })
  fireEvent.click(screen.getByRole('button', { name: 'Chat settings' }))
  fireEvent.click(await screen.findByRole('combobox', { name: 'Channel' }))
  const option = await screen.findByRole('option', { name: /Test channel/ })
  fireEvent.pointerDown(option)
  fireEvent.click(option)
  await waitFor(() =>
    expect(screen.getByRole('combobox', { name: 'Channel' })).toHaveTextContent(
      'Test channel'
    )
  )
  fireEvent.click(screen.getAllByRole('button', { name: /^Close$/ })[0])
  await waitFor(() =>
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  )
  return screen.getByRole('textbox', { name: 'Prompt' })
}

describe('chat playground', () => {
  it('probes the channel model only on submit and keeps the public alias out of the request body', async () => {
    searchState.value = {
      model: 'test-model',
      publicModel: 'client/alias',
      targetFormat: 'responses',
      channelId: 1,
    }
    network.testChatSync.mockResolvedValue(success('probe output'))
    const prompt = await openChat(false)
    expect(
      await screen.findByText(/The probe sends test-model directly/)
    ).toBeVisible()
    expect(network.testChatSync).not.toHaveBeenCalled()
    fireEvent.change(prompt, { target: { value: 'sample' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    const link = await screen.findByRole('link', {
      name: 'Check routing and key access',
    })
    expect(link).toHaveAttribute(
      'href',
      '/token-routes?workspaceModel=client%2Falias&workspaceEndpoint=%2Fv1%2Fresponses'
    )
    expect(
      screen.getByRole('link', { name: 'Search usage logs' })
    ).toHaveAttribute('href', '/proxy-logs?q=client%2Falias')
    expect(network.testChatSync).toHaveBeenCalledOnce()
    expect(network.testChatSync.mock.calls[0][0]).toMatchObject({
      model: 'test-model',
      targetFormat: 'responses',
      channelId: 1,
    })
    expect(network.testChatSync.mock.calls[0][0]).not.toHaveProperty(
      'publicModel'
    )
  })
  it('explains the diagnosis boundary before and after a response', async () => {
    network.testChatSync.mockResolvedValue(success('diagnostic response'))
    const prompt = await openChat()
    expect(
      screen.getByRole('heading', { name: 'Channel diagnostics' })
    ).toBeInTheDocument()
    const boundary = /Probes appear in audit logs, not the normal usage ledger/
    expect(screen.getByText(boundary)).toBeVisible()
    fireEvent.change(prompt, { target: { value: 'probe this channel' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await screen.findByText('diagnostic response', { exact: true })
    expect(screen.getByText(boundary)).toBeVisible()
    await i18n.changeLanguage('zhCN')
    expect(
      await screen.findByRole('heading', { name: '渠道诊断' })
    ).toBeInTheDocument()
    expect(
      screen.getByText(/测试记入审计日志，不计入普通调用账本/)
    ).toBeVisible()
  })

  it('uses a suggestion as an editable draft and opens settings for a missing channel', async () => {
    const prompt = await openChat(false)
    expect(
      screen.queryByRole('combobox', { name: 'Channel' })
    ).not.toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Quick connectivity/ }))
    expect(prompt).not.toHaveValue('')
    expect(prompt).toHaveFocus()
    expect(network.testChatSync).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    expect(
      await screen.findByRole('dialog', { name: 'Chat settings' })
    ).toBeInTheDocument()
    expect(
      await screen.findByText('Please select a channel.')
    ).toBeInTheDocument()
    await waitFor(() =>
      expect(screen.getByRole('combobox', { name: 'Channel' })).toHaveFocus()
    )
    expect(network.testChatSync).not.toHaveBeenCalled()
  })

  it('keeps settings and the draft when the panel closes and reopens', async () => {
    const prompt = await openChat()
    fireEvent.change(prompt, { target: { value: 'Keep this draft' } })
    fireEvent.click(screen.getByRole('button', { name: 'Chat settings' }))
    fireEvent.change(
      await screen.findByRole('textbox', { name: 'System prompt' }),
      { target: { value: 'Be concise' } }
    )
    fireEvent.click(screen.getAllByRole('button', { name: /^Close$/ })[0])
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(prompt).toHaveValue('Keep this draft')
    fireEvent.click(screen.getByRole('button', { name: 'Chat settings' }))
    expect(
      await screen.findByRole('textbox', { name: 'System prompt' })
    ).toHaveValue('Be concise')
    expect(screen.getByRole('combobox', { name: 'Channel' })).toHaveTextContent(
      'Test channel'
    )
  })

  it('sends multiple turns and keeps each response and diagnostics on its message', async () => {
    network.testChatSync
      .mockImplementationOnce(() => Promise.resolve(success('**First reply**')))
      .mockImplementationOnce(() => Promise.resolve(success('Second reply')))
    const prompt = await openChat()
    fireEvent.change(prompt, { target: { value: 'First question' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    expect(await screen.findByText('First reply')).toHaveClass('font-semibold')
    await waitFor(() => expect(prompt).toHaveValue(''))
    expect(prompt).toHaveFocus()
    fireEvent.change(prompt, { target: { value: 'Follow-up question' } })
    fireEvent.keyDown(prompt, { key: 'Enter', ctrlKey: true })
    await screen.findByText('Second reply')
    expect(network.testChatSync.mock.calls[1][0].messages).toEqual([
      { role: 'user', content: 'First question' },
      { role: 'assistant', content: '**First reply**' },
      { role: 'user', content: 'Follow-up question' },
    ])
    const history = screen.getByRole('log', { name: 'Conversation' })
    expect(
      within(history).getAllByText('Response details · raw data')
    ).toHaveLength(2)
    expect(
      within(history).getAllByText('Tokens: 30 (10 in / 20 out)')
    ).toHaveLength(2)
    fireEvent.click(screen.getByRole('button', { name: 'Clear session' }))
    fireEvent.click(screen.getByRole('button', { name: /^Clear$/ }))
    expect(screen.queryByText('First reply')).not.toBeInTheDocument()
    expect(screen.getByText('What would you like to try?')).toBeInTheDocument()
    expect(screen.getByRole('combobox', { name: 'Model' })).toHaveTextContent(
      'test-model'
    )
  })

  it('keeps the prompt after failure and excludes the failed round when retrying', async () => {
    network.testChatSync
      .mockRejectedValueOnce(new Error('Upstream unavailable'))
      .mockImplementationOnce(() => Promise.resolve(success('Recovered')))
    const prompt = await openChat()
    fireEvent.change(prompt, { target: { value: 'Retry me' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Upstream unavailable'
    )
    expect(screen.getByText(/No usable response/)).toBeVisible()
    expect(screen.getByRole('link', { name: 'Channel #1' })).toHaveAttribute(
      'href',
      '/channels?channelId=1'
    )
    expect(
      screen.getByRole('link', { name: 'Check routing and key access' })
    ).toHaveAttribute(
      'href',
      '/token-routes?workspaceModel=test-model&workspaceEndpoint=%2Fv1%2Fchat%2Fcompletions'
    )
    expect(prompt).toHaveValue('Retry me')
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await screen.findByText('Recovered')
    expect(screen.getByText(/A channel returned output/)).toBeVisible()
    expect(screen.queryByText(/No usable response/)).not.toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Search usage logs' })
    ).toHaveAttribute('href', '/proxy-logs?q=test-model')
    expect(network.testChatSync.mock.calls[1][0].messages).toEqual([
      { role: 'user', content: 'Retry me' },
    ])
  })

  it('stops the request, preserves the draft, and does not send while the IME is composing', async () => {
    network.testChatSync.mockImplementation(
      (_payload, signal: AbortSignal) =>
        new Promise((_resolve, reject) =>
          signal.addEventListener('abort', () =>
            reject(new DOMException('This operation was aborted', 'AbortError'))
          )
        )
    )
    const prompt = await openChat()
    fireEvent.change(prompt, { target: { value: '中文测试' } })
    fireEvent.keyDown(prompt, {
      key: 'Enter',
      ctrlKey: true,
      isComposing: true,
    })
    expect(network.testChatSync).not.toHaveBeenCalled()
    fireEvent.keyDown(prompt, { key: 'Enter', ctrlKey: true })
    const stop = await screen.findByRole('button', { name: 'Stop' })
    expect(screen.getByRole('button', { name: 'Clear session' })).toBeDisabled()
    expect(screen.getByText('Waiting for response…')).toBeInTheDocument()
    fireEvent.click(stop)
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'Request was stopped.'
    )
    await screen.findByRole('button', { name: 'Send' })
    expect(prompt).toHaveValue('中文测试')
    expect(prompt).toHaveFocus()
  })

  it('omits sampling params by default, sends them only when toggled on, and prefills targetFormat/channelId from URL', async () => {
    searchState.value = {
      model: 'test-model',
      targetFormat: 'claude',
      channelId: 1,
    }
    network.testChatSync.mockResolvedValue(success('ok'))
    const prompt = await openChat(false)

    fireEvent.change(prompt, { target: { value: 'hello reasoning' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await screen.findByText('ok', { exact: true })

    const firstPayload = network.testChatSync.mock.calls[0][0] as Record<
      string,
      unknown
    >
    expect(firstPayload.targetFormat).toBe('claude')
    expect(firstPayload.channelId).toBe(1)
    expect(firstPayload).not.toHaveProperty('temperature')
    expect(firstPayload).not.toHaveProperty('top_p')
    expect(firstPayload).not.toHaveProperty('max_tokens')

    fireEvent.click(screen.getByRole('button', { name: 'Chat settings' }))
    fireEvent.click(
      await screen.findByRole('switch', { name: 'Enable Temperature' })
    )
    fireEvent.click(screen.getAllByRole('button', { name: /^Close$/ })[0])
    await waitFor(() =>
      expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
    )
    expect(screen.getByTestId('active-params-badge')).toHaveTextContent('1')

    fireEvent.change(prompt, { target: { value: 'with temp' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await waitFor(() => expect(network.testChatSync).toHaveBeenCalledTimes(2))
    const secondPayload = network.testChatSync.mock.calls[1][0] as Record<
      string,
      unknown
    >
    expect(secondPayload.temperature).toBe(0.7)
    expect(secondPayload).not.toHaveProperty('top_p')
    expect(secondPayload).not.toHaveProperty('max_tokens')
  })

  it('displays real probe TTFB and upstream actual model badge when different from requested model', async () => {
    network.testChatSync.mockResolvedValue(
      new Response(
        JSON.stringify({
          success: true,
          statusCode: 200,
          latencyMs: 360,
          firstByteLatencyMs: 95,
          upstreamReportedModel: 'test-model-2026-11',
          basis: 'forcedProbe',
          error: null,
          truncatedBody: JSON.stringify({
            choices: [
              { message: { content: 'served reply' }, finish_reason: 'stop' },
            ],
          }),
        })
      )
    )
    const prompt = await openChat()
    fireEvent.change(prompt, { target: { value: 'hello' } })
    fireEvent.click(screen.getByRole('button', { name: 'Send' }))
    await screen.findByText('served reply', { exact: true })

    expect(screen.getByText('TTFB: 95ms')).toBeInTheDocument()
    expect(screen.getByText('Served: test-model-2026-11')).toBeInTheDocument()
  })
})
