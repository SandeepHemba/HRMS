import { expect, test, type Page } from '@playwright/test'
import { ADMIN } from './env'
import { adminApi, type Api } from './fixtures'
import { loginAs } from './helpers'

/**
 * Payslips e-mailed from a paid run, checked in MailHog. Each run of the spec pays its own past month.
 */
test.use({ actionTimeout: 15_000 })
test.setTimeout(240_000)

const MAIL = process.env.E2E_MAILHOG ?? 'http://127.0.0.1:8025'
const STAMP = /\d{2}-\d{2}-\d{4} \d{2}:\d{2} [AP]M/

interface Row { item_id: string; emp_code: string; employee_name: string; email: string; status: string; payout_status: string }
interface View { recipients: number; on_hold: number; sent: number; items: Row[] }

/** Past years to make the run in, tried in order: each test run uses up one month. */
const YEARS = [2024, 2023, 2022]

/** A paid run with one salary held; null when every month of YEARS is taken. */
async function paidRun(api: Api) {
  const base = 'admin/payroll/runs'
  const runs = (await (await api.ctx.get(base, { headers: api.h })).json()).items as { id: string; pay_month: number; pay_year: number; status: string }[]
  const taken = new Set(runs.map((r) => `${r.pay_year}-${r.pay_month}`))
  const draft = runs.find((r) => YEARS.includes(r.pay_year) && r.status === 'DRAFT') // left by an interrupted run of this spec
  let id = draft?.id
  let month = draft?.pay_month ?? 0, year = draft?.pay_year ?? 0
  for (const y of YEARS) {
    for (let m = 12; m >= 1 && !id; m--) {
      if (taken.has(`${y}-${m}`)) continue
      const made = await api.ctx.post(base, { headers: api.h, data: { month: m, year: y } })
      if (made.ok()) { id = (await made.json()).run.id as string; month = m; year = y }
    }
  }
  if (!id) return null
  const step = async (path: string, data: unknown = {}) => {
    const r = await api.ctx.post(`${base}/${id}/${path}`, { headers: api.h, data })
    expect(r.ok(), `${path}: ${await r.text()}`).toBeTruthy()
  }
  const items = (await (await api.ctx.get(`${base}/${id}`, { headers: api.h })).json()).items as { id: string; employee_id: string; emp_code: string; payout_status: string }[]
  const held = items.find((i) => i.payout_status === 'ON_HOLD') ?? items[items.length - 1]
  if (held.payout_status !== 'ON_HOLD') await step(`items/${held.id}/hold`, { reason: 'e2e: not to be mailed' })
  // a one-off allowance, so that there is certainly something paid (and a payment date to quote)
  const paid = items.filter((i) => i.emp_code !== held.emp_code).slice(0, 4)
  for (const i of paid) await step('overrides', { employee_id: i.employee_id, line_type: 'EARNING', label: 'E2E allowance', amount_paise: 500_000, note: 'payslip mail test' })
  await step('process')
  await step('lock')
  await step('mark-paid')
  return { id, month, year, held: held.emp_code, paid: paid.map((i) => i.emp_code) }
}

const mailsTo = async (page: Page, email: string) => (await (await page.request.get(`${MAIL}/api/v2/search?kind=to&query=${encodeURIComponent(email)}&limit=50`)).json()).items as { Raw: { Data: string } }[]

test('payslips of a paid run are e-mailed, badged and failed ones offered again', async ({ page }) => {
  const api = await adminApi()
  const run = await paidRun(api)
  test.skip(!run, 'every pay month of the years used here already has a run')
  const { id, month, year, held, paid } = run!
  const status = async () => (await (await api.ctx.get(`admin/payroll/runs/${id}/dispatch`, { headers: api.h })).json()) as View
  const before = await status()
  expect(before.recipients).toBeGreaterThan(0)
  expect(before.on_hold).toBe(1)
  const first = before.items.find((i) => paid.includes(i.emp_code) && i.email)!

  await loginAs(page, ADMIN, /\/admin/)
  await page.goto(`/admin/payroll/runs/${id}`)
  const row = (code: string) => page.getByRole('row').filter({ hasText: code })
  await expect(row(first.emp_code).getByText('Not Sent')).toBeVisible()
  await page.getByRole('button', { name: 'Send Payslips via Email' }).click()
  const modal = page.getByRole('dialog', { name: 'Send payslips by e-mail?' })
  await expect(modal.getByText(`${before.recipients} employee`)).toBeVisible()
  await expect(modal.getByText('1 on hold, excluded')).toBeVisible()
  await modal.getByRole('button', { name: new RegExp(`^Send ${before.recipients} e-mail`) }).click()

  await expect(row(first.emp_code).getByText('Sent', { exact: true })).toBeVisible({ timeout: 60_000 })
  await expect(row(first.emp_code).getByText(STAMP)).toBeVisible()
  await expect.poll(async () => (await status()).sent, { timeout: 90_000 }).toBe(before.recipients)
  await expect(page.getByRole('button', { name: 'Send Payslips via Email' })).toBeDisabled()

  const file = `-${year}-${String(month).padStart(2, '0')}.pdf`
  const mine = (await mailsTo(page, first.email)).filter((m) => m.Raw.Data.includes(`payslip-${first.emp_code}${file}`))
  expect(mine).toHaveLength(1)
  const raw = mine[0].Raw.Data.replace(/=\r?\n/g, '') // quoted-printable soft breaks
  expect(raw).toContain('application/pdf')
  expect(raw).toContain('/employee/payslips')
  expect(raw).toMatch(/Salary paid on: \d{2}-\d{2}-\d{4}/)
  const heldRow = before.items.find((i) => i.emp_code === held)!
  if (heldRow.email) expect((await mailsTo(page, heldRow.email)).filter((m) => m.Raw.Data.includes(`payslip-${held}${file}`))).toHaveLength(0)

  // a failed send (stubbed: MailHog accepts everything; the real retry is covered by the Go integration test)
  const after = await status()
  const failed = { ...after, failed: 1, recipients: 1, sent: after.sent - 1, items: after.items.map((i) => (i.emp_code === first.emp_code ? { ...i, status: 'FAILED', sent_at: null, error: 'smtp: rcpt: 550 mailbox unavailable' } : i)) }
  let asked: unknown
  await page.route(`**/runs/${id}/dispatch`, (r) => r.fulfill({ json: failed }))
  await page.route(`**/runs/${id}/dispatch-payslips`, (r) => { asked = r.request().postDataJSON(); return r.fulfill({ status: 202, json: after }) })
  await page.reload()
  await expect(row(first.emp_code).getByLabel(/^Failed: smtp: rcpt: 550/)).toBeVisible()
  await page.getByRole('button', { name: 'Resend Failed (1)' }).click()
  await page.getByRole('dialog', { name: 'Resend failed payslips?' }).getByRole('button', { name: 'Send 1 e-mail' }).click()
  await expect.poll(() => asked).toEqual({ only_failed: true })
})
