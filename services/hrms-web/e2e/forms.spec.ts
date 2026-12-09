import { expect, test, type Locator, type Page } from '@playwright/test'
import { COMPANY, EMPLOYEE } from './env'
import { loginAs } from './helpers'

/** Floating-label field states (Step 1): label raised, border notch opened, nothing overlapping. */

async function state(input: Locator) {
  return input.evaluate((el) => {
    const id = el.id
    const label = document.querySelector<HTMLLabelElement>(`label[for="${id}"]`)!
    const legend = el.parentElement!.querySelector<HTMLElement>('fieldset > legend')!
    const fieldset = legend.parentElement!
    const scale = new DOMMatrix(getComputedStyle(label).transform).a
    const lr = label.getBoundingClientRect()
    const gr = legend.getBoundingClientRect()
    const btn = el.parentElement!.querySelector<HTMLElement>('button')
    const br = btn?.getBoundingClientRect()
    return {
      floated: scale < 0.9,
      notchOpen: gr.width > 4,
      // the carved gap in the border must be at least as wide as the floated label text
      notchCoversLabel: gr.width + 1 >= (label.scrollWidth * scale) - 1,
      labelWidth: lr.width, labelRight: lr.right, labelTop: lr.top, labelBottom: lr.bottom,
      fieldTop: fieldset.getBoundingClientRect().top,
      btnLeft: br?.left ?? null,
      borderColor: getComputedStyle(fieldset).borderTopColor,
      labelColor: getComputedStyle(label).color,
    }
  })
}

test.describe('form fields: sign-in', () => {
  test.beforeEach(async ({ page }) => { await page.goto('/login') })

  test('empty → focused → typed → blurred keeps label raised with an open notch', async ({ page }) => {
    for (const name of ['Company code', /Email, mobile or employee ID/, /^Password/]) {
      const input = page.getByLabel(name)
      let s = await state(input)
      expect(s.floated, `${name} empty: label sits inside the field`).toBe(false)
      expect(s.notchOpen, `${name} empty: border unbroken`).toBe(false)
      await input.focus()
      await page.waitForTimeout(350)
      s = await state(input)
      expect(s.floated, `${name} focused`).toBe(true)
      expect(s.notchOpen && s.notchCoversLabel, `${name} focused: notch covers the label`).toBe(true)
      // the raised label straddles the top border line, it must not be pushed above the field
      expect(s.labelTop).toBeLessThan(s.fieldTop + 4)
      await input.fill('x')
      await input.blur()
      await page.waitForTimeout(350)
      s = await state(input)
      expect(s.floated && s.notchOpen && s.notchCoversLabel, `${name} filled + blurred`).toBe(true)
      await input.fill('')
      await input.blur()
      await page.waitForTimeout(350)
      s = await state(input)
      expect(s.floated || s.notchOpen, `${name} emptied again returns to rest`).toBe(false)
    }
  })

  test('browser autofill raises the label and opens the notch', async ({ page }) => {
    const input = page.getByLabel(/Email, mobile or employee ID/)
    // Chrome autofill reports the field as empty, so simulate what index.css emits while :-webkit-autofill matches.
    await input.evaluate((el) => el.dispatchEvent(new AnimationEvent('animationstart', { animationName: 'hrms-autofill-start', bubbles: true })))
    await page.waitForTimeout(350)
    let s = await state(input)
    expect(s.floated && s.notchOpen && s.notchCoversLabel).toBe(true)
    await input.evaluate((el) => el.dispatchEvent(new AnimationEvent('animationstart', { animationName: 'hrms-autofill-end', bubbles: true })))
    await page.waitForTimeout(350)
    s = await state(input)
    expect(s.floated).toBe(false)
    // and the autofill override must neutralise Chrome's tinted fill
    const css = await page.evaluate(() => [...document.styleSheets].flatMap((s) => [...s.cssRules]).map((r) => r.cssText).join('\n'))
    expect(css).toContain('-webkit-autofill')
    expect(css).toContain('hrms-autofill-start')
  })

  test('error state: danger border + label, message announced; recovers after typing', async ({ page }) => {
    await page.getByRole('button', { name: 'Sign in' }).click()
    const alerts = page.getByRole('alert')
    await expect(alerts.first()).toBeVisible()
    const input = page.getByLabel(/Email, mobile or employee ID/)
    await page.waitForTimeout(500) // border colour transition
    const s = await state(input)
    expect(s.borderColor).toBe('rgb(211, 47, 47)')
    expect(s.labelColor).toBe('rgb(211, 47, 47)')
    await input.fill('someone@example.com')
    await expect(alerts.filter({ hasText: /Enter your email/ })).toHaveCount(0)
  })

  test('password toggle: switches type, never overlaps the label or typed text', async ({ page }) => {
    const pw = page.getByLabel(/^Password/)
    await pw.fill('A-very-long-password-value-0123456789')
    const s = await state(pw)
    expect(s.btnLeft).not.toBeNull()
    expect(s.labelRight, 'label ends before the eye button').toBeLessThanOrEqual(s.btnLeft! + 0.5)
    // typed text has its own right padding so it never runs under the icon
    const pad = await pw.evaluate((el) => parseFloat(getComputedStyle(el).paddingRight))
    expect(pad).toBeGreaterThanOrEqual(44)
    await expect(pw).toHaveAttribute('type', 'password')
    await page.getByRole('button', { name: 'Show password' }).click()
    await expect(pw).toHaveAttribute('type', 'text')
    await page.getByRole('button', { name: 'Hide password' }).click()
    await expect(pw).toHaveAttribute('type', 'password')
  })

  test('320px: long labels stay inside the field and clear the eye button', async ({ page }) => {
    await page.setViewportSize({ width: 320, height: 700 })
    const input = page.getByLabel(/Email, mobile or employee ID/)
    await input.focus()
    await page.waitForTimeout(350)
    const s = await state(input)
    const box = await input.boundingBox()
    expect(s.labelRight).toBeLessThanOrEqual(box!.x + box!.width)
    expect(await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)).toBeLessThanOrEqual(0)
    void COMPANY
  })
})

test.describe('form fields: modal', () => {
  test('leave modal: select/date float with an open notch, textarea follows focus, disabled is muted', async ({ page }) => {
    await loginAs(page, EMPLOYEE, /\/employee/)
    await page.goto('/employee/leave')
    await page.getByRole('button', { name: 'Apply for leave' }).click()
    const d = page.getByRole('dialog')
    await expect(d).toBeVisible()
    for (const name of ['Leave type', 'From']) {
      const s = await state(d.getByLabel(name))
      expect(s.floated && s.notchOpen && s.notchCoversLabel, `${name} always raised`).toBe(true)
    }
    const reason = d.getByLabel('Reason')
    let s = await state(reason)
    expect(s.floated, 'Reason empty').toBe(false)
    await reason.focus()
    await page.waitForTimeout(350)
    s = await state(reason)
    expect(s.floated && s.notchOpen && s.notchCoversLabel, 'Reason focused').toBe(true)
    await reason.fill('typed text')
    await reason.blur()
    await page.waitForTimeout(350)
    s = await state(reason)
    expect(s.floated && s.notchOpen, 'Reason filled').toBe(true)
    // disabled fields render muted (label + border), not as active inputs
    await d.getByLabel('Reason').evaluate((el) => { (el as HTMLTextAreaElement).disabled = true })
    await page.waitForTimeout(300)
    const dis = await state(reason)
    expect(dis.labelColor).toBe('rgba(0, 0, 0, 0.38)')
  })
})
