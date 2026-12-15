// Excel and PDF export for tables. Libraries load on demand so they never weigh on first paint.
import { fmtDate, fmtDateTime } from './format'

export interface ExportSheet { title: string; headers: string[]; rows: (string | number | boolean | null | undefined)[][] }

const stamp = () => fmtDate(new Date().toISOString())

function download(blob: Blob, name: string) {
  const a = document.createElement('a')
  a.href = URL.createObjectURL(blob)
  a.download = name
  a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

export async function exportExcel(sheet: ExportSheet) {
  const { default: writeXlsx } = await import('write-excel-file/browser')
  const header = sheet.headers.map((h) => ({ value: h, fontWeight: 'bold' as const }))
  const body = sheet.rows.map((r) => r.map((c) => ({ value: c === null || c === undefined ? '' : String(c) })))
  const out = await writeXlsx([header, ...body], { sheet: sheet.title.slice(0, 31) }).toBlob()
  download(out, `${sheet.title}-${stamp()}.xlsx`)
}

type Cell = string | number | boolean | null | undefined

/** jsPDF's built-in Helvetica has no rupee sign: it would print a stray glyph, so the sign is spelt "Rs." in a PDF. */
const forPdf = (c: Cell) => (c === null || c === undefined ? '' : String(c).replace(/₹\s?/g, 'Rs. '))

/** A column is numeric when every filled cell is a number or reads like one ("12,34,567.89", "-5", "42%"). */
export function numericColumns(headers: string[], rows: Cell[][]): boolean[] {
  return headers.map((_, i) => {
    const vals = rows.map((r) => r[i]).filter((v) => v !== null && v !== undefined && v !== '')
    return vals.length > 0 && vals.every((v) => typeof v === 'number' || (typeof v === 'string' && /^-?[₹$]?\s?[\d,]+(\.\d+)?\s?%?$/.test(v.trim())))
  })
}

export async function exportPdf(sheet: ExportSheet) {
  const [{ jsPDF }, { default: autoTable }] = await Promise.all([import('jspdf'), import('jspdf-autotable')])
  const doc = new jsPDF({ orientation: sheet.headers.length > 6 ? 'landscape' : 'portrait', unit: 'pt', format: 'a4' })
  const pageW = doc.internal.pageSize.getWidth()
  const pageH = doc.internal.pageSize.getHeight()
  const margin = 40
  doc.setFontSize(14)
  const title = doc.splitTextToSize(sheet.title, pageW - 2 * margin) as string[] // a long title wraps instead of running off the page
  doc.text(title, margin, 40)
  doc.setFontSize(8)
  doc.setTextColor(110)
  const when = `Generated ${fmtDateTime(new Date().toISOString())}`
  doc.text(when, margin, 40 + title.length * 16)
  doc.setTextColor(0)
  const numeric = numericColumns(sheet.headers, sheet.rows)
  const columnStyles = Object.fromEntries(numeric.map((n, i) => [i, { halign: n ? 'right' : 'left' } as const]))
  autoTable(doc, {
    startY: 48 + title.length * 16,
    head: [sheet.headers],
    body: sheet.rows.map((r) => r.map(forPdf)),
    styles: { fontSize: 8, cellPadding: 4, overflow: 'linebreak' },
    headStyles: { fillColor: [156, 124, 193] },
    columnStyles,
    margin: { left: margin, right: margin, bottom: 40, top: 40 },
    showHead: 'everyPage',
    // Right-aligned numbers need a right-aligned heading too.
    didParseCell: (d) => { if (d.section === 'head' && numeric[d.column.index]) d.cell.styles.halign = 'right' },
  })
  const pages = doc.getNumberOfPages()
  doc.setFontSize(8)
  doc.setTextColor(110)
  for (let p = 1; p <= pages; p++) {
    doc.setPage(p)
    doc.text(`Page ${p} of ${pages}`, pageW - margin, pageH - 20, { align: 'right' })
    doc.text(sheet.title.length > 60 ? `${sheet.title.slice(0, 59)}…` : sheet.title, margin, pageH - 20)
  }
  doc.save(`${sheet.title}-${stamp()}.pdf`)
}
