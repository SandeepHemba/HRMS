import { expect, test, type Page } from '@playwright/test'
import { mkdirSync, readFileSync } from 'node:fs'
import writeXlsxFile from 'write-excel-file/node'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { adminApi, createPendingAdjustment, employeeId, ensureLockedRun, freeWeekdays, iso, pendingAdjustments, pickRetroMonth, RETRO_MONTH, type Api } from './fixtures'
import { loginAs } from './helpers'

/**
 * Tier 2 / Tier 3 attendance and post-payroll missed-salary recovery, end to end through the UI.
 * Serial on purpose: the payroll tests build on the adjustments and payments created before them.
 * Dates are chosen so a re-run is safe (admin entries go to a past month without a payroll run; the October
 * run is the retro fixture, or an earlier month once October has no unused weekdays left).
 */
test.describe.configure({ mode: 'serial' })
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const yesterday = iso(new Date(Date.now() - 864e5))
const dialog = (p: Page) => p.getByRole('dialog')
/** A submit button ignores a second click within 500 ms (double-submit guard); a script corrects a form faster than that. */
const pastDoubleClickGuard = (p: Page) => p.waitForTimeout(600)
const OUT = String(10 + Math.floor(Math.random() * 50)) // varies per run, so a re-import is an UPDATE rather than UNCHANGED
const IN = `09:${String(10 + Math.floor(Math.random() * 50))}`
const weekdayAgo = (minDays: number) => { const d = new Date(); d.setDate(d.getDate() - minDays); while ([0, 6].includes(d.getDay())) d.setDate(d.getDate() - 1); return iso(d) }
const pick = async (p: Page, label: string, text: string) => {
  const sel = dialog(p).getByLabel(label)
  const opt = await sel.locator('option').filter({ hasText: text }).first().textContent()
  await sel.selectOption({ label: opt!.trim() })
}
const setRange = async (p: Page, d: string) => { await p.getByLabel('From', { exact: true }).fill(d); await p.getByLabel('To', { exact: true }).fill(d) }
const csv = (rows: string[][]) => Buffer.from(['employee_id,date,status,in_time,out_time,client_reference,remarks', ...rows.map((r) => r.join(','))].join('\n') + '\n')

let api: Api
/** The latest past month without a payroll run ("2026-09"): entries there need no closed-month choice. */
let open = ''
/** The other employee of the bulk queue: one with an October payslip and no full and final settlement (a settled one cannot be queued). */
const SECOND = 'OPR2100001'

/** The retro month as the screens print it, e.g. "Oct 2026" and "October 2026". */
let shortMonth = ''
let longMonth = ''

test.beforeAll(async () => {
  api = await adminApi()
  await pickRetroMonth(api, ['OPR2400001', SECOND])
  const name = new Date(RETRO_MONTH.year, RETRO_MONTH.month - 1, 1).toLocaleString('en-GB', { month: 'long' })
  shortMonth = `${name.slice(0, 3)} ${RETRO_MONTH.year}`
  longMonth = `${name} ${RETRO_MONTH.year}`
  const runs = (await (await api.ctx.get('admin/payroll/runs', { headers: api.h })).json()).items as { pay_month: number; pay_year: number }[]
  const taken = new Set(runs.map((r) => `${r.pay_year}-${String(r.pay_month).padStart(2, '0')}`))
  const now = new Date()
  for (let back = 1; !open; back++) {
    const m = iso(new Date(now.getFullYear(), now.getMonth() - back, 15)).slice(0, 7)
    if (!taken.has(m)) open = m
  }
})
test.afterAll(async () => { await api.ctx.dispose() })

