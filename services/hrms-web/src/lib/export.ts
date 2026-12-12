// Excel and PDF export for tables. Libraries load on demand so they never weigh on first paint.
import { fmtDate } from './format'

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

export async function exportPdf(sheet: ExportSheet) {
  const [{ jsPDF }, { default: autoTable }] = await Promise.all([import('jspdf'), import('jspdf-autotable')])
  const doc = new jsPDF({ orientation: sheet.headers.length > 6 ? 'landscape' : 'portrait', unit: 'pt', format: 'a4' })
  doc.setFontSize(14)
  doc.text(sheet.title, 40, 40)
  autoTable(doc, {
    startY: 56,
    head: [sheet.headers],
    body: sheet.rows.map((r) => r.map((c) => (c === null || c === undefined ? '' : String(c)))),
    styles: { fontSize: 8, cellPadding: 4 },
    headStyles: { fillColor: [156, 124, 193] },
  })
  doc.save(`${sheet.title}-${stamp()}.pdf`)
}
