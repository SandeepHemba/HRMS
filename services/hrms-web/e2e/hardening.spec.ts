import { expect, test, type Page } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { adminApi, employeeId, ensureLockedRun, iso, type Api } from './fixtures'
import { loginAs } from './helpers'

/** Date/time formats, the closed-month prompt and overtime slots through the UI. Safe to re-run. */
test.describe.configure({ mode: 'serial' })
test.use({ actionTimeout: 15_000 })

const dialog = (p: Page) => p.getByRole('dialog').last()
const daysFromNow = (n: number) => { const d = new Date(); d.setDate(d.getDate() + n); return iso(d) }
const dmy = (s: string) => s.split('-').reverse().join('-')
const ISO_DATE = /\b\d{4}-\d{2}-\d{2}\b/
const CLOCK_24H = /\b(1[3-9]|2[0-3]):[0-5]\d\b|\b00:[0-5]\d\b/

let api: Api
test.beforeAll(async () => { api = await adminApi() })
test.afterAll(async () => { await api.ctx.dispose() })

test('dates read DD-MM-YYYY and times AM/PM across the admin screens', async ({ page }) => {
  await loginAs(page, ADMIN, /\/admin/)
  for (const path of ['/admin/masters/shifts', '/admin/masters/holidays', '/admin/attendance', '/admin/payroll/runs', '/admin/payroll/retro', '/admin/payroll/fnf']) {
    await page.goto(path)
    await expect(page.getByRole('heading', { level: 1 })).toBeVisible()
    await page.waitForLoadState('networkidle')
    const text = await page.locator('main').innerText()
    expect(text, `${path} shows an ISO date`).not.toMatch(ISO_DATE)
    expect(text, `${path} shows a 24-hour time`).not.toMatch(CLOCK_24H)
  }
  await page.goto('/admin/masters/shifts')
  await expect(page.getByRole('cell', { name: /^\d{2}:\d{2} (AM|PM)$/ }).first()).toBeVisible()

  // a date field shows the Indian format whatever was typed, and keeps the ISO value for the server
  await page.goto('/admin/attendance')
  const from = page.getByLabel('From', { exact: true })
  await from.fill('2026-05-04')
  await from.blur()
  await expect(from).toHaveValue('04-05-2026')
  await from.fill('31-02-2026')
  await from.blur()
  await expect(page.getByText('Use DD-MM-YYYY')).toBeVisible()
  const sent = page.waitForRequest((r) => r.url().includes('/attendance/team?from=2026-05-04'))
  await from.fill('04-05-2026')
  await sent
})

test('a supervisor approves an overtime slot, shown in AM/PM, and cancels it', async ({ page }) => {
  await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/)
  await page.goto('/supervisor/attendance')
  const empId = await employeeId(api, EMPLOYEE.id)
  const existing = (await (await api.ctx.get(`attendance/ot-slots?from=${daysFromNow(1)}&to=${daysFromNow(55)}`, { headers: api.h })).json()).items as { employee_id: string; date: string }[]
  // a free day in a month whose payroll is still open
  let day = ''
  for (let n = 1; n < 55 && !day; n++) {
    const d = daysFromNow(n)
    if (existing.some((s) => s.employee_id === empId && s.date === d)) continue
    const period = await (await api.ctx.get(`payroll/closed-period?date=${d}`, { headers: api.h })).json()
    if (!period.closed) day = d
  }
  expect(day, 'an open day within 55 days').not.toBe('')

  await page.getByRole('button', { name: 'Assign overtime' }).click()
  const d = dialog(page)
  await d.getByLabel('Employee').selectOption(empId)
  await d.getByLabel('Date').fill(day)
  await d.getByLabel('Start time').fill('07:00 PM')
  await d.getByLabel('End time').fill('09:30 PM')
  await d.getByLabel('Max approved minutes').fill('120')
  await d.getByLabel('Reason').fill('E2E stock count')
  await d.getByRole('button', { name: 'Approve slot' }).click()
  await expect(page.getByText('Overtime slot approved')).toBeVisible()

  await page.getByLabel('View').selectOption('ot')
  await page.getByLabel('From', { exact: true }).fill(day)
  await page.getByLabel('To', { exact: true }).fill(day)
  const row = page.getByRole('row').filter({ hasText: EMPLOYEE.id }).filter({ hasText: 'E2E stock count' })
  await expect(row).toContainText(dmy(day))
  await expect(row).toContainText('07:00 PM – 09:30 PM')
  await expect(row).toContainText('2h 00m')
  await row.getByRole('button', { name: /^Cancel overtime for/ }).click()
  await expect(page.getByText('Slot cancelled')).toBeVisible()
  await expect(row).toHaveCount(0)
})

test('editing a closed month asks how to settle it and sends that choice', async ({ page }) => {
  await ensureLockedRun(api, { month: 5, year: 2026 })
  const empId = await employeeId(api, EMPLOYEE.id)
  await loginAs(page, ADMIN, /\/admin/)
  await page.goto('/admin/attendance')

  for (const [status, choice] of [['ABSENT', 'Next payroll run'], ['PRESENT', 'Off-cycle']] as const) {
    await page.getByRole('button', { name: 'Admin override' }).click()
    const d = dialog(page)
    await d.getByLabel('Employee').selectOption(empId)
    await d.getByLabel('Date').fill('14-05-2026')
    await d.getByLabel('Status').selectOption(status)
    await d.getByLabel('Reason').fill(`E2E closed month ${status.toLowerCase()}`)
    await d.getByRole('button', { name: 'Save', exact: true }).click()

    const prompt = page.getByRole('dialog', { name: 'Payroll for this month is closed' })
    await expect(prompt).toContainText('May 2026')
    await expect(prompt.getByRole('radio', { name: /Next payroll run/ })).toBeChecked()
    await prompt.getByRole('radio', { name: new RegExp(choice) }).check()
    const settled = page.waitForResponse((r) => r.url().includes('/payroll/retro-settlement'))
    await prompt.getByRole('button', { name: 'Save and settle' }).click()
    const res = await settled
    expect(res.status(), await res.text()).toBe(200)
    expect(res.request().postDataJSON()).toEqual({ choice: choice === 'Off-cycle' ? 'OFF_CYCLE' : 'NEXT_RUN', items: [{ employee_id: empId, date: '2026-05-14' }] })
    await expect(page.getByText(/^Attendance (recorded|corrected); /).first()).toBeVisible()
    await expect(page.getByRole('dialog')).toHaveCount(0)
  }
})
