import { expect, test, type Page } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { loginAs } from './helpers'
import { dialogProblems, go, layoutProblems } from './layout'

/**
 * Responsive matrix: every screen group at 320, 375, 768 and 1440px. For each route the page must have no horizontal
 * overflow, no clipped titles / buttons / sort headers, no overlapping controls, tables inside scroll containers, and
 * the end of the page clear of the phone bottom bar. Phones also open the labelled drawer; "create" dialogs are checked at phone widths.
 *
 * Navigation is in-app (no reloads), so a whole role is covered with one login and the gateway's login limit is respected.
 * Tests are independent, so `--workers=N` runs the roles in parallel.
 */
test.describe.configure({ mode: 'parallel' })
test.setTimeout(900_000)
// Playwright's default action timeout is unlimited: without these, one missing element stalls a test until the 15-minute cap.
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const WIDTHS = [320, 375, 768, 1440] as const
const height = (w: number) => (w >= 768 ? 900 : 700)

const EMP = ['/employee', '/employee/attendance', '/employee/leave', '/employee/profile', '/employee/payslips', '/employee/salary', '/employee/uniforms', '/employee/loans', '/employee/expenses', '/employee/performance', '/employee/insurance', '/employee/documents', '/employee/announcements', '/employee/tickets']
const SUP = ['/supervisor', '/supervisor/team', '/supervisor/attendance', '/supervisor/approvals', '/supervisor/finance', '/supervisor/performance']
const ADM = [
  '/admin', '/admin/masters/departments', '/admin/masters/designations', '/admin/masters/locations', '/admin/masters/shifts', '/admin/masters/holidays', '/admin/masters/attendance-policy',
  '/admin/employees', '/admin/employees/new', '/admin/employees/import', '/admin/attendance', '/admin/approvals', '/admin/leave-types',
  '/admin/payroll/setup', '/admin/payroll/salary', '/admin/payroll/runs', '/admin/payroll/tds', '/admin/payroll/reports',
  '/admin/finance/heads', '/admin/finance/loans', '/admin/finance/expenses',
  '/admin/inventory/masters', '/admin/inventory/stock', '/admin/inventory/issue', '/admin/inventory/requests', '/admin/inventory/vouchers', '/admin/inventory/statements',
  '/admin/performance', '/admin/insurance', '/admin/announcements', '/admin/tickets', '/admin/documents', '/admin/fnf', '/admin/users', '/admin/audit',
]
/** Pages whose "create / apply / request" dialogs are the complex forms worth checking on a phone. */
const MODAL_PAGES = {
  employee: ['/employee/leave', '/employee/expenses', '/employee/loans', '/employee/tickets', '/employee/uniforms', '/employee/performance'],
  supervisor: ['/supervisor/performance', '/supervisor/finance', '/supervisor/attendance'],
  admin: ['/admin/masters/departments', '/admin/masters/shifts', '/admin/masters/holidays', '/admin/leave-types', '/admin/payroll/setup', '/admin/payroll/salary', '/admin/finance/heads', '/admin/inventory/masters', '/admin/inventory/stock', '/admin/inventory/issue', '/admin/inventory/vouchers', '/admin/performance', '/admin/insurance', '/admin/announcements', '/admin/documents', '/admin/users'],
} as const
const OPENERS = /^(\+\s*)?(add|new|create|apply|request|issue|record|upload|raise|post|declare|define|configure|receive|adjust|write off|assign|invite)\b/i

/** Visits every route at every width and returns the problems found as readable lines. */
async function sweep(page: Page, tag: string, routes: string[], widths: readonly number[] = WIDTHS) {
  const problems: string[] = []
  for (const w of widths) {
    await page.setViewportSize({ width: w, height: height(w) })
    for (const r of routes) {
      await go(page, r)
      if (/\/login/.test(page.url())) { problems.push(`${tag} ${w}px ${r}: bounced to /login`); continue }
      for (const p of await layoutProblems(page)) problems.push(`${tag} ${w}px ${r}: ${p}`)
    }
  }
  return problems
}

