import { expect, test, type Page } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { loginAs } from './helpers'

/** Step 3: phone bottom bar (< md), role-aware tabs, More drawer, clearance for content/toasts/modals, 320px topbar. */
const bar = (page: Page) => page.getByTestId('bottom-nav')
const rect = (page: Page, sel: string) => page.evaluate((s) => { const r = document.querySelector(s)!.getBoundingClientRect(); return { top: r.top, bottom: r.bottom, left: r.left, right: r.right } }, sel)
const labels = (page: Page) => bar(page).locator('li').evaluateAll((li) => li.map((l) => (l.textContent ?? '').trim()))
const more = (page: Page) => bar(page).getByRole('button', { name: 'More' })

async function tapTargets(page: Page) {
  const sizes = await bar(page).locator('a, button').evaluateAll((els) => els.map((e) => { const r = e.getBoundingClientRect(); const l = e.querySelector<HTMLElement>('span:last-child')!; return { t: (e.textContent ?? '').trim(), w: r.width, h: r.height, icon: !!e.querySelector('svg'), clipped: l.scrollWidth > l.clientWidth } }))
  for (const s of sizes) {
    expect(s.h, `${s.t} tap height`).toBeGreaterThanOrEqual(44)
    expect(s.w, `${s.t} tap width`).toBeGreaterThanOrEqual(44)
    expect(s.icon, `${s.t} has an icon`).toBe(true)
    expect(s.clipped, `${s.t} label is not truncated`).toBe(false)
  }
  return sizes
}

async function topbarFits(page: Page, width: number) {
  const r = await page.evaluate(() => {
    const hdr = document.querySelector('header.fixed')!.getBoundingClientRect()
    const els = [...document.querySelectorAll<HTMLElement>('header.fixed button, header.fixed [title], header.fixed > div:not([data-testid]) > span')]
      .filter((e) => { const b = e.getBoundingClientRect(); return b.width > 0 && b.height > 0 && !e.closest('[title]')?.isSameNode(e.parentElement) })
    const boxes = els.map((e) => { const b = e.getBoundingClientRect(); return { n: (e.getAttribute('aria-label') ?? e.getAttribute('title') ?? e.textContent ?? '').slice(0, 20), l: b.left, r: b.right } })
    const badge = document.querySelector<HTMLElement>('header.fixed [title] span')
    const brand = [...document.querySelectorAll<HTMLElement>('header.fixed span')].find((e) => e.textContent === 'H')
    return { hdr: { l: hdr.left, r: hdr.right }, boxes, badgeClipped: badge ? badge.scrollWidth > badge.clientWidth : false, brandVisible: !!brand && brand.getBoundingClientRect().width > 0, overflow: document.documentElement.scrollWidth - innerWidth }
  })
  expect(r.overflow, `${width}px page overflow`).toBeLessThanOrEqual(0)
  expect(r.brandVisible, 'brand mark visible').toBe(true)
  expect(r.badgeClipped, 'tenant badge not clipped').toBe(false)
  const sorted = [...r.boxes].sort((a, b) => a.l - b.l)
  for (const b of sorted) { expect(b.l, `${b.n} inside left`).toBeGreaterThanOrEqual(r.hdr.l); expect(b.r, `${b.n} inside right`).toBeLessThanOrEqual(r.hdr.r) }
  // the brand "H" lives inside a wrapper, so compare only the interactive controls and the badge against each other
  const controls = sorted.filter((b) => !/^H$/.test(b.n))
  for (let i = 1; i < controls.length; i++) expect(controls[i]!.l, `${controls[i - 1]!.n} does not overlap ${controls[i]!.n}`).toBeGreaterThanOrEqual(controls[i - 1]!.r - 0.5)
}

