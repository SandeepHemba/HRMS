import { writeFileSync } from 'node:fs'
import { test } from '@playwright/test'
import { ADMIN, EMPLOYEE, SUPERVISOR } from './env'
import { loginAs } from './helpers'

/** Sweeps every route for each role at 3 viewports. Opt-in: AUDIT=1 npx playwright test e2e/audit.spec.ts -> e2e/.state/audit.json */
test.skip(!process.env.AUDIT, 'opt-in audit')
test.setTimeout(900_000)

const ROUTES: Record<string, string[]> = {
  admin: ['/admin', '/admin/masters/departments', '/admin/masters/designations', '/admin/masters/locations', '/admin/masters/shifts', '/admin/masters/holidays', '/admin/masters/attendance-policy', '/admin/employees', '/admin/employees/new', '/admin/employees/import', '/admin/attendance', '/admin/approvals', '/admin/leave-types', '/admin/payroll/setup', '/admin/payroll/salary', '/admin/payroll/runs', '/admin/payroll/tds', '/admin/payroll/reports', '/admin/inventory/masters', '/admin/inventory/stock', '/admin/inventory/issue', '/admin/inventory/requests', '/admin/inventory/vouchers', '/admin/inventory/statements', '/admin/finance/heads', '/admin/finance/loans', '/admin/finance/expenses', '/admin/performance', '/admin/insurance', '/admin/announcements', '/admin/tickets', '/admin/documents', '/admin/fnf', '/admin/users', '/admin/audit'],
  supervisor: ['/supervisor', '/supervisor/team', '/supervisor/attendance', '/supervisor/approvals', '/supervisor/finance', '/supervisor/performance'],
  employee: ['/employee', '/employee/attendance', '/employee/leave', '/employee/profile', '/employee/payslips', '/employee/salary', '/employee/uniforms', '/employee/loans', '/employee/expenses', '/employee/performance', '/employee/insurance', '/employee/documents', '/employee/announcements', '/employee/tickets'],
}
const WHO = { admin: ADMIN, supervisor: SUPERVISOR, employee: EMPLOYEE }
const LAND = { admin: /\/admin/, supervisor: /\/(supervisor|employee)/, employee: /\/employee/ }
const VIEWPORTS = [{ w: 1440, h: 900 }, { w: 768, h: 1024 }, { w: 320, h: 700 }]

test('audit', async ({ page }) => {
  const out: Array<{ role: string; path: string; vp: number; issue: string }> = []
  for (const role of ['admin', 'supervisor', 'employee'] as const) {
    await loginAs(page, WHO[role], LAND[role])
    for (const path of ROUTES[role]!) {
      for (const vp of VIEWPORTS) {
        await page.setViewportSize({ width: vp.w, height: vp.h })
        const issues: string[] = []
        const onConsole = (m: import('@playwright/test').ConsoleMessage) => { if (m.type() === 'error' && !/favicon|DevTools/.test(m.text())) issues.push('console: ' + m.text().slice(0, 160)) }
        const onResp = (r: import('@playwright/test').Response) => { if (r.status() >= 400 && r.url().includes('/api/')) issues.push(`http ${r.status()} ${r.request().method()} ${new URL(r.url()).pathname}`) }
        const onErr = (e: Error) => issues.push('pageerror: ' + e.message.slice(0, 160))
        page.on('console', onConsole); page.on('response', onResp); page.on('pageerror', onErr)
        await page.evaluate((p) => { history.pushState({}, '', p); dispatchEvent(new PopStateEvent('popstate')) }, path)
        await page.waitForLoadState('networkidle').catch(() => {})
        await page.waitForTimeout(700)
        const dom = await page.evaluate(() => {
          const res: string[] = []
          const doc = document.documentElement
          if (doc.scrollWidth > doc.clientWidth) res.push(`h-overflow ${doc.scrollWidth - doc.clientWidth}px`)
          const vis = (e: Element) => { const r = (e as HTMLElement).getBoundingClientRect(); return r.width > 0 && r.height > 0 && getComputedStyle(e).visibility !== 'hidden' }
          const name = (e: Element) => (e.getAttribute('aria-label') || e.getAttribute('title') || (e as HTMLElement).innerText || '').trim() || e.getAttribute('aria-labelledby')
          document.querySelectorAll('button, a[href], [role=button]').forEach((e) => { if (vis(e) && !name(e)) res.push('unnamed ' + e.tagName.toLowerCase() + ' ' + (e as HTMLElement).outerHTML.slice(0, 80)) })
          document.querySelectorAll('input:not([type=hidden]), select, textarea').forEach((e) => {
            const i = e as HTMLInputElement
            if (!vis(e) && i.type !== 'checkbox') return
            const lab = i.labels?.length || e.getAttribute('aria-label') || e.getAttribute('aria-labelledby')
            if (!lab) res.push('unlabelled ' + e.tagName.toLowerCase() + ' ' + (i.name || i.placeholder || i.type))
          })
          document.querySelectorAll('img').forEach((e) => { if (vis(e) && !e.hasAttribute('alt')) res.push('img without alt') })
          if (!document.querySelector('main h1')) res.push('no h1 in main')
          // clipped text: elements whose content is wider than the box with hidden overflow and no title
          let tiny = 0
          document.querySelectorAll('button, a[href]').forEach((e) => { const r = (e as HTMLElement).getBoundingClientRect(); if (vis(e) && r.width > 0 && (r.height < 24 || r.width < 24) && !(e as HTMLElement).closest('table')) tiny++ })
          if (tiny > 2) res.push(`${tiny} controls < 24px`)
          const body = document.body.innerText
          if (/undefined|NaN|\[object Object\]|Invalid Date/.test(body)) res.push('bad literal in page text: ' + (body.match(/undefined|NaN|\[object Object\]|Invalid Date/) ?? [''])[0])
          const iso = body.match(/\d{4}-\d{2}-\d{2}/); if (iso) res.push('raw ISO date in text: ' + iso[0])
          return res
        })
        page.off('console', onConsole); page.off('response', onResp); page.off('pageerror', onErr)
        for (const i of [...new Set([...issues, ...dom])]) out.push({ role, path, vp: vp.w, issue: i })
      }
    }
    await page.context().clearCookies()
    await page.evaluate(() => sessionStorage.clear())
  }
  writeFileSync('e2e/.state/audit.json', JSON.stringify(out, null, 1))
  console.log('findings:', out.length)
})
