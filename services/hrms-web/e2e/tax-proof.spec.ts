import { expect, test, type Page } from '@playwright/test'
import { ADMIN, EMPLOYEE } from './env'
import { adminApi } from './fixtures'
import { loginAs } from './helpers'

/**
 * Tax proof upload and HR review through the UI against the live stack. It redeclares the test employee's
 * Section 80D (a new amount each run, so that section is open again) and leaves actual-proof mode off.
 */
test.use({ actionTimeout: 15_000 })
test.setTimeout(240_000) // several waits for the 15-second auto-refresh

const pause = (p: Page) => p.waitForTimeout(600)
const pdf = Buffer.from('%PDF-1.4\n% mediclaim receipt\n%%EOF\n')
const STAMP = /\d{2}-\d{2}-\d{4} \d{2}:\d{2} [AP]M/

test('a proof is uploaded, rejected, replaced and approved', async ({ browser }) => {
  const amount = 10_000 + (Math.floor(Date.now() / 1000) % 9000)
  const mine = await (await browser.newContext()).newPage()
  await loginAs(mine, EMPLOYEE, /\/employee/)
  await mine.goto('/employee/salary')
  await expect(mine.getByRole('button', { name: 'Submit declaration' })).toBeVisible()
  await mine.getByLabel('Tax regime').selectOption('OLD')
  await mine.getByLabel('Section 80D (₹)').fill(String(amount))
  await mine.getByRole('button', { name: 'Submit declaration' }).click()

  const own = mine.getByRole('region', { name: 'Section 80D' })
  await expect(own.getByText('Pending', { exact: true })).toBeVisible()
  const upload = async (name: string) => {
    await own.getByLabel('Upload proof for Section 80D').setInputFiles({ name, mimeType: 'application/pdf', buffer: pdf })
    await expect(own.getByRole('button', { name: `Download ${name}` }).first()).toBeVisible()
  }
  // files of earlier runs stay on the section, and it takes at most 10
  const old = own.getByRole('button', { name: /^Remove / })
  for (let n = await old.count(); n > 0; n--) {
    await old.first().click()
    await expect(old).toHaveCount(n - 1)
  }
  const first = `mediclaim-${amount}.pdf`
  await upload(first)
  await own.getByRole('button', { name: `Preview ${first}` }).first().click()
  await expect(own.locator('iframe')).toBeVisible()
  const download = mine.waitForEvent('download')
  await own.getByRole('button', { name: `Download ${first}` }).first().click()
  expect((await download).suggestedFilename()).toBe(first)

  // HR opens the declaration and rejects with a reason
  const hr = await (await browser.newContext()).newPage()
  await loginAs(hr, ADMIN, /\/admin/)
  await hr.goto('/admin/payroll/tds')
  const api = await adminApi()
  const list = (await (await api.ctx.get('admin/payroll/tds-declarations', { headers: api.h })).json()).items as { emp_code: string; employee_name: string }[]
  const name = list.find((d) => d.emp_code === EMPLOYEE.id)!.employee_name
  await hr.getByRole('button', { name: `Review ${name}` }).click()
  const theirs = hr.getByRole('dialog').getByRole('region', { name: 'Section 80D' })
  await theirs.getByRole('button', { name: `Preview ${first}` }).first().click()
  await expect(theirs.locator('iframe')).toBeVisible()
  await expect(theirs.getByRole('button', { name: 'Reject' })).toBeDisabled()
  await theirs.getByLabel('Remarks').fill('the receipt is not stamped')
  await theirs.getByRole('button', { name: 'Reject' }).click()
  await expect(theirs.getByText('Rejected', { exact: true })).toBeVisible()
  await expect(theirs.getByText(STAMP).last()).toBeVisible()

  // the employee's screen refreshes by itself
  await expect(own.getByText('HR remarks: the receipt is not stamped')).toBeVisible({ timeout: 30_000 })
  await expect(own.getByText('Rejected', { exact: true })).toBeVisible()
  const second = `stamped-${amount}.pdf`
  await upload(second)
  await expect(own.getByText('Pending', { exact: true })).toBeVisible()

  // and so does HR's
  await expect(theirs.getByRole('button', { name: `Download ${second}` })).toBeVisible({ timeout: 30_000 })
  await theirs.getByLabel('Approved amount (₹)').fill(String(amount - 500))
  await theirs.getByLabel('Remarks').fill('approved as per receipt')
  await pause(hr)
  await theirs.getByRole('button', { name: 'Approve' }).click()
  await expect(theirs.getByText('Approved', { exact: true })).toBeVisible()

  await expect(own.getByText('Approved', { exact: true })).toBeVisible({ timeout: 30_000 })
  await expect(own.getByText(STAMP).last()).toBeVisible()
  await expect(own.getByLabel('Upload proof for Section 80D')).toHaveCount(0)

  // actual-proof mode is a setting on the review screen
  await hr.getByRole('button', { name: 'Close', exact: true }).last().click()
  const mode = hr.getByLabel('Actual-proof mode')
  await mode.selectOption('ON')
  await expect(mine.getByText('Actual-proof mode is on')).toBeVisible({ timeout: 30_000 })
  await mode.selectOption('OFF')
  await expect(mine.getByText('Actual-proof mode is on')).toBeHidden({ timeout: 30_000 })
  await api.ctx.dispose()
})
