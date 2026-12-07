import { writeFileSync, mkdirSync } from 'node:fs'
import { adminToken, apiCtx } from './api'
import { PROBE } from './env'

/** Provisions (once) a throwaway employee and issues a fresh temporary password for the forced-change test. */
export default async function globalSetup() {
  const ctx = await apiCtx()
  const token = await adminToken(ctx)
  const h = { Authorization: `Bearer ${token}` }
  const list = await (await ctx.get('employees?q=Probe&page_size=20', { headers: h })).json()
  let id: string | undefined = list.items?.find((e: { first_name?: string; last_name?: string; full_name?: string; name?: string }) => `${e.first_name ?? ''} ${e.last_name ?? ''}`.trim() === 'E2E Probe' || e.full_name === 'E2E Probe' || e.name === 'E2E Probe')?.id
  let temp: string
  if (!id) {
    const ref = (await (await ctx.get('employees?page_size=1&q=OPR2400001', { headers: h })).json()).items[0]
    const full = await (await ctx.get(`employees/${ref.id}`, { headers: h })).json()
    const r = await ctx.post('employees', { headers: h, data: { first_name: PROBE.first, last_name: PROBE.last, designation_id: full.designation_id, shift_id: full.shift_id, doj: '2026-01-05', role: 'EMPLOYEE', email: PROBE.email, supervisor_id: full.supervisor_id } })
    if (!r.ok()) throw new Error(`probe create failed: ${r.status()} ${await r.text()}`)
    const b = await r.json(); id = b.id; temp = b.temporary_password
  } else {
    const r = await ctx.post(`employees/${id}/reset-password`, { headers: h })
    if (!r.ok()) throw new Error(`probe reset failed: ${r.status()} ${await r.text()}`)
    temp = (await r.json()).temporary_password
  }
  mkdirSync('e2e/.state', { recursive: true })
  writeFileSync('e2e/.state/probe.json', JSON.stringify({ id, temp }))
  await ctx.dispose()
}
