import type { ApiErrorBody } from './types'

export class ApiError extends Error {
  constructor(
    public status: number,
    public code: string,
    message: string,
    public details: Record<string, string> = {},
    public requestId?: string,
  ) {
    super(message)
    this.name = 'ApiError'
  }

  static from(status: number, body: unknown): ApiError {
    const e = (body as Partial<ApiErrorBody> | undefined)?.error
    if (e && typeof e.code === 'string') return new ApiError(status, e.code, e.message ?? 'Request failed', e.details ?? {}, e.request_id)
    return new ApiError(status, status === 0 ? 'NETWORK' : 'UNKNOWN', status === 0 ? 'Cannot reach the server. Check your connection.' : `Request failed (${status})`)
  }

  /** Message for a toast; validation errors list the first few field messages. */
  get userMessage(): string {
    const fields = Object.entries(this.details)
    if (this.code === 'VALIDATION_FAILED' && fields.length) return fields.slice(0, 3).map(([k, v]) => `${labelOf(k)}: ${v}`).join(' · ')
    switch (this.code) {
      case 'RATE_LIMITED': return 'Too many attempts. Please wait a minute and try again.'
      case 'ACCOUNT_LOCKED': return 'This account is temporarily locked. Try again later.'
      case 'CONFLICT': return this.message.replace(/\s*\([a-z0-9_]+\)\s*$/i, '')
      case 'FORBIDDEN': return 'You do not have permission to do that.'
      case 'NETWORK': return this.message
      case 'INTERNAL_ERROR': return 'Something went wrong on our side. Please try again.'
      default: return this.message
    }
  }
}

export const labelOf = (k: string) => k.replace(/_/g, ' ').replace(/^./, (c) => c.toUpperCase())

export const isApiError = (e: unknown): e is ApiError => e instanceof ApiError
