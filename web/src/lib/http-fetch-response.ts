import i18n from '@/i18n/config'

import {
  resolveAuthErrorCode,
  resolveErrorCodeKey,
  resolveResponseMessage,
} from './http-error-message'
import { isReauthRequiredBody } from './http-session'

async function readFailure(res: Response) {
  const fallback = `HTTP ${res.status}`
  const text = await res.text().catch(() => '')
  if (!text) return { data: undefined, message: fallback }
  let data: unknown
  try {
    data = JSON.parse(text)
  } catch {
    data = text
  }
  const nested = (data as { error?: { message?: unknown } } | null)?.error
    ?.message
  const message =
    resolveResponseMessage(data) ??
    (typeof nested === 'string' && nested
      ? nested
      : `${fallback}: ${text.slice(0, 120)}`)
  return { data, message }
}

export async function extractResponseErrorMessage(
  res: Response
): Promise<string> {
  return (await readFailure(res)).message
}

type Classified403 =
  | { kind: 'invalid-token' }
  | { kind: 'reauth-required'; message: string }
  | { kind: 'other'; message: string }

export async function classify403(res: Response): Promise<Classified403> {
  const { data, message } = await readFailure(res)
  if (isReauthRequiredBody(data)) {
    return {
      kind: 'reauth-required',
      message: resolveResponseMessage(data) ?? i18n.t('common.requestFailed'),
    }
  }
  if (resolveAuthErrorCode(data) === 'authInvalidToken') {
    return { kind: 'invalid-token' }
  }
  const key = resolveErrorCodeKey(data)
  return {
    kind: 'other',
    message: key ? i18n.t(key) : message,
  }
}
