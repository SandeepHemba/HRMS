import { expect, test } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { loginAs, noHorizontalOverflow } from './helpers'

test.describe('supervisor & admin flows', () => {
  test('supervisor approval queue renders for the team', async ({ page }) => {
    await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/)
    await page.goto('/supervisor/approvals')
    await expect(page.getByRole('heading', { name: /Approvals/i }).first()).toBeVisible()
    await expect(page.getByRole('tab').first()).toBeVisible()
    await page.goto('/supervisor/team')
    await expect(page.getByRole('table')).toBeVisible()
  })

  test('admin payroll: preview a new run (nothing saved), open a locked run', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/payroll/runs')
    await page.getByRole('button', { name: 'New run' }).click()
    const d = page.getByRole('dialog')
    // the default period is never an already locked month
    const locked = await page.getByRole('row').filter({ hasText: /Locked|Paid/ }).allTextContents()
    const month = await d.getByLabel('Month').inputValue(); const year = await d.getByLabel('Year').inputValue()
    const label = `${['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December'][Number(month) - 1]} ${year}`
    const names = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
    const now = new Date()
    const isLocked = locked.some((t) => t.includes(label))
    // never a future month (API rejects it); only an already-locked month when the current month itself is locked
    expect(Number(year) * 12 + Number(month)).toBeLessThanOrEqual(now.getFullYear() * 12 + now.getMonth() + 1)
    if (isLocked) expect(label).toBe(`${names[now.getMonth()]} ${now.getFullYear()}`)
    else {
      await d.getByRole('button', { name: 'Preview' }).click()
      await expect(d.getByText(/step 2 of 2/)).toBeVisible()
      await d.getByRole('button', { name: 'Back' }).click()
    }
    await d.getByRole('button', { name: 'Cancel' }).click()
    await page.getByRole('link', { name: /Open /i }).first().click()
    await expect(page.getByText('Locked').first()).toBeVisible()
  })

  test('employee downloads a payslip PDF', async ({ page }) => {
    await loginAs(page, EMPLOYEE, /\/employee/)
    await page.goto('/employee/payslips')
    const [dl] = await Promise.all([page.waitForEvent('download'), page.getByRole('button', { name: 'PDF' }).first().click()])
    expect(dl.suggestedFilename()).toMatch(/payslip.*\.pdf$/i)
  })

  test('statutory reports download as CSV and a PDF', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/payroll/reports')
    const csv = page.getByRole('button', { name: 'CSV' }).first()
    await expect(csv).toBeVisible()
    const [d1] = await Promise.all([page.waitForEvent('download'), csv.click()])
    expect(d1.suggestedFilename()).toMatch(/\.csv$/i)
    await page.getByRole('tab', { name: /By financial year/ }).click()
    const pdf = page.getByRole('button', { name: 'PDF' }).first()
    await expect(pdf).toBeVisible()
    if (await pdf.isEnabled()) { const [d2] = await Promise.all([page.waitForEvent('download'), pdf.click()]); expect(d2.suggestedFilename()).toMatch(/\.pdf$/i) }
  })
})

test.describe('320px mobile', () => {
  test.use({ viewport: { width: 320, height: 700 } })

  test('drawer traps focus, Escape restores it, no horizontal overflow on key screens', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    const menu = page.getByRole('button', { name: 'Toggle navigation' })
    await menu.click()
    const nav = page.getByRole('navigation', { name: 'Main navigation' })
    await expect(nav).toBeVisible()
    for (let i = 0; i < 60; i++) {
      await page.keyboard.press('Tab')
      expect(await nav.evaluate((n) => n.contains(document.activeElement)), `focus stays in drawer (tab ${i})`).toBe(true)
    }
    await page.keyboard.press('Shift+Tab')
    expect(await nav.evaluate((n) => n.contains(document.activeElement))).toBe(true)
    await page.keyboard.press('Escape')
    await expect(menu).toBeFocused()
    for (const p of ['/admin', '/admin/employees', '/admin/payroll/runs', '/admin/inventory/masters', '/admin/payroll/reports']) {
      await page.goto(p)
      await page.waitForLoadState('networkidle')
      await noHorizontalOverflow(page)
    }
  })

  test('employee screens have no horizontal overflow at 320px', async ({ page }) => {
    await loginAs(page, EMPLOYEE, /\/employee/)
    for (const p of ['/employee', '/employee/leave', '/employee/payslips', '/employee/uniforms', '/employee/tickets']) {
      await page.goto(p)
      await page.waitForLoadState('networkidle')
      await noHorizontalOverflow(page)
    }
  })
})
