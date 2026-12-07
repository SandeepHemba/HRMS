import { expect, type Page } from '@playwright/test'
import { COMPANY } from './env'
import { paceLogin } from './throttle'

export async function login(page: Page, identifier: string, password: string) {
  await paceLogin()
  await page.goto('/login')
  await page.getByLabel('Company code').fill(COMPANY)
  await page.getByLabel(/Email, mobile or employee ID/).fill(identifier)
  await page.getByLabel(/^Password/).fill(password)
  await page.getByRole('button', { name: 'Sign in' }).click()
}

export async function loginAs(page: Page, who: { id: string; pw: string }, landing: RegExp) {
  await login(page, who.id, who.pw)
  await expect(page).toHaveURL(landing)
}

export async function noHorizontalOverflow(page: Page) {
  const over = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(over, 'horizontal overflow (px)').toBeLessThanOrEqual(0)
}
