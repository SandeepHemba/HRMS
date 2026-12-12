// The one place dates and times are formatted: DD-MM-YYYY and a 12-hour clock. API payloads and input values stay ISO.
const p2 = (n: number) => String(n).padStart(2, '0')
const ISO_DATE = /^(\d{4})-(\d{2})-(\d{2})$/
const dmy = (d: Date) => `${p2(d.getDate())}-${p2(d.getMonth() + 1)}-${d.getFullYear()}`
const clock = (h: number, m: number) => `${p2(h % 12 || 12)}:${p2(m)} ${h < 12 ? 'AM' : 'PM'}`

/** Date-only strings (YYYY-MM-DD) are read as calendar dates, never shifted by timezone. */
export function fmtDate(v?: string | null): string {
  if (!v) return '—'
  const iso = ISO_DATE.exec(v)
  if (iso) return `${iso[3]}-${iso[2]}-${iso[1]}`
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : dmy(d)
}
export function fmtTime(v?: string | null): string {
  if (!v) return '—'
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : clock(d.getHours(), d.getMinutes())
}
export function fmtDateTime(v?: string | null): string {
  if (!v) return '—'
  const d = new Date(v)
  return Number.isNaN(d.getTime()) ? v : `${dmy(d)} ${clock(d.getHours(), d.getMinutes())}`
}
/** A wall-clock time such as a shift start ("18:00" or "18:00:00"). */
export function fmtClock(v?: string | null): string {
  const m = /^(\d{1,2}):(\d{2})/.exec(v ?? '')
  return m ? clock(Number(m[1]), Number(m[2])) : v || '—'
}
/** Formats any ISO date, instant or wall-clock time found in a table cell or export; other values pass through. */
export function fmtValue<T>(v: T): T | string {
  if (typeof v !== 'string') return v
  if (ISO_DATE.test(v)) return fmtDate(v)
  if (/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/.test(v)) return fmtDateTime(v)
  if (/^\d{2}:\d{2}(:\d{2})?$/.test(v)) return fmtClock(v)
  return v
}

export type EntryKind = 'date' | 'time' | 'datetime-local'

const isoFrom = (y: number, m: number, d: number): string | null => {
  const t = new Date(y, m - 1, d)
  return y > 1899 && t.getFullYear() === y && t.getMonth() === m - 1 && t.getDate() === d ? `${y}-${p2(m)}-${p2(d)}` : null
}
const parseDay = (s: string): string | null => {
  const iso = ISO_DATE.exec(s)
  if (iso) return isoFrom(Number(iso[1]), Number(iso[2]), Number(iso[3]))
  const m = /^(\d{1,2})[-/.](\d{1,2})[-/.](\d{4})$/.exec(s)
  return m ? isoFrom(Number(m[3]), Number(m[2]), Number(m[1])) : null
}
// "09:00 PM", "9 pm"; a zero-padded or afternoon 24-hour value ("09:00", "21:00") is also accepted and shown as AM/PM
const parseClock = (s: string): string | null => {
  const ampm = /^(\d{1,2})(?::(\d{2}))?\s*([ap])\.?m?\.?$/i.exec(s)
  if (ampm) {
    const h = Number(ampm[1]); const m = Number(ampm[2] ?? 0)
    if (h < 1 || h > 12 || m > 59) return null
    return `${p2((h % 12) + (ampm[3]!.toLowerCase() === 'p' ? 12 : 0))}:${p2(m)}`
  }
  const h24 = /^([01]\d|2[0-3]):([0-5]\d)$/.exec(s)
  return h24 ? `${h24[1]}:${h24[2]}` : null
}

/** What a person typed into a date or time field, as the ISO value behind it; null when it is not one. */
export function parseEntry(kind: EntryKind, raw: string): string | null {
  const s = raw.trim()
  if (kind === 'date') return parseDay(s)
  if (kind === 'time') return parseClock(s)
  const at = /^(\S+?)(?:T|,?\s+)(.+)$/.exec(s)
  if (!at) return null
  const day = parseDay(at[1]!); const time = parseClock(at[2]!.trim())
  return day && time ? `${day}T${time}` : null
}
/** The ISO value of a field as it is shown. */
export function showEntry(kind: EntryKind, iso: string): string {
  if (!iso) return ''
  if (kind === 'date') return fmtDate(iso)
  if (kind === 'time') return fmtClock(iso)
  const [day, time] = iso.split('T')
  return `${fmtDate(day)} ${fmtClock(time)}`
}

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
