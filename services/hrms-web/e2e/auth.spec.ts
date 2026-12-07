import { readFileSync } from 'node:fs'
import { expect, test } from '@playwright/test'
import { apiCtx, loginApi } from './api'
import { ADMIN, COMPANY, EMPLOYEE, PROBE, SUPERVISOR } from './env'
import { login, loginAs } from './helpers'
import { paceLogin } from './throttle'

test.describe('auth & security smoke', () => {
  test('logs in by email, employee ID and mobile-style identifiers', async ({ page, browser }) => {
    await loginAs(page, ADMIN, /\/admin/)
    const ctx2 = await browser.newContext()
    const p2 = await ctx2.newPage()
    await loginAs(p2, SUPERVISOR, /\/(supervisor|employee)/)
    await ctx2.close()
    const api = await apiCtx()
    expect((await loginApi(api, 'tara@betatex.example', EMPLOYEE.pw)).status).toBe(200) // email identifier
    expect((await loginApi(api, EMPLOYEE.id, EMPLOYEE.pw)).status).toBe(200) // employee-ID identifier
  })

  test('wrong credentials show feedback and stay on the login page', async ({ page }) => {
    await login(page, 'no.such.user@example.invalid', 'Wrong-Pass-1!')
    await expect(page.getByRole('alert').or(page.getByText(/invalid|incorrect|locked/i)).first()).toBeVisible()
    await expect(page).toHaveURL(/\/login/)
    const api = await apiCtx()
    const r = await loginApi(api, 'no.such.user@example.invalid', 'Wrong-Pass-1!')
    expect(r.status).toBe(401)
    expect(r.body.error?.code).toBeTruthy()
    expect(JSON.stringify(r.body)).not.toMatch(/stack|sql/i)
  })

  test('temporary password forces a change and lands on the dashboard without bouncing', async ({ page }) => {
    const { temp } = JSON.parse(readFileSync('e2e/.state/probe.json', 'utf8'))
    await paceLogin()
    await page.goto('/login')
    await page.getByLabel('Company code').fill(COMPANY)
    await page.getByLabel(/Email, mobile or employee ID/).fill(PROBE.email)
    await page.getByLabel(/^Password/).fill(temp)
    await page.getByRole('button', { name: 'Sign in' }).click()
    await expect(page).toHaveURL(/change-password/)
    await page.getByLabel(/Current password/i).fill(temp)
    const next = page.getByLabel(/New password/i).first()
    await next.fill(PROBE.pw)
    const confirm = page.getByLabel(/Confirm/i)
    if (await confirm.count()) await confirm.first().fill(PROBE.pw)
    await page.getByRole('button', { name: /change|save|update/i }).last().click()
    await expect(page).toHaveURL(/\/(employee|login)/)
    if (/\/login/.test(page.url())) await login(page, PROBE.email, PROBE.pw)
    await expect(page).toHaveURL(/\/employee/)
    await page.waitForTimeout(1500)
    await expect(page).toHaveURL(/\/employee/) // no redirect loop back to /change-password
  })

  test('EMPLOYEE is blocked from /admin/* and /supervisor/*', async ({ page }) => {
    await loginAs(page, EMPLOYEE, /\/employee/)
    for (const path of ['/admin', '/admin/employees', '/admin/payroll/runs', '/supervisor/approvals']) {
      await page.goto(path)
      await expect(page).not.toHaveURL(new RegExp(`${path}$`))
    }
    const tok = await page.evaluate(() => Object.values(sessionStorage).join(' '))
    expect(tok.length).toBeGreaterThan(0)
  })

  test('unauthenticated users are redirected to login', async ({ page }) => {
    await page.goto('/admin/employees')
    await expect(page).toHaveURL(/\/login/)
  })
})
