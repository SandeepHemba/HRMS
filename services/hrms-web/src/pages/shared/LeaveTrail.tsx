import type { LeaveApplication } from '@/lib/api/types'
import { fmtDateTime } from '@/lib/format'

const VERB: Record<string, string> = { APPROVED: 'Approved', REJECTED: 'Rejected', CANCELLED: 'Cancelled' }

/** Who did what and when, one line each. */
export function leaveTrail(r: LeaveApplication): string[] {
  const lines = [`Applied by ${r.applied_by || r.employee_name || 'the employee'} · ${fmtDateTime(r.created_at)}`]
  const verb = VERB[r.status]
  if (verb && r.decided_at) lines.push(`${verb} by ${r.decided_by || 'an administrator'} · ${fmtDateTime(r.decided_at)}${r.remarks ? ` — ${r.remarks}` : ''}`)
  return lines
}

export function LeaveTrail({ row }: { row: LeaveApplication }) {
  return <ul className="min-w-56 whitespace-normal text-caption text-ink-muted">{leaveTrail(row).map((l) => <li key={l}>{l}</li>)}</ul>
}