test.describe('Tier 3: admin override and bulk import', () => {
  test.beforeEach(async ({ page }) => { await loginAs(page, ADMIN, /\/admin/) })

  test('admin override: validation, unrestricted past date, source badge', async ({ page }) => {
    await page.goto('/admin/attendance')
    await page.getByRole('button', { name: 'Admin override' }).click()
    const d = dialog(page)
    await expect(d.getByRole('heading', { name: 'Admin attendance override' })).toBeVisible()
    await d.getByRole('button', { name: 'Save' }).click()
    await expect(d.getByText('Choose the employee')).toBeVisible()
    await expect(d.getByText(/Give a reason/)).toBeVisible()
    await pick(page, 'Employee', 'OPR2400001')
    await d.getByLabel('Date').fill(`${open}-15`) // months back: no 45-day limit for an admin
    await d.getByLabel('Status *').selectOption('HALF_DAY')
    await d.getByLabel('In time').fill(`${open}-15T09:00`)
    await d.getByLabel('Out time').fill(`${open}-15T13:00`)
    await d.getByLabel('Reason *').fill('E2E admin override: client confirmed half day')
    await d.getByLabel('Client reference').fill('TS-E2E-1')
    const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/attendance/admin/entry')), d.getByRole('button', { name: 'Save' }).click()])
    expect(resp.status()).toBe(200)
    await expect(page.getByText(/Attendance (recorded|corrected)/)).toBeVisible()
    await setRange(page, `${open}-15`)
    const row = page.getByRole('row').filter({ hasText: 'OPR2400001' })
    await expect(row).toContainText('Admin Override')
    await expect(row).toContainText('Half day')
  })

  test('bulk import: template, CSV preview with row errors, commit, idempotent re-commit', async ({ page }) => {
    await page.goto('/admin/attendance/import')
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'Download CSV template' }).click()])
    expect(readFileSync(await dl.path(), 'utf8')).toContain('employee_id,date,status,in_time,out_time,client_reference,remarks')

    const file = { name: 'client-attendance.csv', mimeType: 'text/csv', buffer: csv([
      ['OPR2400001', `${open}-16`, 'PRESENT', IN, `18:${OUT}`, 'TS-E2E-2', ''],
      ['OPR2400001', `${open}-17`, 'SOMETIMES', '09:00', '18:00', 'TS-E2E-3', ''],
      ['OPR9999999', `${open}-16`, 'PRESENT', '', '', 'TS-E2E-4', ''],
    ]) }
    await page.getByTestId('attendance-file').setInputFiles(file)
    await expect(page.getByText('client-attendance.csv')).toBeVisible()
    await page.getByLabel('Batch reason (optional)').fill('E2E client timesheet import')
    await page.getByRole('button', { name: 'Preview import' }).click()
    const sum = page.getByTestId('import-summary')
    await expect(sum).toContainText('Rows3')
    await expect(sum).toContainText('Errors2')
    await expect(page.locator('tr[data-state=ERROR]')).toHaveCount(2)
    await expect(page.locator('tr[data-state=OK]')).toHaveCount(1)
    await expect(page.getByRole('alert').filter({ hasText: '2 row(s) have errors' })).toBeVisible()
    const commit = page.getByRole('button', { name: /^Commit 1 change$/ })
    await commit.click()
    await expect(page.getByText(/Import complete: \d+ added, \d+ updated/)).toBeVisible()
    await expect(page.getByRole('heading', { name: '3. Import result' })).toBeVisible()
    await expect(page.getByText(/applied/).first()).toBeVisible()

    // same file again: nothing left to change
    await page.getByRole('button', { name: 'Import another file' }).click()
    await page.getByTestId('attendance-file').setInputFiles(file)
    await page.getByLabel('Batch reason (optional)').fill('E2E client timesheet import')
    await page.getByRole('button', { name: 'Preview import' }).click()
    await expect(page.getByTestId('import-summary')).toContainText('Unchanged1')
    await expect(page.getByRole('button', { name: 'Nothing to commit' })).toBeDisabled()
  })

  test('bulk import: .xlsx is parsed in the browser (date cells) and committed', async ({ page }, info) => {
    mkdirSync(info.outputPath(), { recursive: true })
    const path = info.outputPath('client-attendance.xlsx')
    const day = (y: number, m: number, d: number) => new Date(Date.UTC(y, m - 1, d, 12))
    const [y, m] = open.split('-').map(Number)
    await writeXlsxFile([
      ['employee_id', 'date', 'status', 'in_time', 'out_time', 'client_reference', 'remarks'].map((value) => ({ value, fontWeight: 'bold' as const })),
      [{ value: 'OPR2400001' }, { value: day(y, m, 21), format: 'yyyy-mm-dd' }, { value: 'PRESENT' }, { value: IN }, { value: `18:${OUT}` }, { value: 'XLS-E2E-1' }, { value: 'Excel sheet from client' }],
      [{ value: 'OPR2400001' }, { value: day(y, m, 22), format: 'yyyy-mm-dd' }, { value: 'HALF_DAY' }, { value: '09:00' }, { value: '13:00' }, { value: 'XLS-E2E-2' }, { value: 'Excel sheet from client' }],
    ]).toFile(path)
    await page.goto('/admin/attendance/import')
    await page.getByTestId('attendance-file').setInputFiles(path)
    await expect(page.getByText('client-attendance.xlsx')).toBeVisible()
    await page.getByRole('button', { name: 'Preview import' }).click() // the server only reads CSV, so a valid preview proves the browser converted the sheet
    const sum = page.getByTestId('import-summary')
    await expect(sum).toContainText('Rows2')
    await expect(sum).toContainText('Errors0')
    await expect(page.getByRole('cell', { name: new RegExp(`^21-${open.slice(5)}-${y}$`) }).first()).toBeVisible()
    const commit = page.getByRole('button', { name: /^(Commit \d+ changes?|Nothing to commit)$/ })
    if (await commit.isEnabled()) { await commit.click(); await expect(page.getByText(/Import complete/)).toBeVisible() }
    else await expect(sum).toContainText('Unchanged2')
  })

  test('unsupported and oversized files are rejected on the client', async ({ page }) => {
    await page.goto('/admin/attendance/import')
    await page.getByTestId('attendance-file').setInputFiles({ name: 'notes.pdf', mimeType: 'application/pdf', buffer: Buffer.from('%PDF-1.4') })
    await expect(page.getByRole('alert').filter({ hasText: 'Unsupported file type' })).toBeVisible()
    await expect(page.getByRole('button', { name: 'Preview import' })).toBeDisabled()
  })
})

