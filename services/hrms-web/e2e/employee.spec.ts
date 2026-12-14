import { expect, test } from '@playwright/test'
import { EMPLOYEE } from './env'
import { loginAs } from './helpers'

test.describe.configure({ mode: 'serial' })
const dialog = (p: import('@playwright/test').Page) => p.getByRole('dialog')

test.describe('employee core flows', () => {
  test.beforeEach(async ({ page }) => { await loginAs(page, EMPLOYEE, /\/employee/) })

  test('check in / check out with mocked geolocation', async ({ page }) => {
    await page.goto('/employee')
    const out = page.getByRole('button', { name: 'Check out' })
    const inn = page.getByRole('button', { name: 'Check in' })
    await expect(out.or(inn)).toBeVisible()
    if (await out.isVisible()) { await out.click(); await expect(inn).toBeVisible() }
    await expect(page.getByText(/Location is recorded/)).toBeVisible()
    await inn.click()
    await expect(out).toBeVisible()
    const since = page.getByText(/^Since \d/)
    await expect(since).toBeVisible()
    await page.waitForTimeout(600) // past the buttons' 500 ms double-click guard
    await out.click()
    await expect(inn).toBeVisible()
    // second session: "Since" must show the new session's start, not the first one's
    await page.waitForTimeout(600) // past the buttons' 500 ms double-click guard
    await inn.click()
    await expect(out).toBeVisible()
    await expect(page.getByText(/^Since \d{2}:\d{2}/)).toBeVisible()
    await expect(page.getByText(/^00:00:\d\d$/)).toBeVisible() // elapsed restarts with the new session
    await page.waitForTimeout(600) // past the buttons' 500 ms double-click guard
    await out.click()
    await expect(inn).toBeVisible()
  })

  test('apply for leave (balance shown in dropdown) and cancel it', async ({ page }) => {
    await page.goto('/employee/leave')
    await page.getByRole('button', { name: 'Apply for leave' }).click()
    const d = dialog(page)
    const typeSel = d.getByLabel('Leave type')
    await expect.poll(async () => (await typeSel.locator('option').allTextContents()).some((o) => /\(\d+(\.\d+)? days? available\)/.test(o))).toBe(true)
    const opts = await typeSel.locator('option').all()
    for (const [i, o] of opts.entries()) { const m = /\((\d+(?:\.\d+)?) days? available\)/.exec((await o.textContent()) ?? ''); if (m && Number(m[1]) >= 1) { await typeSel.selectOption({ index: i }); break } }
    // random weekdays later this calendar year (balances are per year); retry on overlap with existing leave
    const now = new Date(); const left = Math.max(2, Math.floor((new Date(now.getFullYear(), 11, 31).getTime() - now.getTime()) / 864e5) - 1)
    let applied = false
    for (let attempt = 0; attempt < 20 && !applied; attempt++) {
      const day = new Date(now.getTime() + (1 + Math.floor(Math.random() * left)) * 864e5)
      if ([0, 6].includes(day.getDay())) continue
      await d.getByLabel('From').fill(day.toISOString().slice(0, 10))
      await d.getByLabel('Reason').fill('E2E leave')
      const apply = d.getByRole('button', { name: 'Apply', exact: true })
      if (!(await apply.isEnabled().catch(() => false))) { await page.waitForTimeout(800); if (!(await apply.isEnabled())) continue }
      const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/leave') && r.request().method() === 'POST'), apply.click()])
      applied = resp.status() < 300
      if (!applied) await page.waitForTimeout(600) // the button ignores a second click within 500 ms
    }
    expect(applied, 'a free weekday was found and leave applied').toBe(true)
    await expect(page.getByText('Leave applied')).toBeVisible()
    const row = page.getByRole('row', { name: /Pending/i }).first()
    await row.getByRole('button', { name: 'Cancel' }).click()
    await dialog(page).getByRole('button', { name: 'Cancel leave' }).click()
    await expect(page.getByText('Leave cancelled')).toBeVisible()
  })

  test('tax declaration saves and the metro checkbox is labelled', async ({ page }) => {
    await page.goto('/employee/payslips')
    await page.getByRole('tab', { name: /Annual statement/ }).isVisible()
    await page.goto('/employee/salary')
    const metro = page.getByRole('checkbox', { name: 'Metro city (50% HRA exemption)' })
    await metro.scrollIntoViewIfNeeded()
    await expect(metro).toBeVisible()
    await page.getByRole('button', { name: 'Submit declaration' }).click()
    await expect(page.getByText('Declaration submitted for verification')).toBeVisible()
  })

  test('loan application', async ({ page }) => {
    await page.goto('/employee/loans')
    await page.getByRole('button', { name: 'Apply', exact: true }).first().click()
    const d = dialog(page)
    const type = d.getByLabel('Type')
    await expect.poll(() => type.locator('option').count()).toBeGreaterThan(1)
    await type.selectOption({ index: 1 })
    await d.getByLabel('Amount (₹)').fill('6000')
    await d.getByLabel('Tenure (months)').fill('3')
    await d.getByLabel('Reason').fill('E2E loan')
    const [resp] = await Promise.all([page.waitForResponse((r) => r.request().method() === 'POST' && /loan/.test(r.url())), d.getByRole('button', { name: 'Submit' }).click()])
    // one open application / running balance per loan type: a repeat run hits the (correct) 409 rule and must surface it
    if (resp.status() === 409) await expect(page.getByText(/already exists/i).first()).toBeVisible()
    else { expect(resp.status(), await resp.text()).toBeLessThan(300); await expect(page.getByText('Application submitted')).toBeVisible() }
  })

  test('per-km expense claim', async ({ page }) => {
    await page.goto('/employee/expenses')
    await page.getByRole('button', { name: 'New claim' }).click()
    const d = dialog(page)
    await d.getByLabel('Title').fill('E2E field visit')
    const type = d.getByLabel('Expense type')
    await expect.poll(() => type.locator('option').count()).toBeGreaterThan(1)
    const idx = (await type.locator('option').allTextContents()).findIndex((t) => /travel|km/i.test(t))
    await type.selectOption({ index: Math.max(idx, 1) })
    await d.getByLabel('Distance (km)').fill('12.5')
    await d.getByLabel('Description').fill('Dealer visit')
    await d.getByRole('button', { name: 'Save draft' }).click()
    await expect(page.getByText(/Draft saved/)).toBeVisible()
  })

  test('uniform sizes and replacement request', async ({ page }) => {
    await page.goto('/employee/uniforms')
    const replace = page.getByRole('button', { name: 'Replace', exact: true }).first()
    if (await replace.count()) {
      await replace.click()
      const d = dialog(page)
      await d.getByLabel('Note').fill('E2E worn out')
      const [resp] = await Promise.all([page.waitForResponse((r) => r.url().includes('/my-replacement-requests') && r.request().method() === 'POST'), d.getByRole('button', { name: 'Send request' }).click()])
      // an earlier run leaves a request open for this item, and only one may be open at a time
      if (resp.status() === 409) await page.keyboard.press('Escape')
      else await expect(page.getByText('Replacement request sent')).toBeVisible()
    }
    await page.getByRole('tab', { name: 'Sizes' }).click()
    await page.getByRole('button', { name: 'Save sizes' }).click()
    await expect(page.getByText('Sizes saved')).toBeVisible()
  })

  test('HR ticket creation', async ({ page }) => {
    await page.goto('/employee/tickets')
    await page.getByRole('button', { name: 'Raise' }).click()
    const d = dialog(page)
    await d.getByLabel('Category').selectOption({ index: 1 })
    await d.getByLabel('Subject').fill('E2E ticket')
    await d.getByLabel('Describe the issue').fill('Created by the automated browser suite.')
    await d.getByRole('button', { name: 'Submit' }).click()
    await expect(page.getByText(/Ticket TKT-\d+ raised/)).toBeVisible()
  })
})
