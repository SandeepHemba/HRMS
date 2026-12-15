import { expect, test } from '@playwright/test'
import { ADMIN } from './env'
import { adminApi, iso, type Api } from './fixtures'
import { loginAs } from './helpers'

/**
 * Attendance notification engine: the admin switches the check-in reminder on in the policy screen, runs the engine, and finds
 * the reminder in the delivery log (DD-MM-YYYY dates, 12-hour stamps, filters). A fresh employee on an all-day shift with no
 * check-in is due a reminder at any time of the working day; the platform notifier mails it (MailHog) and settles the row to SENT.
 * Restores the rule afterwards and exits the employee.
 */
test.setTimeout(300_000)
test.use({ actionTimeout: 15_000, navigationTimeout: 30_000 })

const STAMP = Date.now().toString(36).slice(-5).toUpperCase()
const TODAY = new Date()
const dmy = (d: Date) => `${String(d.getDate()).padStart(2, '0')}-${String(d.getMonth() + 1).padStart(2, '0')}-${d.getFullYear()}`
let api: Api
let empId = ''
let empCode = ''
let before: Record<string, unknown> | undefined
const RULES = 'attendance/admin/notifications/rules'
const LOGS = 'attendance/admin/notifications/logs'

async function logsFor(code: string) {
  const r = await api.ctx.get(`${LOGS}?q=${code}&type=CHECKIN_REMINDER`, { headers: api.h })
  return (await r.json()) as { items: { status: string; recipient_role: string; attendance_date: string }[]; total: number }
}

