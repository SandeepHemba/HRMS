// Reads the first worksheet of an .xlsx file in the browser and renders it as CSV text, so the server (which only
// parses CSV) can validate it exactly like an uploaded .csv. An .xlsx is a ZIP of XML parts; fflate (already in the
// bundle through jspdf) unzips it and the browser's DOMParser reads the XML. Loaded on demand.
import type { Unzipped } from 'fflate'

const MAX_BYTES = 2 * 1024 * 1024
const text = (u: Uint8Array | undefined) => (u ? new TextDecoder('utf-8').decode(u) : '')
const xml = (s: string) => new DOMParser().parseFromString(s, 'application/xml')

/** Spreadsheet column letters to a zero-based index ("A" -> 0, "AB" -> 27). */
function colIndex(ref: string): number {
  let n = 0
  for (const ch of ref.replace(/[^A-Z]/gi, '').toUpperCase()) n = n * 26 + (ch.charCodeAt(0) - 64)
  return n - 1
}

type Kind = 'date' | 'time' | 'datetime'
const BUILTIN: Record<number, Kind> = { 14: 'date', 15: 'date', 16: 'date', 17: 'date', 18: 'time', 19: 'time', 20: 'time', 21: 'time', 22: 'datetime', 45: 'time', 46: 'time', 47: 'time' }
/** What a custom number format shows: a date, a time of day, both, or neither (a plain number). Quoted text and [brackets] are ignored. */
function formatKind(code: string): Kind | undefined {
  const bare = code.replace(/"[^"]*"/g, '').replace(/\[[^\]]*]/g, '').replace(/\\./g, '')
  const d = /[dy]/i.test(bare), t = /[hs]/i.test(bare) || /[ap]m/i.test(bare)
  if (d && t) return 'datetime'
  if (d) return 'date'
  if (t) return 'time'
  return /m/i.test(bare) ? 'date' : undefined // a lone "mm" or "mmm" is a month
}

function dateStyles(files: Unzipped): Map<number, Kind> {
  const out = new Map<number, Kind>()
  const styles = text(files['xl/styles.xml'])
  if (!styles) return out
  const doc = xml(styles)
  const custom = new Map<number, string>()
  doc.querySelectorAll('numFmts > numFmt').forEach((n) => custom.set(Number(n.getAttribute('numFmtId')), n.getAttribute('formatCode') ?? ''))
  doc.querySelectorAll('cellXfs > xf').forEach((xf, i) => {
    const id = Number(xf.getAttribute('numFmtId') ?? 0)
    const k = BUILTIN[id] ?? (custom.has(id) ? formatKind(custom.get(id)!) : undefined)
    if (k) out.set(i, k)
  })
  return out
}

const pad = (n: number) => String(n).padStart(2, '0')
/** Excel serial -> "YYYY-MM-DD", "HH:MM" or "YYYY-MM-DD HH:MM", following what the cell's number format displays. */
function serialToText(v: number, kind: Kind): string {
  const days = Math.floor(v)
  const secs = Math.round((v - days) * 86400)
  const clock = `${pad(Math.floor(secs / 3600) % 24)}:${pad(Math.floor((secs % 3600) / 60))}`
  if (kind === 'time') return clock
  const d = new Date(Date.UTC(1899, 11, 30) + days * 86400000)
  const date = `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`
  return kind === 'date' ? date : `${date} ${clock}`
}

const csvCell = (s: string) => (/[",\r\n]/.test(s) ? `"${s.replace(/"/g, '""')}"` : s)

export async function xlsxToCsv(file: File): Promise<string> {
  if (file.size > MAX_BYTES) throw new Error('The spreadsheet is larger than 2 MB.')
  const { unzipSync } = await import('fflate')
  let files: Unzipped
  try { files = unzipSync(new Uint8Array(await file.arrayBuffer())) } catch { throw new Error('This is not a valid .xlsx file.') }
  if (!files['xl/workbook.xml']) throw new Error('This is not a valid .xlsx file.')

  const shared: string[] = []
  const sst = text(files['xl/sharedStrings.xml'])
  if (sst) xml(sst).querySelectorAll('si').forEach((si) => shared.push([...si.querySelectorAll('t')].map((t) => t.textContent ?? '').join('')))
  const dates = dateStyles(files)

  // The first sheet in workbook order, resolved through the relationships part.
  const wb = xml(text(files['xl/workbook.xml']))
  const rid = wb.querySelector('sheets > sheet')?.getAttribute('r:id') ?? wb.querySelector('sheets > sheet')?.getAttributeNS('http://schemas.openxmlformats.org/officeDocument/2006/relationships', 'id')
  let path = 'xl/worksheets/sheet1.xml'
  const rels = text(files['xl/_rels/workbook.xml.rels'])
  if (rels && rid) {
    const t = [...xml(rels).querySelectorAll('Relationship')].find((r) => r.getAttribute('Id') === rid)?.getAttribute('Target')
    if (t) path = t.startsWith('/') ? t.slice(1) : `xl/${t.replace(/^\.\//, '')}`
  }
  const sheet = files[path]
  if (!sheet) throw new Error('The workbook has no worksheet.')

  const rows: string[][] = []
  xml(text(sheet)).querySelectorAll('sheetData > row').forEach((r) => {
    const cells: string[] = []
    r.querySelectorAll(':scope > c').forEach((c) => {
      const at = c.getAttribute('r')
      const i = at ? colIndex(at) : cells.length
      const t = c.getAttribute('t')
      const v = c.querySelector('v')?.textContent ?? ''
      let val = ''
      if (t === 's') val = shared[Number(v)] ?? ''
      else if (t === 'inlineStr') val = [...c.querySelectorAll('is t')].map((x) => x.textContent ?? '').join('')
      else if (t === 'b') val = v === '1' ? 'TRUE' : 'FALSE'
      else if (t === 'str' || t === 'e') val = v
      else if (v !== '' && dates.has(Number(c.getAttribute('s') ?? -1)) && Number.isFinite(Number(v))) val = serialToText(Number(v), dates.get(Number(c.getAttribute('s')))!)
      else val = v
      while (cells.length < i) cells.push('')
      cells[i] = val
    })
    rows.push(cells)
  })
  const body = rows.filter((r) => r.some((c) => c.trim() !== ''))
  if (body.length === 0) throw new Error('The first worksheet is empty.')
  return body.map((r) => r.map(csvCell).join(',')).join('\r\n') + '\r\n'
}

/** Accepts a .csv or .xlsx and returns a CSV File ready for POST /attendance/admin/import. */
export async function toCsvFile(file: File): Promise<File> {
  const name = file.name.toLowerCase()
  if (name.endsWith('.csv') || file.type === 'text/csv') return file
  if (name.endsWith('.xlsx')) {
    const csv = await xlsxToCsv(file)
    return new File([csv], file.name.replace(/\.xlsx$/i, '.csv'), { type: 'text/csv' })
  }
  throw new Error('Unsupported file type. Upload a .csv or .xlsx file.')
}