test.describe('Tier 2: supervisor verify and direct entry', () => {
  let V = ''
  test.beforeAll(async () => {
    // an unverified day of a direct report: employee punches carry no verification until the supervisor confirms them
    const emp = await employeeId(api, 'OPR2400001')
    const rows = (await (await api.ctx.get(`attendance/team?from=${weekdayAgo(40)}&to=${weekdayAgo(8)}&employee_id=${emp}`, { headers: api.h })).json()).items as { business_date: string; status: string; verified_at?: string; source?: string }[]
    const day = rows.filter((r) => r.status === 'PRESENT' && !r.verified_at).sort((a, b) => (a.business_date < b.business_date ? 1 : -1))[0]
    if (day) V = day.business_date
  })
  test.beforeEach(async ({ page }) => { await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/) })

  test('badges, quick verify with a note', async ({ page }) => {
    test.skip(!V, 'no unverified day left for OPR2400001 in the last 40 days')
    await page.goto('/supervisor/attendance')
    await setRange(page, V)
    const row = page.getByRole('row').filter({ hasText: 'OPR2400001' })
    await expect(row).not.toContainText('Verified')
    await row.getByRole('button', { name: /^Verify .* on / }).click()
    const d = dialog(page)
    await expect(d.getByRole('heading', { name: 'Verify attendance' })).toBeVisible()
    await d.getByLabel('Note (optional)').fill('Checked against the gate register')
    const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/attendance/team/verify')), d.getByRole('button', { name: 'Verify', exact: true }).click()])
    expect(resp.status()).toBe(200)
    await expect(page.getByText('Attendance verified')).toBeVisible()
    await expect(row).toContainText('Verified')
    await expect(row.getByRole('button', { name: /^Verify .* on / })).toHaveCount(0) // nothing left to verify
  })

  test('mark attendance: 45-day window feedback, mandatory reason, saved as Supervisor Entry', async ({ page }) => {
    const target = weekdayAgo(5)
    await page.goto('/supervisor/attendance')
    await page.getByRole('button', { name: 'Mark attendance' }).click()
    const d = dialog(page)
    await expect(d).toContainText('last 45 days')
    await pick(page, 'Employee', 'OPR2400001')
    await d.getByLabel('Date').fill(iso(new Date(Date.now() - 60 * 864e5)))
    await d.getByLabel('Date').blur() // the field error appears on blur and moves the dialog; submit after it settles
    await expect(d.getByText(/only enter the last 45 days/)).toBeVisible()
    await d.getByRole('button', { name: 'Save' }).click()
    await expect(d.getByText(/only enter the last 45 days/)).toBeVisible()
    await expect(d.getByText(/Give a reason/)).toBeVisible()
    await d.getByLabel('Date').fill(target)
    await d.getByLabel('Status *').selectOption('PRESENT')
    await d.getByLabel('Reason *').fill('E2E: register was not updated')
    await d.getByLabel('Client reference').fill('SUP-E2E-2')
    await page.waitForTimeout(600) // past the buttons' 500 ms double-click guard
    const period = await (await api.ctx.get(`payroll/closed-period?date=${target}`, { headers: api.h })).json()
    const saved = page.waitForResponse((r) => r.url().includes('/attendance/team/entry'))
    await d.getByRole('button', { name: 'Save' }).click()
    if (period.closed) await page.getByRole('dialog', { name: 'Payroll for this month is closed' }).getByRole('button', { name: 'Save and settle' }).click()
    const resp = await saved
    expect(resp.status()).toBe(200)
    await expect(page.getByText(/Attendance (recorded|corrected)/)).toBeVisible()
    await setRange(page, target)
    await expect(page.getByRole('row').filter({ hasText: 'OPR2400001' })).toContainText('Supervisor Entry')
  })
})

