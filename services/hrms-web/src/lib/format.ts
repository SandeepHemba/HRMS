const dateFmt = new Intl.DateTimeFormat('en-IN', { day: '2-digit', month: 'short', year: 'numeric' })
const timeFmt = new Intl.DateTimeFormat('en-IN', { hour: '2-digit', minute: '2-digit', hour12: true })
const dtFmt = new Intl.DateTimeFormat('en-IN', { day: '2-digit', month: 'short', year: 'numeric', hour: '2-digit', minute: '2-digit', hour12: true })

/** Date-only strings (YYYY-MM-DD) are shown as-is in local calendar terms, never shifted by timezone. */
export function fmtDate(v?: string | null): string {
  if (!v) return '—'
  const d = /^\d{4}-\d{2}-\d{2}$/.test(v) ? new Date(`${v}T00:00:00`) : new Date(v)
  return Number.isNaN(d.getTime()) ? v : dateFmt.format(d)
}
export const fmtTime = (v?: string | null) => (v ? timeFmt.format(new Date(v)) : '—')
export const fmtDateTime = (v?: string | null) => (v ? dtFmt.format(new Date(v)) : '—')

export function fmtMinutes(min: number): string {
  const h = Math.floor(min / 60)
  const m = Math.abs(min % 60)
  return `${h}h ${String(m).padStart(2, '0')}m`
}

export function fmtDuration(ms: number): string {
  const s = Math.max(0, Math.floor(ms / 1000))
  const p = (n: number) => String(n).padStart(2, '0')
  return `${p(Math.floor(s / 3600))}:${p(Math.floor((s % 3600) / 60))}:${p(s % 60)}`
}

export const isoDate = (d: Date) => {
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}`
}
export const todayIso = () => isoDate(new Date())
export const initials = (name: string) => name.split(/\s+/).filter(Boolean).slice(0, 2).map((p) => p[0]!.toUpperCase()).join('') || '?'
export const fullName = (e: { first_name: string; last_name?: string }) => [e.first_name, e.last_name].filter(Boolean).join(' ')
export const titleCase = (s: string) => s.toLowerCase().replace(/_/g, ' ').replace(/(^|\s)\S/g, (c) => c.toUpperCase())
