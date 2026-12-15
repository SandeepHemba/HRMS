import { expect, test } from '@playwright/test'
import { ADMIN, EMPLOYEE } from './env'
import { adminApi, employeeId } from './fixtures'
import { loginAs } from './helpers'

/**
 * Transfer & promotion history on the employee profile: the admin records a transfer and a promotion through the dialog,
 * the timeline lists them newest first with DD-MM-YYYY dates and a 12-hour record time, and the employee sees the same on their own profile.
 * Restores the employee's department and designation afterwards (the history rows themselves are permanent by design).
 */
test.setTimeout(240_000)
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const STAMP = Date.now().toString(36).slice(-5).toUpperCase()
let original: Record<string, unknown> = {}
let empId = ''
const created: { dept?: string; desg?: string } = {}

test.describe.serial('transfer and promotion history', () => {
  test.beforeAll(async () => {
    const a = await adminApi()
    empId = await employeeId(a, EMPLOYEE.id)
    original = await (await a.ctx.get(`employees/${empId}`, { headers: a.h })).json()
    const dept = await a.ctx.post('org/departments', { headers: a.h, data: { code: `T${STAMP}`, name: `E2E Dept ${STAMP}` } })
    const desg = await a.ctx.post('org/designations', { headers: a.h, data: { code: `P${STAMP}`, name: `E2E Grade ${STAMP}`, id_prefix: 'E2E' } })
    expect(dept.status(), await dept.text()).toBe(201)
    expect(desg.status(), await desg.text()).toBe(201)
    created.dept = (await dept.json()).id
    created.desg = (await desg.json()).id
  })

  test('admin records a transfer and a promotion', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto(`/admin/employees/${empId}`)
    await expect(page.getByText('Transfer & Promotion History')).toBeVisible()
    await page.waitForLoadState('networkidle')
    const before = await page.getByTestId('movement').count() // earlier runs leave rows behind: history is permanent

    // transfer: department only
    await page.getByRole('button', { name: 'Record Transfer / Promotion' }).click()
    let dlg = page.getByRole('dialog')
    // nothing chosen: refused
    await dlg.getByLabel(/^Remarks/).fill('Nothing chosen')
    await dlg.getByRole('button', { name: 'Record' }).click()
    await expect(dlg.getByText('Choose at least one thing that changes')).toBeVisible()
    await dlg.getByLabel(/^New department/).selectOption({ label: `E2E Dept ${STAMP}` })
    await dlg.getByLabel(/^Remarks/).fill('Moved for the E2E transfer')
    await page.waitForTimeout(600) // the dialog re-flows when the error message clears
    await dlg.getByRole('button', { name: 'Record' }).click()
    await expect(dlg).toHaveCount(0)
    await expect(page.getByTestId('movement').first()).toContainText('Transfer')
    await expect(page.getByTestId('movement').first()).toContainText(`E2E Dept ${STAMP}`)

    // promotion: designation only
    await page.getByRole('button', { name: 'Record Transfer / Promotion' }).click()
    dlg = page.getByRole('dialog')
    await dlg.getByLabel(/^New designation/).selectOption({ label: `E2E Grade ${STAMP}` })
    await dlg.getByLabel(/^Remarks/).fill('Promoted in the E2E run')
    await dlg.getByRole('button', { name: 'Record' }).click()
    await expect(dlg).toHaveCount(0)

    const items = page.getByTestId('movement')
    await expect(items).toHaveCount(before + 2)
    const texts = await items.allTextContents()
    expect(texts.some((t) => t.includes('Promotion') && t.includes(`E2E Grade ${STAMP}`) && t.includes('Promoted in the E2E run'))).toBe(true)
    expect(texts.some((t) => t.includes('Transfer') && t.includes('Moved for the E2E transfer'))).toBe(true)
    for (const t of texts) {
      expect(t).toMatch(/\b\d{2}-\d{2}-\d{4}\b/) // effective date
      expect(t).toMatch(/\b\d{2}:\d{2} (AM|PM)\b/) // recorded-at, 12-hour
    }
  })

  test('the history is chronological and the employee sees it on their own profile', async ({ page }) => {
    const a = await adminApi()
    const j = await (await a.ctx.get(`employees/${empId}/transfers`, { headers: a.h })).json()
    const dates = (j.items as { effective_date: string }[]).map((m) => m.effective_date)
    expect([...dates].sort().reverse()).toEqual(dates)

    await loginAs(page, EMPLOYEE, /\/employee/)
    await page.goto('/employee/profile')
    await expect(page.getByText('Transfer & Promotion History')).toBeVisible()
    await expect(page.getByTestId('movement').first()).toBeVisible()
    await expect(page.getByRole('button', { name: 'Record Transfer / Promotion' })).toHaveCount(0)
  })

  test.afterAll(async () => {
    const a = await adminApi()
    const k = (n: string) => (original[n] as string | undefined) || null
    await a.ctx.put(`employees/${empId}`, { headers: a.h, data: {
      first_name: original.first_name, last_name: original.last_name, gender: k('gender'), dob: k('dob'), email: k('email'), mobile: k('mobile'),
      designation_id: original.designation_id, department_id: k('department_id'), location_id: k('location_id'), project_id: k('project_id'), shift_id: k('shift_id'),
      supervisor_id: k('supervisor_id'), doj: original.doj, role: original.role } })
    if (created.dept) await a.ctx.put(`org/departments/${created.dept}`, { headers: a.h, data: { code: `T${STAMP}`, name: `E2E Dept ${STAMP}`, active: false } })
    if (created.desg) await a.ctx.put(`org/designations/${created.desg}`, { headers: a.h, data: { code: `P${STAMP}`, name: `E2E Grade ${STAMP}`, id_prefix: 'E2E', active: false } })
  })
})
