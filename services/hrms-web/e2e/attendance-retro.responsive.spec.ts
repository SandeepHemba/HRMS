import { expect, test, type Page } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { adminApi, ensureLockedRun } from './fixtures'
import { loginAs } from './helpers'
import { dialogProblems, go, layoutProblems } from './layout'

/**
 * Responsive matrix for the attendance-fallback and missed-salary screens: every new route and dialog at 320 / 375 / 768 / 1440px.
 * No horizontal overflow, no clipped text, no overlapping controls, dialogs inside the viewport.
 */
test.describe.configure({ mode: 'parallel' })
test.setTimeout(600_000)
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const WIDTHS = [320, 375, 768, 1440] as const
const height = (w: number) => (w >= 768 ? 900 : 700)
const dialog = (p: Page) => p.getByRole('dialog')

async function checkPage(page: Page, problems: string[], tag: string) {
  for (const p of await layoutProblems(page)) problems.push(`${tag}: ${p}`)
}
/** Opens a dialog with `open`, checks its layout, and closes it. */
async function checkDialog(page: Page, problems: string[], tag: string, open: () => Promise<unknown>) {
  await open()
  if (!(await dialog(page).first().isVisible().catch(() => false))) { problems.push(`${tag}: dialog did not open`); return }
  await page.waitForTimeout(350)
  for (const p of await dialogProblems(page)) problems.push(`${tag}: ${p}`)
  await page.keyboard.press('Escape')
  await expect(dialog(page)).toHaveCount(0)
  await page.waitForTimeout(250)
}

test('supervisor: team attendance and the mark-attendance dialog', async ({ page }) => {
  await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/)
  const problems: string[] = []
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: height(w) })
    await go(page, '/supervisor/attendance')
    await checkPage(page, problems, `supervisor ${w}px /supervisor/attendance`)
    await checkDialog(page, problems, `supervisor ${w}px mark attendance`, () => page.getByRole('button', { name: 'Mark attendance' }).click())
    // validation messages must not break the dialog either
    await page.getByRole('button', { name: 'Mark attendance' }).click()
    await dialog(page).getByRole('button', { name: 'Save' }).click()
    await page.waitForTimeout(300)
    for (const p of await dialogProblems(page)) problems.push(`supervisor ${w}px mark attendance (errors shown): ${p}`)
    await page.keyboard.press('Escape')
    // a verify dialog, when there is an unverified day to confirm
    const verify = page.getByRole('button', { name: /^Verify .* on / }).first()
    if (await verify.isVisible().catch(() => false)) await checkDialog(page, problems, `supervisor ${w}px verify`, () => verify.click())
  }
  expect(problems, problems.join('\n')).toEqual([])
})

test('admin: attendance override, bulk import (with preview) and missed-salary screens', async ({ page }) => {
  await loginAs(page, ADMIN, /\/admin/)
  const api = await adminApi()
  const runId = await ensureLockedRun(api)
  await api.ctx.dispose()
  const problems: string[] = []
  const csv = Buffer.from('employee_id,date,status,in_time,out_time,client_reference,remarks\nOPR2400001,2026-09-16,PRESENT,09:00,18:00,RESP-1,client sheet\nOPR2400001,2026-09-17,SOMETIMES,,,,\nOPR9999999,2026-09-16,PRESENT,,,,\n')
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: height(w) })
    const tag = (s: string) => `admin ${w}px ${s}`

    await go(page, '/admin/attendance')
    await checkPage(page, problems, tag('/admin/attendance'))
    await checkDialog(page, problems, tag('admin override'), () => page.getByRole('button', { name: 'Admin override' }).click())
    await page.getByRole('button', { name: 'Admin override' }).click()
    await dialog(page).getByRole('button', { name: 'Save' }).click()
    await page.waitForTimeout(300)
    for (const p of await dialogProblems(page)) problems.push(`${tag('admin override (errors shown)')}: ${p}`)
    await page.keyboard.press('Escape')

    await go(page, '/admin/attendance/import')
    await checkPage(page, problems, tag('/admin/attendance/import'))
    await page.getByTestId('attendance-file').setInputFiles({ name: 'client.csv', mimeType: 'text/csv', buffer: csv })
    await page.getByRole('button', { name: 'Preview import' }).click()
    await expect(page.getByTestId('import-summary')).toBeVisible()
    await page.waitForTimeout(300)
    await checkPage(page, problems, tag('/admin/attendance/import (preview with row errors)'))

    await go(page, '/admin/payroll/retro')
    await checkPage(page, problems, tag('/admin/payroll/retro'))
    // rows that could not be priced (no payslip in the source run) have their actions disabled
    const row = page.locator('[data-testid=retro-row][data-status=PENDING]').filter({ has: page.locator('button[aria-label^="Queue "]:not([disabled])') }).first()
    if (await row.isVisible().catch(() => false)) {
      await row.getByRole('button', { name: /^Show dates for/ }).click()
      await expect(page.getByTestId('retro-days').first()).toBeVisible()
      await page.waitForTimeout(300)
      await checkPage(page, problems, tag('/admin/payroll/retro (expanded dates)'))
      await row.getByRole('button', { name: /^Hide dates for/ }).click()
      await checkDialog(page, problems, tag('queue confirmation'), () => row.getByRole('button', { name: /^Queue .* for the next run/ }).click())
      await checkDialog(page, problems, tag('off-cycle payout'), () => row.getByRole('button', { name: /^Pay .* off-cycle/ }).click())
      await row.locator('label').first().click() // the visible box of the checkbox
      await page.waitForTimeout(200)
      await checkPage(page, problems, tag('/admin/payroll/retro (selection bar)'))
      await row.locator('label').first().click()
    } else problems.push(tag('/admin/payroll/retro: no pending adjustment to open'))

    await go(page, `/admin/payroll/runs/${runId}`)
    await checkPage(page, problems, tag('run detail'))
    const mark = page.getByRole('button', { name: 'Mark paid' })
    if (await mark.isVisible().catch(() => false)) await checkDialog(page, problems, tag('mark run paid'), () => mark.click())
    const breakup = page.getByRole('row').filter({ hasText: 'OPR2400001' }).getByRole('button', { name: /^View breakup/ })
    await checkDialog(page, problems, tag('payslip breakup (recovery + payments)'), () => breakup.click())
  }
  expect(problems, problems.join('\n')).toEqual([])
})

test('employee: payslip with recovery breakdown and payment history', async ({ page }) => {
  await loginAs(page, EMPLOYEE, /\/employee/)
  const problems: string[] = []
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: height(w) })
    await go(page, '/employee/payslips')
    await checkPage(page, problems, `employee ${w}px /employee/payslips`)
    const card = page.locator('h2', { hasText: 'October 2026' }).locator('xpath=ancestor::div[contains(@class,"shadow-e1")][1]')
    await checkDialog(page, problems, `employee ${w}px payslip breakup (recovery + payments)`, async () => {
      await card.getByRole('button', { name: 'Breakup' }).click()
      await expect(dialog(page).getByTestId('retro-section')).toBeVisible()
    })
  }
  expect(problems, problems.join('\n')).toEqual([])
})
