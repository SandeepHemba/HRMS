import { authEvents, sessionStore } from '@/lib/auth/session'
import { ApiError } from './errors'
import type { Session } from './types'

const BASE = `${(import.meta.env.VITE_API_BASE_URL as string | undefined)?.replace(/\/$/, '') ?? ''}/api/v1`

type Query = Record<string, string | number | boolean | undefined | null>

export interface RequestOptions {
  query?: Query
  body?: unknown
  form?: FormData
  /** false for public endpoints (login, onboarding): no Authorization header, no refresh retry. */
  auth?: boolean
  signal?: AbortSignal
}

function url(path: string, query?: Query) {
  const q = new URLSearchParams()
  Object.entries(query ?? {}).forEach(([k, v]) => { if (v !== undefined && v !== null && v !== '') q.set(k, String(v)) })
  const s = q.toString()
  return `${BASE}${path}${s ? `?${s}` : ''}`
}

async function send(method: string, path: string, o: RequestOptions, token: string | null): Promise<Response> {
  const headers: Record<string, string> = { Accept: 'application/json' }
  let body: BodyInit | undefined
  if (o.form) body = o.form
  else if (o.body !== undefined) { headers['Content-Type'] = 'application/json'; body = JSON.stringify(o.body) }
  if (token && o.auth !== false) headers.Authorization = `Bearer ${token}`
  try {
    return await fetch(url(path, o.query), { method, headers, body, signal: o.signal })
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e
    throw ApiError.from(0, undefined)
  }
}

// Concurrent 401s share a single refresh call; the others wait for it and retry.
let refreshing: Promise<boolean> | null = null
/**
 * Rotates the tokens. false means no new token. The session is dropped only when the server rejects
 * the refresh token (401/403): an aborted request (page reload), a network error or a 5xx keeps it.
 */
export function refreshSession(): Promise<boolean> {
  refreshing ??= (async () => {
    const refresh = sessionStore.refresh
    if (!refresh) return false
    try {
      const res = await fetch(url('/auth/refresh'), {
        method: 'POST', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ refresh_token: refresh }),
      })
      if (res.status === 401 || res.status === 403) sessionStore.clear()
      if (!res.ok) return false
      const s = (await res.json()) as Session
      sessionStore.set(s)
      return true
    } catch { return false }
  })().finally(() => { refreshing = null })
  return refreshing
}

async function parse(res: Response): Promise<unknown> {
  if (res.status === 204) return undefined
  const text = await res.text()
  if (!text) return undefined
  try { return JSON.parse(text) } catch { return text }
}

export async function request<T>(method: string, path: string, o: RequestOptions = {}): Promise<T> {
  let res = await send(method, path, o, sessionStore.access)
  if (res.status === 401 && o.auth !== false && sessionStore.refresh) {
    if (await refreshSession()) res = await send(method, path, o, sessionStore.access)
    else if (!sessionStore.refresh) authEvents.emit('logout')
  }
  const data = await parse(res)
  if (res.ok) return data as T
  const err = ApiError.from(res.status, data)
  if (res.status === 403 && err.code === 'PASSWORD_CHANGE_REQUIRED') authEvents.emit('password-change-required')
  if (res.status === 401 && o.auth !== false && err.code === 'UNAUTHORIZED' && !sessionStore.refresh) authEvents.emit('logout')
  throw err
}

export const http = {
  get: <T>(path: string, query?: Query, o?: RequestOptions) => request<T>('GET', path, { ...o, query }),
  post: <T>(path: string, body?: unknown, o?: RequestOptions) => request<T>('POST', path, { ...o, body }),
  put: <T>(path: string, body?: unknown, o?: RequestOptions) => request<T>('PUT', path, { ...o, body }),
  del: <T>(path: string, o?: RequestOptions) => request<T>('DELETE', path, o),
  upload: <T>(path: string, form: FormData, o?: RequestOptions) => request<T>('POST', path, { ...o, form }),
}
