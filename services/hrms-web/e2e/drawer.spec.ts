import { expect, test, type Locator, type Page } from '@playwright/test'
import { ADMIN, EMPLOYEE } from './env'
import { loginAs } from './helpers'

/** Step 2: below lg the slide-over drawer is always expanded (icon + label), whatever the desktop rail was left at. */
const left = (_nav: Locator) => _nav.page().locator('#app-nav').evaluate((n) => n.getBoundingClientRect().x)

async function collapseDesktopThenShrink(page: Page, width: number) {
  await page.setViewportSize({ width: 1440, height: 900 })
  await page.getByRole('button', { name: 'Toggle navigation' }).click()
  const nav = page.getByRole('navigation', { name: 'Main navigation' })
  await expect.poll(async () => (await nav.boundingBox())?.width).toBe(64) // icon-only desktop rail
  await page.setViewportSize({ width, height: 700 })
  await page.getByRole('button', { name: 'Toggle navigation' }).click()
  await expect.poll(() => left(nav)).toBeGreaterThanOrEqual(0)
  await page.waitForTimeout(300) // slide-in transition
  return nav
}

async function audit(page: Page, width: number) {
  const nav = page.getByRole('navigation', { name: 'Main navigation' })
  const box = (await nav.boundingBox())!
  expect(box.width, 'drawer fits 85vw').toBeLessThanOrEqual(width * 0.85 + 0.5)
  expect(box.width, 'drawer is w-72 (288px) unless capped by 85vw').toBeCloseTo(Math.min(288, width * 0.85), 0)
  const rows = await nav.evaluate((n) => {
    const r = n.getBoundingClientRect()
    return [...n.querySelectorAll<HTMLElement>('a, button')].map((el) => {
      const text = (el.textContent ?? '').trim()
      const span = el.querySelector<HTMLElement>('span')
      const sr = span?.getBoundingClientRect()
      const icon = el.querySelector('svg')?.getBoundingClientRect()
      const er = el.getBoundingClientRect()
      return {
        kind: el.tagName, text, spanW: sr?.width ?? 0, spanOut: sr ? sr.right > r.right + 0.5 : false,
        iconW: icon?.width ?? 0, labelAfterIcon: sr && icon ? sr.left >= icon.right - 0.5 : false, visibleW: er.width,
      }
    })
  })
  expect(rows.length).toBeGreaterThan(5)
  for (const r of rows) {
    expect(r.text.length, `non-empty label (${r.kind})`).toBeGreaterThan(0)
    expect(r.spanW, `label "${r.text}" is rendered`).toBeGreaterThan(8)
    expect(r.iconW, `"${r.text}" has its icon`).toBeGreaterThan(0)
    expect(r.labelAfterIcon, `"${r.text}": label sits next to the icon`).toBe(true)
    expect(r.spanOut, `"${r.text}" label stays inside the drawer`).toBe(false)
  }
  expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
  return rows
}

for (const width of [320, 375]) {
  test.describe(`mobile drawer at ${width}px`, () => {
    test('admin: expanded after desktop collapse, headers + labels + active route + 85vw cap', async ({ page }) => {
      await loginAs(page, ADMIN, /\/admin/)
      const nav = await collapseDesktopThenShrink(page, width)
      const rows = await audit(page, width)
      // collapsible section headers are shown (they vanish in the flattened icon-only rail)
      for (const h of ['Master Data', 'Payroll', 'Loans & Expenses', 'Uniform & Inventory', 'People & Support', 'Administration']) {
        await expect(nav.getByRole('button', { name: h })).toBeVisible()
      }
      expect(rows.some((r) => r.kind === 'A' && r.text === 'Employees')).toBe(true)
      // active route is highlighted and exposed to assistive tech
      const active = nav.locator('a[aria-current="page"]')
      await expect(active).toHaveCount(1)
      await expect(active).toHaveText('Dashboard')
      await expect(active).toHaveClass(/bg-primary-100/)
      // the nav scrolls internally when it is taller than the screen
      expect(await nav.evaluate((n) => getComputedStyle(n).overflowY)).toBe('auto')
      expect(await nav.evaluate((n) => n.scrollHeight > n.clientHeight)).toBe(true)
    })

    test('employee: expanded after desktop collapse; route change, backdrop tap and Escape close it', async ({ page }) => {
      await loginAs(page, EMPLOYEE, /\/employee/)
      const nav = await collapseDesktopThenShrink(page, width)
      await audit(page, width)
      await expect(nav.getByRole('link', { name: 'My Leave' })).toBeVisible()
      // Escape closes and returns focus to the hamburger
      const menu = page.getByRole('button', { name: 'Toggle navigation' })
      await page.keyboard.press('Escape')
      await expect.poll(() => left(nav)).toBeLessThan(0)
      await expect(menu).toBeFocused()
      // tapping the backdrop (right of the drawer) closes it
      await menu.click()
      await expect.poll(() => left(nav)).toBeGreaterThanOrEqual(0)
      await page.waitForTimeout(300)
      await page.mouse.click(width - 8, 400)
      await expect.poll(() => left(nav)).toBeLessThan(0)
      // navigating from the drawer closes it
      await menu.click()
      await page.waitForTimeout(300)
      await nav.getByRole('link', { name: 'My Leave' }).click()
      await expect(page).toHaveURL(/\/employee\/leave/)
      await expect.poll(() => left(nav)).toBeLessThan(0)
    })
  })
}

test('desktop sidebar is unchanged: collapse still gives the icon-only rail, expand restores labels', async ({ page }) => {
  await loginAs(page, EMPLOYEE, /\/employee/)
  const nav = page.getByRole('navigation', { name: 'Main navigation' })
  await expect.poll(async () => (await nav.boundingBox())?.width).toBe(250)
  await expect(nav.getByText('My Leave')).toBeVisible()
  await page.getByRole('button', { name: 'Toggle navigation' }).click()
  await expect.poll(async () => (await nav.boundingBox())?.width).toBe(64)
  await expect(nav.getByText('My Leave')).toHaveCount(0)
  await page.getByRole('button', { name: 'Toggle navigation' }).click()
  await expect.poll(async () => (await nav.boundingBox())?.width).toBe(250)
})