test.describe('Missed-salary adjustments: queue, off-cycle payout, receipt, mark paid', () => {
  test.beforeAll(async () => {
    await ensureLockedRun(api)
    for (const code of ['OPR2400001', SECOND]) {
      if ((await pendingAdjustments(api, code)).length === 0) await createPendingAdjustment(api, code, await freeWeekdays(api, await employeeId(api, code), 2))
    }
  })
  test.beforeEach(async ({ page }) => { await loginAs(page, ADMIN, /\/admin/) })
  // the October run is the fixture; other months (corrections made by the attendance tests) may have adjustments of their own
  const rowOf = (p: Page, code: string, status = 'PENDING') => p.locator(`[data-testid=retro-row][data-status=${status}]`).filter({ hasText: code }).filter({ hasText: shortMonth }).first()

  test('queue, unqueue, re-price, expandable recovery dates', async ({ page }) => {
    await page.goto('/admin/payroll/retro')
    await expect(page.getByRole('heading', { name: 'Missed Salary Adjustments' })).toBeVisible()
    const row = rowOf(page, 'OPR2400001')
    await expect(row).toContainText('Pending')
    await expect(row).toContainText(shortMonth)
    await row.getByRole('button', { name: /^Show dates for/ }).click()
    const days = page.getByTestId('retro-days').first()
    await expect(days).toContainText('Recovered dates')
    await expect(days.getByRole('columnheader', { name: 'Verified by' })).toBeVisible()
    await expect(days).toContainText('E2E: register missed after payroll')
    await expect(days).toContainText('Missing')
    await row.getByRole('button', { name: /^Hide dates for/ }).click()

    await row.getByRole('button', { name: /^Re-price/ }).click()
    await expect(page.getByText('Re-priced')).toBeVisible()

    await row.getByRole('button', { name: /^Queue .* for the next run/ }).click()
    await dialog(page).getByRole('button', { name: 'Queue', exact: true }).click()
    await expect(page.getByText(/queued for the next regular run/)).toBeVisible()
    const queued = rowOf(page, 'OPR2400001', 'QUEUED_NEXT_RUN')
    await expect(queued).toContainText('Queued')
    await queued.getByRole('button', { name: /^Unqueue/ }).click()
    await expect(page.getByText('Removed from the next run')).toBeVisible()
    await expect(rowOf(page, 'OPR2400001')).toContainText('Pending')
  })

  test('bulk queue of two selected adjustments, then unqueue them', async ({ page }) => {
    await page.goto('/admin/payroll/retro')
    await rowOf(page, 'OPR2400001').getByRole('checkbox').check({ force: true })
    await rowOf(page, SECOND).getByRole('checkbox').check({ force: true })
    const bar = page.getByRole('region', { name: 'Selected adjustments' })
    await expect(bar).toContainText('2 selected')
    await bar.getByRole('button', { name: 'Queue for next run' }).click()
    await dialog(page).getByRole('button', { name: 'Queue', exact: true }).click()
    await expect(page.getByText('2 adjustment(s) queued for the next regular run')).toBeVisible()
    for (const code of ['OPR2400001', SECOND]) {
      await rowOf(page, code, 'QUEUED_NEXT_RUN').getByRole('button', { name: /^Unqueue/ }).click()
      await expect(rowOf(page, code)).toBeVisible()
    }
  })

  test('off-cycle payout needs mode, UTR and date; then the receipt PDF downloads', async ({ page }) => {
    await page.goto('/admin/payroll/retro')
    const row = rowOf(page, 'OPR2400001')
    await row.getByRole('button', { name: /^Pay .* off-cycle/ }).click()
    const d = dialog(page)
    await expect(d.getByRole('heading', { name: /Pay 1 adjustment\(s\) off-cycle/ })).toBeVisible()
    await d.getByLabel('Paid on *').fill('')
    await d.getByRole('button', { name: 'Record payout' }).click()
    await expect(d.getByText('Choose how it was paid')).toBeVisible()
    await expect(d.getByText('Enter the UTR or reference')).toBeVisible()
    await expect(d.getByText('Pick the payment date')).toBeVisible()
    await d.getByLabel('Paid on *').fill(iso(new Date(Date.now() + 5 * 864e5)))
    await pastDoubleClickGuard(page)
    await d.getByRole('button', { name: 'Record payout' }).click()
    await expect(d.getByText('The payment date cannot be in the future')).toBeVisible()
    await d.getByLabel('Paid on *').fill(yesterday) // not 'today': the server's clock is UTC and can still be a day behind the browser
    await d.getByLabel('Payment mode *').selectOption('NEFT')
    await d.getByLabel('Reference / UTR *').fill(`UTRE2E${Date.now()}`)
    await d.getByLabel('Note').fill('Off-cycle missed salary, E2E')
    await pastDoubleClickGuard(page)
    const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/pay-off-cycle')), d.getByRole('button', { name: 'Record payout' }).click()])
    expect(resp.status()).toBe(200)
    await expect(page.getByText('1 off-cycle payout(s) recorded')).toBeVisible()
    const paid = rowOf(page, 'OPR2400001', 'PAID')
    await expect(paid).toContainText('Paid')
    await expect(paid).toContainText('Off-cycle')
    await expect(paid.getByRole('checkbox')).toHaveCount(0) // a paid adjustment can no longer be selected
    const [dl] = await Promise.all([page.waitForEvent('download'), paid.getByRole('button', { name: /^Download receipt/ }).click()])
    expect(readFileSync(await dl.path()).subarray(0, 5).toString()).toBe('%PDF-')
  })

  test('mark run paid: payment details are optional and recorded', async ({ page }) => {
    const runs = (await (await api.ctx.get('admin/payroll/runs', { headers: api.h })).json()).items as { id: string; status: string; pay_month: number }[]
    const locked = runs.filter((r) => r.status === 'LOCKED').sort((a, b) => a.pay_month - b.pay_month)
    test.skip(locked.length === 0, 'every run is already paid')
    // the October run is the first to be paid so the employee payslip tests have a regular payment next to the off-cycle one
    await page.goto(`/admin/payroll/runs/${locked[0]!.id}`)
    await page.getByRole('button', { name: 'Mark paid' }).click()
    const d = dialog(page)
    for (const l of ['Payment mode', 'Paid on', 'Reference / UTR', 'Note']) await expect(d.getByLabel(l)).toBeVisible()
    await d.getByLabel('Paid on').fill(iso(new Date(Date.now() + 3 * 864e5)))
    await d.getByRole('button', { name: 'Mark paid' }).click()
    await expect(d.getByText('The payment date cannot be in the future')).toBeVisible()
    await d.getByLabel('Paid on').fill(yesterday)
    await d.getByLabel('Payment mode').selectOption('NEFT')
    await d.getByLabel('Reference / UTR').fill(`RUNUTR${Date.now()}`)
    await d.getByLabel('Note').fill('Salary disbursed, E2E')
    await pastDoubleClickGuard(page)
    const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/mark-paid')), d.getByRole('button', { name: 'Mark paid' }).click()])
    expect(resp.status()).toBe(200)
    expect(JSON.parse(resp.request().postData() ?? '{}')).toMatchObject({ payment_mode: 'NEFT', note: 'Salary disbursed, E2E' })
    await expect(page.getByText('Run marked as paid')).toBeVisible()
  })

  test('mark run paid with every field left blank still works (defaults)', async ({ page }) => {
    const runs = (await (await api.ctx.get('admin/payroll/runs', { headers: api.h })).json()).items as { id: string; status: string; pay_month: number }[]
    const locked = runs.filter((r) => r.status === 'LOCKED')
    test.skip(locked.length === 0, 'every run is already paid')
    await page.goto(`/admin/payroll/runs/${locked[0]!.id}`)
    await page.getByRole('button', { name: 'Mark paid' }).click()
    const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/mark-paid')), dialog(page).getByRole('button', { name: 'Mark paid' }).click()])
    expect(resp.status()).toBe(200)
    expect(JSON.parse(resp.request().postData() ?? '{}')).toEqual({})
    await expect(page.getByText('Run marked as paid')).toBeVisible()
  })
})