test.describe.serial('attendance notification rules and log', () => {
  test.beforeAll(async () => {
    api = await adminApi()
    before = ((await (await api.ctx.get(RULES, { headers: api.h })).json()).items as Record<string, unknown>[]).find((r) => r.type === 'CHECKIN_REMINDER')
    const post = async (path: string, data: unknown) => {
      const r = await api.ctx.post(path, { headers: api.h, data })
      expect(r.status(), `${path}: ${await r.text()}`).toBe(201)
      return r.json()
    }
    const shift = await post('org/shifts', { code: `N${STAMP}`, name: `All day ${STAMP}`, start_time: '00:01', end_time: '23:59', weekly_off: [] })
    const desg = ((await (await api.ctx.get('org/designations', { headers: api.h })).json()).items as { id: string; active: boolean }[]).find((d) => d.active)!
    const e = await post('employees', { first_name: 'Ntf', last_name: STAMP, email: `ntf.${STAMP.toLowerCase()}@betatex.example`, designation_id: desg.id, shift_id: shift.id,
      doj: iso(new Date(TODAY.getTime() - 5 * 864e5)), role: 'EMPLOYEE' })
    empId = e.id; empCode = e.emp_code
  })

  test('admin switches the check-in reminder on and the setting sticks', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/masters/attendance-policy')
    await page.getByRole('tab', { name: 'Notification settings' }).click()
    await expect(page.getByRole('heading', { name: 'Check-in reminder' })).toBeVisible()
    // ten notification types, each with its own switch
    await expect(page.getByRole('switch')).toHaveCount(10)
    await page.getByRole('heading', { name: 'Check-in reminder' }).evaluate((el) => el.scrollIntoView({ block: 'center' }))
    await page.getByRole('switch', { name: /Check-in reminder/ }).check({ force: true })
    await page.getByLabel(/^Send \(minutes after the shift starts\)/).fill('0')
    await page.getByRole('button', { name: 'Save Check-in reminder' }).click()
    await expect(page.getByText('Check-in reminder saved')).toBeVisible()
    await page.reload()
    await page.getByRole('tab', { name: 'Notification settings' }).click()
    await expect(page.getByRole('switch', { name: /Check-in reminder/ })).toBeChecked()
    const saved = ((await (await api.ctx.get(RULES, { headers: api.h })).json()).items as { type: string; enabled: boolean; offset_min: number; recipients: string[] }[]).find((r) => r.type === 'CHECKIN_REMINDER')!
    expect(saved.enabled).toBe(true)
    expect(saved.offset_min).toBe(0)
    expect(saved.recipients).toContain('EMPLOYEE')
    // an invalid recipient set is refused by the server, not saved
    const bad = await api.ctx.put(`${RULES}/SUPERVISOR_SUMMARY`, { headers: api.h, data: { enabled: true, frequency: 'DAILY', send_time: '18:00', recipients: ['EMPLOYEE'] } })
    expect(bad.status()).toBe(422)
  })

  test('running the engine logs one reminder per recipient and never repeats it', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/masters/attendance-policy')
    await page.getByRole('tab', { name: 'Notification settings' }).click()
    await page.getByRole('button', { name: 'Check and send now' }).click()
    await expect(page.getByText(/Checked now:/)).toBeVisible()
    const first = await logsFor(empCode)
    expect(first.total).toBe(1) // the employee copy; the rule is addressed to employees only
    expect(first.items[0].recipient_role).toBe('EMPLOYEE')
    expect(first.items[0].attendance_date).toBe(iso(TODAY))
    await page.getByRole('button', { name: 'Check and send now' }).click()
    await expect(page.getByText(/already sent/).last()).toBeVisible()
    expect((await logsFor(empCode)).total).toBe(1)
  })

  test('the delivery log filters by date, type, status and employee, and shows Indian formats', async ({ page }) => {
    await loginAs(page, ADMIN, /\/admin/)
    await page.goto('/admin/masters/attendance-policy')
    await page.getByRole('tab', { name: 'Notification log' }).click()
    const filter = page.getByRole('form', { name: 'Filter the notification log' })
    await filter.getByLabel('Employee or recipient').fill(empCode)
    await filter.getByLabel('Notification').selectOption({ label: 'Check-in reminder' })
    await filter.getByLabel('From').fill(dmy(TODAY))
    await filter.getByLabel('To').fill(dmy(TODAY))
    await filter.getByRole('button', { name: 'Apply' }).click()
    const row = page.getByRole('row').filter({ hasText: empCode })
    await expect(row).toHaveCount(1)
    await expect(row).toContainText('Check-in reminder')
    await expect(row).toContainText(dmy(TODAY)) // attendance date
    await expect(row).toContainText(/\d{2}-\d{2}-\d{4} \d{2}:\d{2} (AM|PM)/) // logged at, 12-hour
    await expect(row).toContainText(/ntf\.[a-z0-9]+@betatex\.example/)
    // the platform notifier mails it and settles the row
    await expect.poll(async () => (await logsFor(empCode)).items[0].status, { timeout: 90_000, intervals: [2_000] }).toBe('SENT')
    await filter.getByLabel('Status').selectOption({ label: 'Sent' })
    await filter.getByRole('button', { name: 'Apply' }).click()
    await expect(row).toHaveCount(1)
    await expect(row).toContainText('Sent')
    await filter.getByLabel('Status').selectOption({ label: 'Failed' })
    await filter.getByRole('button', { name: 'Apply' }).click()
    await expect(page.getByText('No notifications match')).toBeVisible()
    // a range that excludes the day
    await filter.getByLabel('Status').selectOption({ label: 'All' })
    const tomorrow = new Date(TODAY.getTime() + 864e5)
    await filter.getByLabel('From').fill(dmy(tomorrow))
    await filter.getByLabel('To').fill(dmy(new Date(TODAY.getTime() + 2 * 864e5)))
    await filter.getByRole('button', { name: 'Apply' }).click()
    await expect(page.getByText('No notifications match')).toBeVisible()
  })

  test.afterAll(async () => {
    if (before) {
      await api.ctx.put(`${RULES}/CHECKIN_REMINDER`, { headers: api.h, data: { enabled: before.enabled, frequency: before.frequency, send_time: before.send_time, offset_min: before.offset_min,
        week_day: before.week_day, month_day: before.month_day, recipients: before.recipients } })
    }
    if (empId) await api.ctx.post(`employees/${empId}/status`, { headers: api.h, data: { status: 'EXITED', exit_date: iso(TODAY), reason: 'E2E cleanup' } })
  })
})