for (const width of [320, 375]) {
  test.describe(`bottom nav at ${width}px`, () => {
    test.use({ viewport: { width, height: 640 } })

    test('employee: tabs, targets, active state, More drawer, clearance, topbar', async ({ page }) => {
      await loginAs(page, EMPLOYEE, /\/employee/)
      await expect(bar(page)).toBeVisible()
      expect(await labels(page)).toEqual(['Home', 'Attendance', 'Leave', 'Payslips', 'More'])
      await tapTargets(page)
      // fixed to the bottom edge of the viewport
      const b = await rect(page, '[data-testid=bottom-nav]')
      expect(Math.round(b.bottom)).toBe(640)
      expect(Math.round(b.left)).toBe(0); expect(Math.round(b.right)).toBe(width)

      // Home is active on the dashboard, More is not
      await expect(bar(page).getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
      await expect(more(page)).toHaveAttribute('data-active', 'false')
      // tap Leave: URL changes, only Leave is current
      await bar(page).getByRole('link', { name: 'Leave' }).click()
      await expect(page).toHaveURL(/\/employee\/leave/)
      await expect(bar(page).locator('[aria-current=page]')).toHaveText('Leave')
      await expect(bar(page).locator('[aria-current=page]')).toHaveCount(1)
      // a page outside the pinned tabs lights up More instead
      await page.goto('/employee/profile')
      await expect(bar(page).locator('[aria-current=page]')).toHaveCount(0)
      await expect(more(page)).toHaveAttribute('data-active', 'true')

      // More opens the full labelled drawer; the drawer stops above the bar, and More stays lit
      await page.goto('/employee/leave')
      await more(page).click()
      const nav = page.getByRole('navigation', { name: 'Main navigation' })
      await expect(nav).toBeVisible()
      await page.waitForTimeout(300)
      await expect(more(page)).toHaveAttribute('aria-expanded', 'true')
      await expect(more(page)).toHaveAttribute('data-active', 'true')
      await expect(bar(page).locator('[aria-current=page]')).toHaveCount(0)
      const d = await rect(page, '#app-nav'); const bb = await rect(page, '[data-testid=bottom-nav]')
      expect(d.bottom, 'drawer ends above the bottom bar').toBeLessThanOrEqual(bb.top + 0.5)
      await expect(nav.getByRole('link', { name: 'My Documents' })).toBeVisible()
      // last drawer item is reachable (scrolls inside the drawer, not hidden behind the bar)
      await nav.getByRole('link', { name: 'Help Desk' }).scrollIntoViewIfNeeded()
      const hd = await nav.getByRole('link', { name: 'Help Desk' }).boundingBox()
      expect(hd!.y + hd!.height).toBeLessThanOrEqual(bb.top + 0.5)
      // More toggles it closed again; picking an item also closes it
      await more(page).click()
      await expect.poll(() => page.evaluate(() => document.getElementById('app-nav')!.getBoundingClientRect().x)).toBeLessThan(0)
      await more(page).click()
      await page.waitForTimeout(300)
      await nav.getByRole('link', { name: 'My Documents' }).click()
      await expect(page).toHaveURL(/\/employee\/documents/)
      await expect.poll(() => page.evaluate(() => document.getElementById('app-nav')!.getBoundingClientRect().x)).toBeLessThan(0)

      // the end of a page is never hidden behind the bar
      await page.goto('/employee/leave'); await page.waitForLoadState('networkidle')
      await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
      await page.waitForTimeout(200)
      const foot = await rect(page, 'footer'); const bar2 = await rect(page, '[data-testid=bottom-nav]')
      expect(foot.bottom, 'footer clears the bar').toBeLessThanOrEqual(bar2.top + 0.5)
      expect(await page.evaluate(() => parseFloat(getComputedStyle(document.querySelector('main')!).paddingBottom))).toBeGreaterThanOrEqual(96)

      // toast stack sits above the bar
      const toast = await page.evaluate(() => { const t = document.querySelector<HTMLElement>('[aria-live=polite]')!; return { bottom: t.getBoundingClientRect().bottom } })
      expect(toast.bottom, 'toasts above the bar').toBeLessThanOrEqual(bar2.top - 8)

      // a modal covers the bar (scrim above it) and fits the short viewport
      await page.getByRole('button', { name: 'Apply for leave' }).click()
      const dlg = page.getByRole('dialog'); await expect(dlg).toBeVisible()
      const m = await dlg.boundingBox()
      expect(m!.y).toBeGreaterThanOrEqual(0); expect(m!.y + m!.height).toBeLessThanOrEqual(640); expect(m!.x).toBeGreaterThanOrEqual(0); expect(m!.x + m!.width).toBeLessThanOrEqual(width)
      expect(await page.evaluate(([x, y]) => !!document.elementFromPoint(x!, y!)?.closest('[data-testid=bottom-nav]'), [width / 2, bar2.top + 20]), 'bar is under the modal scrim').toBe(false)
      await page.keyboard.press('Escape')

      // dropdown stays on screen
      await page.getByRole('button', { name: 'Account menu' }).click()
      const menu = await page.getByRole('menu').boundingBox()
      expect(menu!.x).toBeGreaterThanOrEqual(0); expect(menu!.x + menu!.width).toBeLessThanOrEqual(width)
      await page.keyboard.press('Escape')

      await topbarFits(page, width)
    })

    test('company admin: Home / Employees / Attendance / Payroll / More + topbar with approvals bell', async ({ page }) => {
      await loginAs(page, ADMIN, /\/admin/)
      expect(await labels(page)).toEqual(['Home', 'Employees', 'Attendance', 'Payroll', 'More'])
      await tapTargets(page)
      await bar(page).getByRole('link', { name: 'Payroll' }).click()
      await expect(page).toHaveURL(/\/admin\/payroll\/runs/)
      await expect(bar(page).locator('[aria-current=page]')).toHaveText('Payroll')
      // any /admin/payroll/* page keeps Payroll lit
      await page.goto('/admin/payroll/setup')
      await expect(bar(page).locator('[aria-current=page]')).toHaveText('Payroll')
      await page.goto('/admin/employees/import')
      await expect(bar(page).locator('[aria-current=page]')).toHaveText('Employees')
      await page.goto('/admin/masters/departments')
      await expect(more(page)).toHaveAttribute('data-active', 'true')
      await more(page).click()
      await expect(page.getByRole('navigation', { name: 'Main navigation' }).getByRole('button', { name: 'Payroll' })).toBeVisible()
      await more(page).click()
      expect(await page.getByRole('button', { name: /pending approvals/ }).count()).toBe(1)
      await topbarFits(page, width)
    })
  })
}

test('supervisor: pinned self-service tabs; team tools sit under More', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 700 })
  await loginAs(page, SUPERVISOR, /\/(supervisor|employee)/)
  expect(await labels(page)).toEqual(['Home', 'Attendance', 'Leave', 'Payslips', 'More'])
  await expect(bar(page).getByRole('link', { name: 'Home' })).toHaveAttribute('href', '/supervisor')
  await page.goto('/supervisor/team')
  await expect(more(page)).toHaveAttribute('data-active', 'true')
  await bar(page).getByRole('link', { name: 'Attendance' }).click()
  await expect(page).toHaveURL(/\/employee\/attendance/)
  await expect(bar(page).locator('[aria-current=page]')).toHaveText('Attendance')
  await topbarFits(page, 375)
})

