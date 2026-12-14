import type { APIRequestContext } from '@playwright/test'
import { adminToken, apiCtx } from './api'

/**
 * Data the attendance / missed-salary specs need, created through the public API only.
 * Everything is idempotent: re-running the suite reuses the October 2026 run and picks fresh, unused weekdays for new adjustments.
 */
export const RETRO_MONTH = { month: 10, year: 2026 }
export const iso = (d: Date) => `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-${String(d.getDate()).padStart(2, '0')}`

export interface Api { ctx: APIRequestContext; h: { Authorization: string } }
export async function adminApi(): Promise<Api> {
  const ctx = await apiCtx()
  return { ctx, h: { Authorization: `Bearer ${await adminToken(ctx)}` } }
}
const ok = async (r: import('@playwright/test').APIResponse, what: string) => {
  if (!r.ok()) throw new Error(`${what}: ${r.status()} ${await r.text()}`)
  return r.json()
}

export async function employeeId(a: Api, code: string): Promise<string> {
  const j = await ok(await a.ctx.get(`employees?q=${code}&page_size=5`, { headers: a.h }), 'employee lookup')
  const e = j.items.find((x: { emp_code: string }) => x.emp_code === code)
  if (!e) throw new Error(`no employee ${code}`)
  return e.id
}

/** The October payroll run, locked (created, processed and locked on first use). */
export async function ensureLockedRun(a: Api, { month, year } = RETRO_MONTH): Promise<string> {
  const runs = (await ok(await a.ctx.get('admin/payroll/runs', { headers: a.h }), 'runs')).items as { id: string; pay_month: number; pay_year: number; status: string }[]
  let run = runs.find((r) => r.pay_month === month && r.pay_year === year)
  if (!run) {
    const c = await ok(await a.ctx.post('admin/payroll/runs', { headers: a.h, data: { month, year } }), 'create run')
    run = { id: c.run.id, pay_month: month, pay_year: year, status: 'DRAFT' }
  }
  if (run.status === 'DRAFT') { await ok(await a.ctx.post(`admin/payroll/runs/${run.id}/process`, { headers: a.h }), 'process run'); run.status = 'PROCESSED' }
  if (run.status === 'PROCESSED') await ok(await a.ctx.post(`admin/payroll/runs/${run.id}/lock`, { headers: a.h }), 'lock run')
  return run.id
}

/**
 * Every run of the specs uses up weekdays of the retro month. When one of `codes` has too few left, move RETRO_MONTH to the latest
 * earlier month of the year in which all of them still have enough and were on the payroll.
 */
export async function pickRetroMonth(a: Api, codes: string[], need = 6): Promise<void> {
  const ids = await Promise.all(codes.map((c) => employeeId(a, c)))
  for (; RETRO_MONTH.month > 0; RETRO_MONTH.month--) {
    const run = await ensureLockedRun(a)
    const paid = (await ok(await a.ctx.get(`admin/payroll/runs/${run}`, { headers: a.h }), 'run')).items as { emp_code: string }[]
    if (!codes.every((c) => paid.some((i) => i.emp_code === c))) continue
    if ((await Promise.all(ids.map((id) => freeWeekdays(a, id, need).then(() => true, () => false)))).every(Boolean)) return
  }
  throw new Error(`no month of ${RETRO_MONTH.year} has ${need} free weekdays left for ${codes.join(', ')}`)
}

/** Weekdays of the retro month on which the employee has no attendance row yet (so a correction there is real missed pay). */
export async function freeWeekdays(a: Api, empId: string, n: number): Promise<string[]> {
  const { month, year } = RETRO_MONTH
  const last = new Date(year, month, 0).getDate()
  const from = `${year}-${String(month).padStart(2, '0')}-01`, to = `${year}-${String(month).padStart(2, '0')}-${last}`
  const rows = (await ok(await a.ctx.get(`attendance/team?from=${from}&to=${to}&employee_id=${empId}`, { headers: a.h }), 'team attendance')).items as { business_date: string; status: string }[]
  const taken = new Set(rows.filter((r) => ['PRESENT', 'HALF_DAY', 'WEEK_OFF', 'LEAVE', 'HOLIDAY'].includes(r.status)).map((r) => r.business_date))
  const out: string[] = []
  for (let d = 1; d <= last && out.length < n; d++) {
    const dt = new Date(year, month - 1, d)
    const s = iso(dt)
    if (dt.getDay() === 0 || dt.getDay() === 6 || taken.has(s)) continue
    out.push(s)
  }
  if (out.length < n) throw new Error('no free weekdays left in the retro month; pick another month in fixtures.ts')
  return out
}

/** Corrects `dates` to PRESENT after the run is locked and waits until the payroll service has raised the adjustment. Returns its id. */
export async function createPendingAdjustment(a: Api, code: string, dates: string[]): Promise<string> {
  const emp = await employeeId(a, code)
  for (const d of dates) {
    await ok(await a.ctx.put('attendance/admin/entry', { headers: a.h, data: { employee_id: emp, business_date: d, status: 'PRESENT', reason: 'E2E: register missed after payroll', client_reference: `E2E-${d}` } }), 'admin entry')
  }
  for (let i = 0; i < 30; i++) {
    const items = (await ok(await a.ctx.get('admin/payroll/retro-adjustments', { headers: a.h }), 'retro')).items as { id: string; emp_code: string; status: string; source_month: number; net_paise: number | null }[]
    const f = items.find((x) => x.emp_code === code && x.status === 'PENDING' && x.source_month === RETRO_MONTH.month && x.net_paise !== null)
    if (f) return f.id
    await new Promise((r) => setTimeout(r, 1000))
  }
  throw new Error(`no pending adjustment appeared for ${code}`)
}

export async function pendingAdjustments(a: Api, code: string) {
  const items = (await ok(await a.ctx.get('admin/payroll/retro-adjustments?status=PENDING', { headers: a.h }), 'retro')).items as { id: string; emp_code: string; source_month: number; source_year: number }[]
  return items.filter((i) => i.emp_code === code && i.source_month === RETRO_MONTH.month && i.source_year === RETRO_MONTH.year)
}