/** Phones and tablets reach every page through the labelled drawer: More on phones, the hamburger on tablets. */
async function drawerAndBar(page: Page, tag: string, role: 'employee' | 'supervisor' | 'admin' | 'platform') {
  const problems: string[] = []
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: height(w) })
    const bar = page.getByTestId('bottom-nav')
    if (w < 768) {
      await expect(bar, `${tag} ${w}px bottom bar`).toBeVisible()
      for (const s of await bar.locator('a, button').evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); return `${(e.textContent ?? '').trim()}:${Math.round(r.width)}x${Math.round(r.height)}` }))) {
        const [n, dim] = s.split(':'); const [bw, bh] = dim!.split('x').map(Number)
        if (bw! < 44 || bh! < 44) problems.push(`${tag} ${w}px bottom bar tab "${n}" is ${dim} (< 44px)`)
      }
    } else await expect(bar, `${tag} ${w}px bottom bar hidden`).toBeHidden()
    if (w >= 1024) continue
    await (w < 768 ? bar.getByRole('button', { name: 'More' }) : page.getByRole('button', { name: 'Toggle navigation' })).click()
    const nav = page.getByRole('navigation', { name: 'Main navigation' })
    await expect(nav).toBeVisible()
    await page.waitForTimeout(300)
    const items = await nav.locator('a, button').evaluateAll((els) => els.map((e) => ({ t: (e.textContent ?? '').trim(), svg: !!e.querySelector('svg') })))
    if (items.length < 2) problems.push(`${tag} ${w}px drawer has ${items.length} items`)
    for (const i of items) if (!i.t || !i.svg) problems.push(`${tag} ${w}px drawer item without ${!i.t ? 'label' : 'icon'}`)
    if ((await nav.boundingBox())!.width > w * 0.85 + 0.5) problems.push(`${tag} ${w}px drawer wider than 85vw`)
    await page.keyboard.press('Escape')
    await page.waitForTimeout(250)
    void role
  }
  return problems
}

/** Opens up to two "create"-style dialogs per page at phone widths and checks their layout. */
async function dialogs(page: Page, tag: string, routes: readonly string[]) {
  const problems: string[] = []
  let opened = 0
  for (const w of [320, 375]) {
    await page.setViewportSize({ width: w, height: 640 })
    for (const r of routes) {
      await go(page, r)
      const names = await page.locator('main button').evaluateAll((bs) => bs.map((b) => (b.textContent ?? '').trim()))
      for (const n of [...new Set(names.filter((t) => OPENERS.test(t)))].slice(0, 2)) {
        const btn = page.locator('main').getByRole('button', { name: n, exact: true }).first()
        if (!(await btn.isVisible().catch(() => false)) || !(await btn.isEnabled().catch(() => false))) continue
        const before = page.url()
        await btn.click({ timeout: 4000 }).catch(() => {})
        await page.waitForTimeout(450)
        if (await page.getByRole('dialog').first().isVisible().catch(() => false)) {
          opened++
          for (const p of await dialogProblems(page)) problems.push(`${tag} ${w}px ${r} [${n}]: ${p}`)
          await page.keyboard.press('Escape')
          await page.waitForTimeout(250)
        } else if (page.url() !== before) await go(page, r)
      }
    }
  }
  expect(opened, `${tag}: at least one dialog was exercised`).toBeGreaterThan(0)
  return problems
}

test('public pages: sign in, forgot password and sign up', async ({ page }) => {
  const problems: string[] = []
  for (const w of WIDTHS) {
    await page.setViewportSize({ width: w, height: height(w) })
    for (const r of ['/login', '/forgot-password', '/signup']) {
      await page.goto(r)
      await page.waitForTimeout(400)
      for (const p of await layoutProblems(page)) problems.push(`public ${w}px ${r}: ${p}`)
    }
    // error state: required-field messages must not break the layout either
    await page.goto('/login')
    await page.getByRole('button', { name: 'Sign in' }).click()
    await page.waitForTimeout(400)
    for (const p of await layoutProblems(page)) problems.push(`public ${w}px /login (errors shown): ${p}`)
  }
  expect(problems, problems.join('\n')).toEqual([])
})

