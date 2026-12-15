import { expect, test } from '@playwright/test'
import { ADMIN } from './env'
import { adminApi, iso, type Api } from './fixtures'
import { loginAs } from './helpers'

/**
 * Group salary fixation: the admin creates a template scoped to a project in the UI, previews the matching employees with
 * their proposed breakup, applies it in one click, and the employees end up with their own effective-dated structures.
 * Uses two fresh employees on a fresh project; cleans up after itself (employees exited, template deactivated, project completed).
 */
test.setTimeout(300_000)
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const STAMP = Date.now().toString(36).slice(-5).toUpperCase()
const TODAY = new Date()
const dmy = (d: Date) => `${String(d.getDate()).padStart(2, '0')}-${String(d.getMonth() + 1).padStart(2, '0')}-${d.getFullYear()}`
let api: Api
let projectId = ''
let templateCode = `GT${STAMP}`
const empIds: string[] = []
const empCodes: string[] = []

test.describe.serial('group salary templates', () => {
  test.beforeAll(async () => {
    api = await adminApi()
    const post = async (path: string, data: unknown) => {
      const r = await api.ctx.post(path, { headers: api.h, data })
      expect(r.status(), `${path}: ${await r.text()}`).toBe(201)
      return r.json()
    }
    projectId = (await post('org/projects', { code: `GP${STAMP}`, name: `Group pay ${STAMP}` })).id
    const desg = ((await (await api.ctx.get('org/designations', { headers: api.h })).json()).items as { id: string; active: boolean }[]).find((d) => d.active)!
    const doj = iso(new Date(TODAY.getTime() - 40 * 864e5))
    for (const n of ['One', 'Two']) {
      const e = await post('employees', { first_name: `Grp${n}`, last_name: STAMP, email: `grp.${n.toLowerCase()}.${STAMP.toLowerCase()}@betatex.example`, designation_id: desg.id, doj, role: 'EMPLOYEE', project_id: projectId })
      empIds.push(e.id); empCodes.push(e.emp_code)
    }
  })

  test('admin creates a project-scoped template', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/payroll/salary')
    await page.getByRole('tab', { name: 'Group templates' }).click()
    await page.getByRole('button', { name: /^Add/ }).click()
    const dlg = page.getByRole('dialog')
    await dlg.getByLabel(/^Code/).fill(templateCode.toLowerCase())
    await dlg.getByLabel(/^Name/).fill(`E2E group pay ${STAMP}`)
    await dlg.getByLabel('Project').selectOption({ label: `GP${STAMP} · Group pay ${STAMP}` })
    await dlg.getByLabel('Head').first().selectOption({ value: 'BASIC' })
    await dlg.getByLabel(/^Amount/).first().fill('30000')
    await dlg.getByRole('button', { name: 'Save template' }).click()
    await expect(dlg).toHaveCount(0)
    const row = page.getByRole('row').filter({ hasText: templateCode })
    await expect(row).toBeVisible()
    await expect(row).toContainText(`Project GP${STAMP}`)
    await expect(row).toContainText('₹') // gross and CTC shown
  })

  test('preview shows the matching employees, then one click applies it', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/payroll/salary')
    await page.getByRole('tab', { name: 'Group templates' }).click()
    await page.getByRole('button', { name: new RegExp(`^Apply E2E group pay ${STAMP}`) }).click()
    const dlg = page.getByRole('dialog')
    await dlg.getByLabel(/^Effective from/).fill(dmy(TODAY)) // typed in DD-MM-YYYY
    await dlg.getByRole('button', { name: 'Preview matching employees' }).click()
    await expect(dlg.getByRole('status').filter({ hasText: 'matching' })).toContainText('2 matching')
    await expect(dlg.getByRole('status').filter({ hasText: 'matching' })).toContainText(`Effective ${dmy(TODAY)}`)
    const rows = dlg.getByTestId('bulk-row')
    await expect(rows).toHaveCount(2)
    for (const code of empCodes) await expect(rows.filter({ hasText: code })).toContainText('None yet') // no salary today
    // the exact breakup of one employee
    await rows.first().getByRole('button', { name: /salary breakup/ }).click()
    await expect(dlg.getByText('Salary breakup')).toBeVisible()
    await expect(dlg.getByText(/Basic/).first()).toBeVisible()

    await dlg.getByRole('button', { name: 'Apply to 2 employees' }).click()
    await page.getByRole('alertdialog').or(page.getByRole('dialog').last()).getByRole('button', { name: 'Apply', exact: true }).click()
    await expect(dlg.getByText(/Salary fixed for 2 employee/)).toBeVisible()
    await expect(dlg.getByText(/Earlier applications/)).toBeVisible()
  })

  test('each employee now has an individual effective-dated structure that can still be overridden', async () => {
    for (const id of empIds) {
      const doc = await (await api.ctx.get(`admin/payroll/employees/${id}/structure`, { headers: api.h })).json()
      expect(doc.current.effective_from).toBe(iso(TODAY))
      expect(doc.current.monthly_gross_paise).toBeGreaterThanOrEqual(3_000_000)
      expect(doc.current.components.some((c: { head_code: string }) => c.head_code === 'BASIC')).toBe(true)
    }
    // an individual change on top of the group salary
    const nextDay = iso(new Date(TODAY.getTime() + 864e5))
    const r = await api.ctx.post(`admin/payroll/employees/${empIds[0]}/structure`, { headers: api.h, data: { effective_from: nextDay, note: 'individual override', components: [{ head_code: 'BASIC', amount_paise: 4_000_000 }] } })
    expect(r.status(), await r.text()).toBe(201)
    const hist = (await (await api.ctx.get(`admin/payroll/employees/${empIds[0]}/structure`, { headers: api.h })).json()).history
    expect(hist).toHaveLength(2)
  })

  test.afterAll(async () => {
    const t = ((await (await api.ctx.get('admin/payroll/templates', { headers: api.h })).json()).items as { id: string; code: string; name: string; components: unknown }[]).find((x) => x.code === templateCode)
    if (t) {
      const full = await (await api.ctx.get(`admin/payroll/templates/${t.id}`, { headers: api.h })).json()
      await api.ctx.put(`admin/payroll/templates/${t.id}`, { headers: api.h, data: { name: full.name, description: '', project_id: full.project_id, location_id: null, department_id: null, designation_id: null, area_code: '', is_active: false,
        components: full.components.map((c: { head_code: string; amount_paise: number; formula_override: string | null }) => ({ head_code: c.head_code, amount_paise: c.amount_paise, formula_override: c.formula_override })) } })
    }
    for (const id of empIds) await api.ctx.post(`employees/${id}/status`, { headers: api.h, data: { status: 'EXITED', exit_date: iso(TODAY), reason: 'E2E cleanup' } })
    if (projectId) await api.ctx.put(`org/projects/${projectId}`, { headers: api.h, data: { code: `GP${STAMP}`, name: `Group pay ${STAMP}`, status: 'COMPLETED' } })
  })
})
