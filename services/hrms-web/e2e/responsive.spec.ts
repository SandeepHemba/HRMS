import { test } from '@playwright/test'
import { EMPLOYEE, SUPERVISOR } from './env'
import { loginAs, noHorizontalOverflow } from './helpers'

const ROUTES = {
  supervisor: ['/supervisor', '/supervisor/team', '/supervisor/attendance', '/supervisor/approvals', '/supervisor/finance', '/supervisor/performance'],
  employee: ['/employee', '/employee/attendance', '/employee/leave', '/employee/profile', '/employee/payslips', '/employee/salary', '/employee/uniforms', '/employee/loans', '/employee/expenses', '/employee/performance', '/employee/insurance', '/employee/documents', '/employee/announcements', '/employee/tickets'],
}
const WHO = { supervisor: [SUPERVISOR, /\/(supervisor|employee)/], employee: [EMPLOYEE, /\/employee/] } as const

for (const w of [320, 768]) {
  for (const role of ['supervisor', 'employee'] as const) {
    test.describe(`${role} at ${w}px`, () => {
      test.use({ viewport: { width: w, height: 900 } })
      test(`no horizontal overflow on any ${role} route`, async ({ page }) => {
        test.setTimeout(240_000)
        await loginAs(page, WHO[role][0], WHO[role][1])
        for (const p of ROUTES[role]) {
          await page.goto(p)
          await page.waitForLoadState('load'); await page.waitForTimeout(1200)
          await noHorizontalOverflow(page)
        }
      })
    })
  }
}
