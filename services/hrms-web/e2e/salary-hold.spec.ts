import { expect, test, type Page } from '@playwright/test'
import { ADMIN } from './env'
import { adminApi, type Api } from './fixtures'
import { loginAs } from './helpers'

/**
 * Hold Salary through the UI against the live stack: hold, remove, bank advice, release. It uses up one
 * unused pay month of 2025 per run of the suite and leaves that run PAID, so no run stays open. Recent
 * months are left alone: the attendance specs need one without a payroll run.
 */
test.describe.configure({ mode: 'serial' })
test.use({ actionTimeout: 15_000 })

const dialog = (p: Page) => p.getByRole('dialog').last()
const pause = (p: Page) => p.waitForTimeout(600)

let api: Api
test.beforeAll(async () => { api = await adminApi() })
test.afterAll(async () => { await api.ctx.dispose() })

interface Item { id: string; emp_code: string; employee_name: string; net_paise: number; payout_status: string }

const call = async (method: 'get' | 'post', path: string, data?: unknown) => {
  const res = await api.ctx[method](`admin/payroll/${path}`, { headers: api.h, ...(data ? { data } : {}) })
  expect(res.ok(), `${method} ${path} -> ${res.status()} ${await res.text()}`).toBeTruthy()
  return res
}

/** A DRAFT run of the latest month of 2025 that has none yet; null when all are used. */
async function newRun() {
  const taken = new Set(((await (await call('get', 'runs')).json()).items as { pay_month: number; pay_year: number }[]).map((r) => `${r.pay_year}-${r.pay_month}`))
  for (const year of [2025, 2023, 2022]) { // each test run uses up one month
    for (let month = 12; month >= 1; month--) {
      if (taken.has(`${year}-${month}`)) continue
      const res = await api.ctx.post('admin/payroll/runs', { headers: api.h, data: { month, year } })
      if (res.ok()) return (await res.json()).run.id as string
    }
  }
  return null
}

/** The first payslips of the run, leaving out anyone with a full-and-final settlement (their pay goes there), each given a one-off allowance so that there is certainly something to pay. */
async function paidPeople(run: string) {
  const items = async () => (await (await call('get', `runs/${run}`)).json()).items as Item[]
  const fnf = await (await api.ctx.get('admin/fnf?page_size=100', { headers: api.h })).json()
  const leaving = new Set((fnf.items as { employee_id: string }[]).map((f) => f.employee_id))
  const staying = ((await items()) as (Item & { employee_id: string })[]).filter((i) => !leaving.has(i.employee_id))
  const ids = staying.slice(0, 4).map((i) => i.employee_id)
  for (const employee_id of ids) await call('post', `runs/${run}/overrides`, { employee_id, line_type: 'EARNING', label: 'E2E allowance', amount_paise: 500_000, note: 'hold salary test' })
  return ((await items()) as (Item & { employee_id: string })[]).filter((i) => i.net_paise > 0 && !leaving.has(i.employee_id))
}

test('a held salary stays out of the bank advice and can be released', async ({ page }) => {
  const found = await newRun()
  test.skip(!found, 'every pay month of the years used here already has a run')
  const id = found!
  const items = await paidPeople(id)
  expect(items.length).toBeGreaterThanOrEqual(2)
  const [first, second] = items
  const row = (i: Item) => page.getByRole('row').filter({ hasText: i.emp_code })
  const advice = async () => (await call('get', `runs/${id}/export/bank-advice?format=csv`)).text()

  await loginAs(page, ADMIN, /\/admin/)
  await page.goto(`/admin/payroll/runs/${id}`)

  // hold from the table; the reason is required and shows on the badge
  const hold = async (i: Item, reason: string) => {
    await row(i).getByRole('button', { name: `Hold Salary for ${i.employee_name}` }).click()
    await dialog(page).getByRole('button', { name: 'Hold Salary' }).click()
    await expect(dialog(page).getByText('Give the reason')).toBeVisible()
    await dialog(page).getByLabel('Reason').fill(reason)
    await pause(page)
    await dialog(page).getByRole('button', { name: 'Hold Salary' }).click()
    await expect(row(i).getByText('On Hold')).toBeVisible()
    await expect(row(i).getByTitle(reason)).toBeVisible()
  }
  await hold(first, 'bank account under review')
  await expect(page.getByText('On hold (1)')).toBeVisible()

  // remove it from the payslip drawer, then hold again
  await row(first).getByRole('button', { name: `View breakup for ${first.employee_name}` }).click()
  const drawer = page.getByRole('dialog').first()
  await expect(drawer.getByText('Reason: bank account under review')).toBeVisible()
  await drawer.getByRole('button', { name: 'Release Hold' }).click()
  await dialog(page).getByRole('button', { name: 'Release Hold' }).click()
  await expect(page.getByText('Hold removed')).toBeVisible()
  await expect(drawer.getByRole('button', { name: 'Hold Salary' })).toBeVisible()
  await drawer.getByRole('button', { name: 'Close' }).click()
  await expect(row(first).getByText('Payable')).toBeVisible()
  await hold(first, 'bank account under review')
  await hold(second, 'clearance pending')

  await call('post', `runs/${id}/process`, {})
  const file = await advice()
  expect(file).not.toContain(first.emp_code)
  expect(file).not.toContain(second.emp_code)
  await call('post', `runs/${id}/lock`, {})
  await call('post', `runs/${id}/mark-paid`, {})
  await page.reload()

  // paid run: one is paid on its own, the other goes with the next run
  await row(first).getByRole('button', { name: `Release Hold for ${first.employee_name}` }).click()
  await dialog(page).getByRole('button', { name: 'Pay now' }).click()
  const pay = dialog(page)
  await pay.getByLabel('Payment mode').selectOption('NEFT')
  await pay.getByLabel('Reference / UTR').fill(`UTR-HOLD-${Date.now()}`)
  await pay.getByRole('button', { name: 'Release and mark paid' }).click()
  await expect(row(first).getByText('Released')).toBeVisible()
  await expect(row(first).getByLabel('Released: Paid separately')).toBeVisible()

  await row(second).getByRole('button', { name: `Release Hold for ${second.employee_name}` }).click()
  await dialog(page).getByRole('button', { name: 'Add to next payroll run' }).click()
  await expect(row(second).getByLabel('Released: Goes with the next run')).toBeVisible()
  await expect(page.getByText(/^On hold \(/)).toHaveCount(0)
  await expect(row(second).getByRole('button', { name: /Release Hold|Hold Salary/ })).toHaveCount(0)
})
