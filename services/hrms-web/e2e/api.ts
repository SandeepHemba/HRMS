import { request, type APIRequestContext } from '@playwright/test'
import { ADMIN, API, COMPANY } from './env'
import { paceLogin } from './throttle'

export async function apiCtx(): Promise<APIRequestContext> { return request.newContext({ baseURL: API + '/' }) }

export async function loginApi(ctx: APIRequestContext, identifier: string, password: string) {
  await paceLogin()
  const r = await ctx.post('auth/login', { data: { company_code: COMPANY, identifier, password } })
  return { status: r.status(), body: await r.json().catch(() => ({})) }
}

export async function adminToken(ctx: APIRequestContext): Promise<string> {
  const r = await loginApi(ctx, ADMIN.id, ADMIN.pw)
  if (r.status !== 200) throw new Error(`admin login failed: ${r.status}`)
  return r.body.access_token
}
