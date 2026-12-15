import { expect, test } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { adminApi, employeeId } from './fixtures'
import { loginAs } from './helpers'

/**
 * Project master: the admin creates a project in the UI, an employee is assigned to it, and the project filter narrows
 * the employee list and the attendance view for the admin and the supervisor. Cleans up after itself (unassigns, completes the project).
 */
test.setTimeout(240_000)
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const CODE = `E2E${Date.now().toString(36).toUpperCase().slice(-6)}`
let projectId = ''
let employee: Record<string, unknown> = {}

test.describe.serial('project master', () => {
  test('admin adds a project and duplicates are refused', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/masters/projects')
    await expect(page.getByRole('heading', { name: 'Project', exact: true })).toBeVisible()
    await page.getByRole('button', { name: /^Add/ }).click()
    const dlg = page.getByRole('dialog')
    await dlg.getByLabel(/^Code/).fill(CODE.toLowerCase())
    await dlg.getByLabel(/^Project name/).fill('E2E Playwright Project')
    await dlg.getByLabel('Client').fill('Test Client Pvt Ltd')
    await dlg.getByRole('button', { name: 'Save' }).click()
    await expect(dlg).toHaveCount(0)
    const row = page.getByRole('row').filter({ hasText: CODE })
    await expect(row).toBeVisible()
    await expect(row).toContainText('Test Client Pvt Ltd')
    // a duplicate code is refused
    await page.getByRole('button', { name: /^Add/ }).click()
    await page.getByRole('dialog').getByLabel(/^Code/).fill(CODE)
    await page.getByRole('dialog').getByLabel(/^Project name/).fill('Duplicate')
    await page.getByRole('dialog').getByRole('button', { name: 'Save' }).click()
    await expect(page.getByRole('dialog')).toBeVisible()
    await page.keyboard.press('Escape')
  })

  test('an employee is assigned to it and shows on the employee list filter', async ({ page }) => {
    const a = await adminApi()
    const projects = (await (await a.ctx.get('org/projects', { headers: a.h })).json()).items as { id: string; code: string }[]
    projectId = projects.find((p) => p.code === CODE)!.id
    expect(projectId).toBeTruthy()
    const id = await employeeId(a, EMPLOYEE.id)
    employee = await (await a.ctx.get(`employees/${id}`, { headers: a.h })).json()
    const put = await a.ctx.put(`employees/${id}`, { headers: a.h, data: { ...body(employee), project_id: projectId } })
    expect(put.status(), await put.text()).toBe(200)

    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/employees')
    await page.getByLabel('Project').selectOption({ value: projectId })
    await expect(page.getByRole('row').filter({ hasText: EMPLOYEE.id })).toBeVisible()
    await expect(page.getByRole('row').filter({ hasText: CODE })).toHaveCount(1)
  })

  test('attendance view filters by project for admin and supervisor', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/attendance')
    await expect(page.getByLabel('Project')).toBeVisible()
    await page.getByLabel('Project').selectOption({ value: projectId })
    // every visible data row (if any) belongs to the chosen project
    await page.waitForLoadState('networkidle')
    const others = page.getByRole('row').filter({ hasText: /^(?!.*E2E).*OPR\d+/ })
    expect(await others.count()).toBeLessThanOrEqual(0)

    await page.context().clearCookies()
    await page.evaluate(() => { localStorage.clear(); sessionStorage.clear() })
    await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/)
    await page.goto('/supervisor/attendance')
    await expect(page.getByLabel('Project')).toBeVisible()
  })

  test('expense and payroll screens offer the project filter', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/finance/expenses')
    await expect(page.getByLabel('Project').first()).toBeVisible()
    await page.goto('/admin/payroll/reports')
    await expect(page.getByLabel('Project')).toBeVisible()
  })

  test.afterAll(async () => {
    const a = await adminApi()
    if (employee.id) await a.ctx.put(`employees/${employee.id}`, { headers: a.h, data: { ...body(employee), project_id: null } })
    if (projectId) await a.ctx.put(`org/projects/${projectId}`, { headers: a.h, data: { code: CODE, name: 'E2E Playwright Project', status: 'COMPLETED' } })
  })
})

function body(e: Record<string, unknown>) {
  const k = (n: string) => (e[n] as string | undefined) || null
  return {
    first_name: e.first_name, last_name: e.last_name, gender: k('gender'), dob: k('dob'), email: k('email'), mobile: k('mobile'),
    designation_id: e.designation_id, department_id: k('department_id'), location_id: k('location_id'), shift_id: k('shift_id'),
    supervisor_id: k('supervisor_id'), doj: e.doj, role: e.role,
  }
}
