/** Money is integer paise end to end; only these helpers convert for display and input. */
const inr = new Intl.NumberFormat('en-IN', { minimumFractionDigits: 2, maximumFractionDigits: 2 })
export const fmtPaise = (p?: number | null) => (p === undefined || p === null ? '—' : `${p < 0 ? '-' : ''}₹${inr.format(Math.abs(p) / 100)}`)
/** Parses a rupee string ("12,500.50") into paise without floating-point drift. */
export function rupeesToPaise(s: string): number {
  const t = s.replace(/[,₹\s]/g, '')
  if (!/^\d*\.?\d{0,2}$/.test(t) || t === '' || t === '.') return NaN
  const [r = '0', f = ''] = t.split('.')
  return Number(r || '0') * 100 + Number((f + '00').slice(0, 2))
}
export const paiseToRupees = (p: number) => (p % 100 === 0 ? String(p / 100) : (p / 100).toFixed(2))
export const MONTHS = ['January', 'February', 'March', 'April', 'May', 'June', 'July', 'August', 'September', 'October', 'November', 'December']
export const monthLabel = (m: number, y: number) => `${MONTHS[m - 1]} ${y}`
