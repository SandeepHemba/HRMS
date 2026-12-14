import { expect, test } from '@playwright/test'
import { ADMIN } from './env'
import { adminApi, iso, type Api } from './fixtures'
import { loginAs } from './helpers'

/**
 * Full & Final settlement through the UI against the live stack. Each run adds its own leaving employee
 * (six years of service), because paying a settlement exits them for good.
 */
test.use({ actionTimeout: 15_000 })
test.setTimeout(180_000)

const STAMP = /\d{2}-\d{2}-\d{4} \d{2}:\d{2} [AP]M/
const dmy = (d: string) => d.split('-').reverse().join('-')

async function leaver(api: Api, lastDay: string) {
  const stamp = Date.now().toString(36)
  const ref = (await (await api.ctx.get('employees?q=OPR2400001', { headers: api.h })).json()).items[0]
  const made = await api.ctx.post('employees', { headers: api.h, data: { first_name: 'Fnf', last_name: `Leaver ${stamp}`, email: `fnf.${stamp}@betatex.example`, designation_id: ref.designation_id, shift_id: ref.shift_id, doj: '2020-01-06', role: 'EMPLOYEE' } })
  expect(made.status(), await made.text()).toBe(201)
  const e = await made.json()
  const pay = await api.ctx.post(`admin/payroll/employees/${e.id}/structure`, { headers: api.h, data: { effective_from: '2020-01-06', components: [{ head_code: 'BASIC', amount_paise: 3_000_000 }, { head_code: 'HRA' }, { head_code: 'SPL_ALLOW', amount_paise: 800_000 }] } })
  expect(pay.status(), await pay.text()).toBe(201)
  const exit = await api.ctx.post(`employees/${e.id}/status`, { headers: api.h, data: { status: 'EXITED', exit_date: lastDay, reason: 'Resigned to move city' } })
  expect(exit.ok(), await exit.text()).toBeTruthy()
  return { id: e.id as string, name: `Fnf Leaver ${stamp}` }
}

test('a leaving employee is settled: preview, edit, process, lock, pay, download', async ({ page }) => {
  const api = await adminApi()
  const today = new Date()
  const lastDay = iso(today)
  const who = await leaver(api, lastDay)

  await loginAs(page, ADMIN, /\/admin/)
  await page.goto('/admin/fnf')
  await expect(page.getByRole('heading', { name: 'Full & Final Settlement' })).toBeVisible()
  await page.getByRole('button', { name: `Start settlement for ${who.name}` }).click()

  const form = page.getByRole('dialog', { name: 'New full & final settlement' })
  await form.getByLabel('Notice days served').fill('10')
  await form.getByRole('button', { name: 'Preview' }).click()
  const preview = form.getByLabel('Preview', { exact: true })
  await expect(preview.getByText(dmy(lastDay))).toBeVisible()
  // six years and more of service: gratuity is due; 20 of 30 notice days are recovered
  await expect(preview.getByText(/years \(a final part year over 6 months counts\)/)).toBeVisible()
  await expect(preview.getByText('10 of 30 notice days served (20 short)')).toBeVisible()
  await form.getByRole('button', { name: 'Save draft' }).click()

  const drawer = page.getByRole('dialog', { name: 'Full & final settlement' })
  await expect(drawer.getByText('Draft', { exact: true })).toBeVisible()
  await expect(drawer.getByLabel('Net settlement')).toBeVisible()

  // HR overrides the gratuity
  await drawer.getByRole('button', { name: 'Edit' }).click()
  const edit = page.getByRole('dialog', { name: 'Edit settlement' })
  await edit.getByLabel('Gratuity override (₹)').fill('100000')
  await expect(edit.getByRole('button', { name: 'Save draft' })).toBeDisabled() // a reason is needed
  await edit.getByLabel('Gratuity override reason').fill('agreed in the offer letter')
  await edit.getByRole('button', { name: 'Save draft' }).click()
  await expect(drawer.getByText('Set by HR: agreed in the offer letter')).toBeVisible()

  const confirm = async (open: string, yes: string) => {
    await drawer.getByRole('button', { name: open, exact: true }).click()
    await page.getByRole('alertdialog').or(page.getByRole('dialog').last()).getByRole('button', { name: yes, exact: true }).click()
  }
  await confirm('Process', 'Process')
  await expect(drawer.getByText('Processed', { exact: true }).first()).toBeVisible()
  await expect(drawer.getByText(STAMP).first()).toBeVisible()
  await confirm('Lock', 'Lock')
  await expect(drawer.getByText('Locked', { exact: true }).first()).toBeVisible()

  await drawer.getByRole('button', { name: 'Mark paid' }).click()
  const paying = page.getByRole('dialog', { name: 'Mark settlement paid' })
  await expect(paying.getByRole('button', { name: 'Mark paid' })).toBeDisabled()
  await paying.getByLabel('Payment mode').selectOption('NEFT')
  await paying.getByLabel('Payment reference').fill('UTR-FNF-UI')
  await paying.getByRole('button', { name: 'Mark paid' }).click()
  await expect(drawer.getByText(`${dmy(lastDay)} · NEFT · UTR-FNF-UI`)).toBeVisible()
  await expect(drawer.getByText('Paid', { exact: true }).first()).toBeVisible()
  await expect(drawer.getByRole('button', { name: 'Edit' })).toHaveCount(0)

  const download = page.waitForEvent('download')
  await drawer.getByRole('button', { name: 'CSV' }).click()
  expect((await download).suggestedFilename()).toMatch(/^FNF-.+\.csv$/)
  await drawer.getByRole('button', { name: 'Statement (PDF)' }).click()
  await expect(page.locator('iframe[title="F&F statement"]')).toBeVisible()
  // the preview is a local copy: the presigned link itself is a download, which a frame cannot show
  await expect(page.locator('iframe[title="F&F statement"]')).toHaveAttribute('src', /^blob:/)
  await page.screenshot({ path: 'test-results/fnf-statement.png' })
})