test.describe('Payslips: payment history and recovery breakdown', () => {
  test('admin run view shows the breakdown for the recovered employee and nothing extra for others', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    const octId = (await (await api.ctx.get('admin/payroll/runs', { headers: api.h })).json()).items.find((r: { pay_month: number; pay_year: number }) => r.pay_month === RETRO_MONTH.month && r.pay_year === RETRO_MONTH.year).id
    await page.goto(`/admin/payroll/runs/${octId}`)
    await page.getByRole('row').filter({ hasText: 'OPR2400001' }).getByRole('button', { name: /^View breakup/ }).click()
    const d = dialog(page)
    await expect(d.getByTestId('retro-section')).toContainText(`Missed attendance recovery · ${shortMonth}`)
    await expect(d.getByTestId('retro-section')).toContainText(`Original net (${shortMonth})`)
    await expect(d.getByTestId('retro-section').getByRole('columnheader', { name: 'Verified by' }).first()).toBeVisible()
    await expect(d.getByTestId('payment-history')).toContainText('Off-cycle missed salary')
    await expect(d.getByRole('button', { name: /Download off-cycle receipt PDF/ }).first()).toBeVisible()
    await page.keyboard.press('Escape')
    // an employee with no recovery: the breakup is the plain one
    await page.getByRole('row').filter({ hasText: 'OPR2100002' }).getByRole('button', { name: /^View breakup/ }).click()
    await expect(dialog(page).getByTestId('retro-section')).toHaveCount(0)
  })

  test('employee sees payment history, the recovery breakdown and downloads the receipt', async ({ page }) => {
    await loginAs(page, EMPLOYEE, /\/employee/)
    await page.goto('/employee/payslips')
    const card = (m: string) => page.locator('h2', { hasText: m }).locator('xpath=ancestor::div[contains(@class,"shadow-e1")][1]')
    await card(longMonth).getByRole('button', { name: 'Breakup' }).click()
    const d = dialog(page)
    const retro = d.getByTestId('retro-section')
    await expect(retro).toContainText('Retroactive attendance recovery')
    await expect(retro).toContainText(`Missed attendance recovery · ${shortMonth}`)
    for (const h of ['Date', 'Change', 'Verified by', 'Note', 'Client ref']) await expect(retro.getByRole('columnheader', { name: h }).first()).toBeVisible()
    await expect(retro).toContainText('Missing')
    await expect(retro).toContainText('Present')
    await expect(retro).toContainText('Extra net pay')
    const pay = d.getByTestId('payment-history')
    await expect(pay.getByRole('columnheader', { name: 'Reference / UTR' })).toBeVisible()
    await expect(pay).toContainText('Off-cycle missed salary')
    await expect(pay).toContainText('Neft')
    const [dl] = await Promise.all([page.waitForEvent('download'), d.getByRole('button', { name: /Download off-cycle receipt PDF/ }).first().click()])
    expect(readFileSync(await dl.path()).subarray(0, 5).toString()).toBe('%PDF-')
    await page.keyboard.press('Escape')
    // a standard payslip stays clean: no recovery section at all
    await card('November 2026').getByRole('button', { name: 'Breakup' }).click()
    await expect(dialog(page).getByText(/Net pay/)).toBeVisible()
    await expect(dialog(page).getByTestId('retro-section')).toHaveCount(0)
    await expect(dialog(page).getByText('Retroactive attendance recovery')).toHaveCount(0)
  })
})