test('platform admin: Home / Companies / More only (no broken Audit link)', async ({ page }) => {
  await page.setViewportSize({ width: 375, height: 700 })
  // No platform-admin credentials belong in tests: stub the API with a minimal platform session.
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
  expect(await labels(page)).toEqual(['Home', 'Companies', 'More'])
  await tapTargets(page)
  await expect(bar(page).getByRole('link', { name: 'Home' })).toHaveAttribute('aria-current', 'page')
  await bar(page).getByRole('link', { name: 'Companies' }).click()
  await expect(page).toHaveURL(/\/platform\/companies/)
  await expect(bar(page).locator('[aria-current=page]')).toHaveText('Companies')
  await more(page).click()
  await expect(page.getByRole('navigation', { name: 'Main navigation' }).getByRole('link', { name: 'Company Approvals' })).toBeVisible()
  // every pinned link points at a route the app really has
  for (const href of await bar(page).locator('a').evaluateAll((a) => a.map((x) => x.getAttribute('href')))) expect(['/platform', '/platform/companies']).toContain(href)
})

test('bar is phone-only: hidden at 768px and 1440px, main keeps normal padding', async ({ page }) => {
  await loginAs(page, EMPLOYEE, /\/employee/)
  for (const w of [768, 1440]) {
    await page.setViewportSize({ width: w, height: 900 })
    await expect(bar(page)).toBeHidden()
    expect(await page.evaluate(() => parseFloat(getComputedStyle(document.querySelector('main')!).paddingBottom))).toBeLessThan(40)
    const tb = await page.evaluate(() => parseFloat(getComputedStyle(document.querySelector<HTMLElement>('[aria-live=polite]')!).bottom))
    expect(tb).toBeLessThanOrEqual(16)
  }
  // tablet keeps the hamburger drawer (Step 2) at 768
  await page.setViewportSize({ width: 768, height: 900 })
  await page.getByRole('button', { name: 'Toggle navigation' }).click()
  const d = await rect(page, '#app-nav')
  expect(Math.round(d.bottom), 'tablet drawer runs to the screen bottom (no bar)').toBe(900)
})