test('employee: every screen at 320 / 375 / 768 / 1440, drawer, bottom bar, dialogs', async ({ page }) => {
  await loginAs(page, EMPLOYEE, /\/employee/)
  const problems = [...await sweep(page, 'employee', EMP), ...await drawerAndBar(page, 'employee', 'employee'), ...await dialogs(page, 'employee', MODAL_PAGES.employee)]
  expect(problems, problems.join('\n')).toEqual([])
})

test('supervisor: every screen at 320 / 375 / 768 / 1440, drawer, bottom bar, dialogs', async ({ page }) => {
  await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/)
  await page.setViewportSize({ width: 1440, height: 900 })
  await go(page, '/supervisor/team')
  const member = await page.locator('main a[href^="/supervisor/team/"]').first().getAttribute('href', { timeout: 5000 }).catch(() => null)
  const problems = [...await sweep(page, 'supervisor', [...SUP, ...(member ? [member] : [])]), ...await drawerAndBar(page, 'supervisor', 'supervisor'), ...await dialogs(page, 'supervisor', MODAL_PAGES.supervisor)]
  expect(problems, problems.join('\n')).toEqual([])
})

test('company admin (part 1): masters, employees, attendance, payroll, finance', async ({ page }) => {
  await loginAs(page, ADMIN, /\/admin/)
  await page.setViewportSize({ width: 1440, height: 900 })
  await go(page, '/admin/employees')
  const emp = await page.locator('main a[href^="/admin/employees/"]').evaluateAll((a) => a.map((x) => x.getAttribute('href')!).find((h) => /\/admin\/employees\/[0-9a-f-]{8,}$/.test(h)))
  await go(page, '/admin/payroll/runs')
  const run = await page.locator('main a[href^="/admin/payroll/runs/"]').first().getAttribute('href', { timeout: 5000 }).catch(() => null)
  const routes =[...ADM.slice(0, 21), ...(emp ? [emp, `${emp}/edit`] : []), ...(run ? [run] : [])]
  const problems = [...await sweep(page, 'admin', routes), ...await drawerAndBar(page, 'admin', 'admin'), ...await dialogs(page, 'admin', MODAL_PAGES.admin.slice(0, 6))]
  expect(problems, problems.join('\n')).toEqual([])
})

test('company admin (part 2): inventory, people, administration', async ({ page }) => {
  await loginAs(page, ADMIN, /\/admin/)
  const problems = [...await sweep(page, 'admin', ADM.slice(21)), ...await dialogs(page, 'admin', MODAL_PAGES.admin.slice(6))]
  expect(problems, problems.join('\n')).toEqual([])
})

test('platform admin: shell, bottom bar and drawer at every width (stubbed API, no real credentials)', async ({ page }) => {
  await page.route('**/api/v1/**', (r) => r.fulfill({ status: 200, contentType: 'application/json', body: '{"items":[],"results":[]}' }))
  await page.route('**/api/v1/auth/login', (r) => r.fulfill({
    status: 200, contentType: 'application/json',
    body: JSON.stringify({ access_token: 'x', access_expires_at: '2099-01-01T00:00:00Z', refresh_token: 'y', refresh_expires_at: '2099-01-01T00:00:00Z', totp_setup_required: false, password_change_required: false,
      user: { id: '1', role: 'PLATFORM_ADMIN', full_name: 'Platform Admin', totp_enabled: false, must_change_password: false } }),
  }))
  await page.goto('/login')
  await page.getByLabel(/Email, mobile or employee ID/).fill('admin@example.com')
  await page.getByLabel(/^Password/).fill('placeholder-not-a-real-password')
  await page.getByRole('button', { name: 'Sign in' }).click()
  await expect(page).toHaveURL(/\/platform/)
  const problems = [...await sweep(page, 'platform', ['/platform', '/platform/companies']), ...await drawerAndBar(page, 'platform', 'platform')]
  expect(problems, problems.join('\n')).toEqual([])
})
