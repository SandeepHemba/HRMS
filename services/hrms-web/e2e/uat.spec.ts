import { expect, test, type Page } from '@playwright/test'
import { apiCtx, loginApi } from './api'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { adminApi, employeeId, iso, type Api } from './fixtures'
import { loginAs } from './helpers'

/** The UAT findings, checked through the UI against the live stack. Safe to re-run. */
test.describe.configure({ mode: 'serial' })
test.use({ actionTimeout: 15_000 })

const HINT = 'Self-service regularization is limited to the last 14 days; ask your supervisor to correct older dates'
const dialog = (p: Page) => p.getByRole('dialog').last()
/** Buttons that send a request ignore a second click within half a second (double-click guard). */
const pause = (p: Page) => p.waitForTimeout(600)
const daysFromNow = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return iso(d) }

let api: Api
test.beforeAll(async () => { api = await adminApi() })
test.afterAll(async () => { await api.ctx.dispose() })

test('D-03: the joining date is locked once records exist and editable before', async ({ page }) => {
  await loginAs(page, ADMIN, /\/admin/)
  const locked = await employeeId(api, 'OPR2400001')
  await page.goto(`/admin/employees/${locked}/edit`)
  await expect(page.getByLabel('Date of joining')).toBeDisabled()
  await expect(page.getByText(/Locked: attendance, leave, salary or loan records/)).toBeVisible()
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(page.getByText('Employee updated')).toBeVisible()

  const ref = await (await api.ctx.get(`employees/${locked}`, { headers: api.h })).json()
  const made = await api.ctx.post('employees', { headers: api.h, data: { first_name: 'Uat', last_name: 'Joiner', email: `uat.joiner.${Date.now()}@betatex.example`, designation_id: ref.designation_id, shift_id: ref.shift_id, doj: daysFromNow(20), role: 'EMPLOYEE' } })
  expect(made.status()).toBe(201)
  const id = (await made.json()).id
  await page.goto(`/admin/employees/${id}/edit`)
  const doj = page.getByLabel('Date of joining')
  await expect(doj).toBeEnabled()
  await doj.fill(daysFromNow(25))
  await page.getByRole('button', { name: 'Save changes' }).click()
  await expect(page.getByText('Employee updated')).toBeVisible()
  expect((await (await api.ctx.get(`employees/${id}`, { headers: api.h })).json()).doj).toBe(daysFromNow(25))
})

test('G-04: statutory rules are edited in a validated form, not JSON', async ({ page }) => {
  await loginAs(page, ADMIN, /\/admin/)
  await page.goto('/admin/payroll/setup')
  await page.getByRole('tab', { name: 'Statutory' }).click()
  await page.getByRole('button', { name: /^Edit ESIC/ }).first().click()
  const d = dialog(page)
  await expect(d.locator('textarea')).toHaveCount(0)
  const threshold = d.getByLabel('Wage threshold (₹ per month)')
  const before = await threshold.inputValue()
  await threshold.fill('abc')
  await d.getByRole('button', { name: 'Save' }).click()
  await expect(d.getByText('An amount in rupees')).toBeVisible()
  await threshold.fill(before)
  await pause(page)
  await d.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Statutory rule saved')).toBeVisible()
  await page.getByRole('button', { name: /^Edit PT/ }).first().click()
  await expect(dialog(page).getByRole('group', { name: 'Slab 1' })).toBeVisible()
  await expect(dialog(page).getByRole('button', { name: 'Add slab' })).toBeVisible()
})

test('E1-04 / H-01: self-service regularization says and enforces the 14-day limit', async ({ page }) => {
  await loginAs(page, EMPLOYEE, /\/employee/)
  await page.goto('/employee/attendance')
  await page.getByRole('button', { name: 'Request regularization' }).click()
  const d = dialog(page)
  const date = d.getByLabel('Date')
  await expect(d.getByText(HINT)).toBeVisible()
  await expect(date).toHaveAttribute('data-min', daysFromNow(-14))
  await expect(date).toHaveAttribute('data-max', daysFromNow(0))
  let sent = false
  page.on('request', (r) => { if (r.method() === 'POST' && r.url().includes('/regularizations')) sent = true })
  await date.fill(daysFromNow(-20))
  await d.getByLabel('Actual in').fill(`${daysFromNow(-20)}T09:00`)
  await d.getByLabel('Actual out').fill(`${daysFromNow(-20)}T18:00`)
  await d.getByLabel('Reason').fill('older than the window')
  await d.getByRole('button', { name: 'Submit' }).click()
  await expect(d.getByRole('alert').filter({ hasText: HINT })).toBeVisible()
  expect(sent, 'an old date must not reach the server').toBe(false)
})

