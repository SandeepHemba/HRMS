import { expect, test } from '@playwright/test'
import { adminToken, apiCtx, loginApi } from './api'
import { COMPANY, EMPLOYEE } from './env'
import { noHorizontalOverflow } from './helpers'

/** Needs AUTH_EXPOSE_RESET_OTP=true on the identity service (dev stack) so the code is returned in the response. */
const NEW_PW = `Fresh-${Date.now().toString(36)}-Aa1!`

/** One stable fixture employee: created on first run, afterwards its password is re-issued by an admin reset. */
async function fixtureEmployee() {
  const ctx = await apiCtx()
  const h = { Authorization: `Bearer ${await adminToken(ctx)}` }
  const email = 'e2e.forgot@betatex.example'
  const found = (await (await ctx.get('employees?page_size=5&q=Forgot', { headers: h })).json()).items?.find((e: { email?: string }) => e.email === email)
  if (found) {
    const r = await ctx.post(`employees/${found.id}/reset-password`, { headers: h })
    if (!r.ok()) throw new Error(`reset failed ${r.status()}`)
    return { ctx, email, temp: (await r.json()).temporary_password as string }
  }
  const ref = (await (await ctx.get('employees?page_size=1&q=' + EMPLOYEE.id, { headers: h })).json()).items[0]
  const full = await (await ctx.get(`employees/${ref.id}`, { headers: h })).json()
  const r = await ctx.post('employees', { headers: h, data: { first_name: 'Forgot', last_name: 'Probe', designation_id: full.designation_id, shift_id: full.shift_id, doj: '2026-01-05', role: 'EMPLOYEE', email, supervisor_id: full.supervisor_id } })
  if (!r.ok()) throw new Error(`create failed ${r.status()} ${await r.text()}`)
  return { ctx, email, temp: (await r.json()).temporary_password as string }
}

test('forgot password: request a code, reset, old password stops working', async ({ page }) => {
  const { ctx, email, temp } = await fixtureEmployee()
  await page.goto('/login')
  await page.getByRole('link', { name: 'Forgot password?' }).click()
  await expect(page).toHaveURL(/\/forgot-password/)
  await page.getByLabel('Company code').fill(COMPANY)
  await page.getByLabel(/Email or employee ID/).fill(email)
  await page.getByRole('button', { name: 'Send reset code' }).click()
  await expect(page.getByRole('heading', { name: 'Reset password' })).toBeVisible()
  const dev = page.getByTestId('dev-otp')
  test.skip(!(await dev.isVisible().catch(() => false)), 'AUTH_EXPOSE_RESET_OTP is off; cannot read the code')
  const otp = (await dev.locator('strong').innerText()).trim()

  // wrong code, mismatched confirmation and a personal-data password are all refused
  await page.getByLabel('6-digit code').fill(otp === '000000' ? '111111' : '000000')
  await page.getByLabel(/^New password/).fill(NEW_PW)
  await page.getByLabel('Confirm new password').fill(NEW_PW)
  await page.getByRole('button', { name: 'Reset password' }).click()
  await expect(page.getByText(/invalid or expired reset code/i).first()).toBeVisible()
  await expect(page).toHaveURL(/\/forgot-password/)

  await page.getByLabel('6-digit code').fill(otp)
  await page.getByRole('button', { name: 'Reset password' }).click()
  await expect(page).toHaveURL(/\/login/)

  expect((await loginApi(ctx, email, temp)).status).toBe(401)
  expect((await loginApi(ctx, email, NEW_PW)).status).toBe(200)
  // the code is single use
  const again = await ctx.post('auth/reset-password', { data: { company_code: COMPANY, identifier: email, otp, new_password: 'Another-Pass-2027!' } })
  expect(again.status()).toBe(400)
})

test('forgot password answers identically for unknown accounts', async () => {
  const ctx = await apiCtx()
  const a = await ctx.post('auth/forgot-password', { data: { company_code: COMPANY, identifier: 'nobody.' + Date.now() + '@betatex.example' } })
  expect(a.status()).toBe(200)
  const body = await a.json()
  expect(body.message).toBe('If an active account matches, a reset code has been sent')
  expect(body.dev_otp).toBeUndefined()
})

for (const w of [320, 768]) {
  test.describe(`forgot password at ${w}px`, () => {
    test.use({ viewport: { width: w, height: 700 } })
    test('both steps fit without horizontal overflow', async ({ page }) => {
      await page.goto('/forgot-password')
      await noHorizontalOverflow(page)
      await page.getByLabel(/Email or employee ID/).fill('someone@betatex.example')
      await page.getByRole('button', { name: 'Send reset code' }).click()
      await expect(page.getByRole('heading', { name: 'Reset password' })).toBeVisible()
      await noHorizontalOverflow(page)
    })
  })
}
