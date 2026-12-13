import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  createMemoryHistory,
  createRootRoute,
  createRouter,
  RouterProvider,
} from '@tanstack/react-router'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'

import { Toaster } from '@/components/ui/sonner'
import { api } from '@/lib/api'
import { toast } from '@/lib/toast'

import { AuthenticationSection } from '../authentication-section'

vi.mock('@/lib/api', () => ({
  api: {
    getRuntimeSettings: async () => ({}),
    getAuthInfo: async () => ({ configured: true }),
    changeAuthToken: vi
      .fn()
      .mockResolvedValue({ success: true, newToken: 'test-token-new' }),
  },
}))

const originalClipboard = Object.getOwnPropertyDescriptor(
  navigator,
  'clipboard'
)

afterEach(() => {
  cleanup()
  toast.dismiss()
  vi.clearAllMocks()
  vi.unstubAllGlobals()
  if (originalClipboard)
    Object.defineProperty(navigator, 'clipboard', originalClipboard)
  else Reflect.deleteProperty(navigator, 'clipboard')
})

it.each(['unavailable', 'denied'])(
  'keeps the one-time token available for manual copy or retry (%s)',
  async (failure) => {
    const writeText = vi.fn().mockRejectedValue(new Error('Permission denied'))
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: failure === 'unavailable' ? undefined : { writeText },
    })
    vi.stubGlobal('matchMedia', () => new EventTarget())
    const router = createRouter({
      routeTree: createRootRoute({ component: AuthenticationSection }),
      history: createMemoryHistory({ initialEntries: ['/'] }),
    })
    await router.load()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <RouterProvider router={router} />
        <Toaster />
      </QueryClientProvider>
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Change token' }))
    fireEvent.change(screen.getByLabelText('Current token'), {
      target: { value: 'test-token-old' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Rotate token' }))
    const copy = await screen.findByRole('button', { name: 'Copy' })

    fireEvent.click(copy)
    await screen.findByText(
      'Copy failed. Select the new token and copy it manually.'
    )
    expect(screen.queryByText('Copied')).not.toBeInTheDocument()
    expect(screen.getByText('test-token-new')).toBeVisible()

    const retry = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText: retry },
    })
    fireEvent.click(copy)
    await screen.findByText('Copied')
    expect(retry).toHaveBeenCalledExactlyOnceWith('test-token-new')
    expect(api.changeAuthToken).toHaveBeenCalledExactlyOnceWith(
      'test-token-old'
    )
  }
)