test('F-02 / F-03 / F-07 / F-09: notifications, attribution and live updates', async ({ browser }) => {
  const emp = await (await browser.newContext()).newPage()
  const sup = await (await browser.newContext()).newPage()
  const ctx = await apiCtx()
  const tok = (await loginApi(ctx, EMPLOYEE.id, EMPLOYEE.pw)).body.access_token
  const h = { Authorization: `Bearer ${tok}` }
  const types = (await (await ctx.get('leave/types', { headers: h })).json()).items as { id: string; code: string }[]
  const lwp = types.find((t) => t.code === 'LWP')!.id
  let id = ''
  for (let n = 30; n < 120 && !id; n++) { // the first free day well ahead, so re-runs never collide
    const r = await ctx.post('leave/applications', { headers: h, data: { leave_type_id: lwp, from_date: daysFromNow(n), reason: 'UAT notification check' } })
    if (r.status() === 201) id = (await r.json()).id
  }
  expect(id).not.toBe('')

  await loginAs(sup, SUPERVISOR, /\/(supervisor|employee)/)
  await sup.getByRole('button', { name: /^Notifications:/ }).click()
  await sup.getByRole('dialog', { name: 'Notifications' }).getByRole('button', { name: /applied for/ }).first().click()
  await expect(sup).toHaveURL(/\/supervisor\/approvals/)
  const row = sup.getByRole('row').filter({ hasText: 'UAT notification check' }).first()
  await expect(row).toContainText(/Applied by /)
  await row.getByRole('button', { name: 'Approve' }).click()
  await dialog(sup).getByRole('button', { name: 'Approve' }).click()
  await expect(sup.getByRole('row').filter({ hasText: 'UAT notification check' })).toHaveCount(0) // no reload

  await loginAs(emp, EMPLOYEE, /\/employee/)
  await emp.getByRole('button', { name: /^Notifications: [1-9]/ }).click()
  await emp.getByRole('dialog', { name: 'Notifications' }).getByRole('button', { name: /was approved/ }).first().click()
  await expect(emp).toHaveURL(/\/employee\/leave/)
  const mine = emp.getByRole('row').filter({ hasText: 'UAT notification check' }).first()
  await expect(mine).toContainText(/Approved by /)
  await mine.getByRole('button', { name: 'Cancel' }).click()
  await dialog(emp).getByRole('button', { name: 'Cancel leave' }).click()
  await expect(emp.getByRole('row').filter({ hasText: 'UAT notification check' }).first()).toContainText(/Cancelled by /)
  await ctx.dispose()
  await emp.context().close()
  await sup.context().close()
})

test('links in e-mails open the right page after sign-in', async ({ page }) => {
  await page.goto('/leave/approvals')
  await expect(page).toHaveURL(/\/login/)
  await page.getByLabel('Company code').fill(process.env.E2E_COMPANY ?? 'BETATE449')
  await page.getByLabel(/Email, mobile or employee ID/).fill(SUPERVISOR.id)
  await page.getByLabel(/^Password/).fill(SUPERVISOR.pw)
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/supervisor\/approvals$/)
  await page.goto('/attendance/regularizations')
  await expect(page).toHaveURL(/\/supervisor\/approvals\?tab=reg/)
  await expect(page.getByRole('tab', { name: /Regularization/ })).toHaveAttribute('aria-selected', 'true')

  const mail = await (await page.request.get('http://127.0.0.1:8025/api/v2/messages?limit=60')).text()
  const links = mail.replace(/=\\r\\n/g, '').match(/https?:\/\/localhost:\d+\/[a-z\/-]*/g) ?? []
  expect(links.filter((l) => l.includes(':5173/')).length, 'e-mails link to the web app').toBeGreaterThan(0)
})

test('G-12: manual lines on a draft payslip recalculate and lock with the run', async ({ page }) => {
  const runs = (await (await api.ctx.get('admin/payroll/runs', { headers: api.h })).json()).items as { id: string; pay_month: number; pay_year: number; status: string }[]
  let run = runs.find((r) => r.pay_month === 5 && r.pay_year === 2026)
  if (!run) {
    const made = await api.ctx.post('admin/payroll/runs', { headers: api.h, data: { month: 5, year: 2026 } })
    expect(made.status(), await made.text()).toBe(201)
    run = { id: (await made.json()).run.id, pay_month: 5, pay_year: 2026, status: 'DRAFT' }
  }
  await loginAs(page, ADMIN, /\/admin/)
  await page.goto(`/admin/payroll/runs/${run.id}`)
  await page.getByRole('button', { name: /^View breakup for/ }).first().click()
  const d = dialog(page)
  if (run.status !== 'DRAFT') { // an earlier run of this spec finished the month: the panel must stay read-only
    await expect(d.getByRole('button', { name: 'Add line' })).toHaveCount(0)
    return
  }
  const net = async () => Number((await d.getByText(/^Net pay ₹/).innerText()).replace(/[^\d.]/g, ''))
  const before = await net()
  await d.getByRole('button', { name: 'Add line' }).click()
  await expect(d.getByText('Enter an amount above zero')).toBeVisible()
  await d.getByLabel('Label').fill('UAT award')
  await d.getByLabel('Amount (₹)').fill('1000')
  await d.getByLabel('Reason / note').fill('browser check')
  await pause(page)
  await d.getByRole('button', { name: 'Add line' }).click()
  await expect.poll(net).toBe(before + 1000)
  await d.getByRole('button', { name: 'Edit UAT award' }).click()
  await d.getByLabel('Amount (₹)').fill('1500')
  await pause(page)
  await d.getByRole('button', { name: 'Save line' }).click()
  await expect.poll(net).toBe(before + 1500)
  await d.getByRole('button', { name: 'Remove UAT award' }).click()
  await expect.poll(net).toBe(before)

  for (const step of ['process', 'lock']) expect((await api.ctx.post(`admin/payroll/runs/${run.id}/${step}`, { headers: api.h })).status()).toBe(200)
  expect((await api.ctx.post(`admin/payroll/runs/${run.id}/mark-paid`, { headers: api.h, data: {} })).status()).toBe(200)
  await page.reload()
  await page.getByRole('button', { name: /^View breakup for/ }).first().click()
  await expect(dialog(page).getByRole('button', { name: 'Add line' })).toHaveCount(0)
})
