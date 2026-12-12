import { useMutation, useQueryClient } from '@tanstack/react-query'
import { CheckCircle2, Download, FileSpreadsheet, FileUp, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge, type Tone } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Textarea } from '@/components/ui/Input'
import { useToast } from '@/components/ui/Toast'
import { attendanceApi } from '@/lib/api/endpoints'
import { downloadFile } from '@/lib/api/reports'
import type { ClosedPeriod, ImportResult, ImportRow, SettleChoice } from '@/lib/api/types'
import { cn } from '@/lib/cn'
import { fmtDate } from '@/lib/format'
import { toCsvFile } from '@/lib/xlsx'
import { settle, SettlementPrompt } from '@/pages/shared/SettlementPrompt'

const ACTION_TONE: Record<string, Tone> = { ADD: 'success', UPDATE: 'info', UNCHANGED: 'neutral' }
const MAX_BYTES = 2 * 1024 * 1024

const Stat = ({ l, v, tone }: { l: string; v: number; tone?: string }) => (
  <div className="min-w-[72px]"><div className="text-caption text-ink-muted">{l}</div><div className="text-h6 tabular-nums"><span className={tone}>{v}</span></div></div>)

function RowsTable({ rows, committed }: { rows: ImportRow[]; committed: boolean }) {
  return (
    <div className="overflow-x-auto">
      <table className="w-full min-w-[640px] text-left text-small">
        <thead className="border-b border-line-soft text-caption text-ink-muted">
          <tr><th className="px-3 py-2 font-medium">Row</th><th className="px-3 py-2 font-medium">Employee</th><th className="px-3 py-2 font-medium">Date</th><th className="px-3 py-2 font-medium">Status</th><th className="px-3 py-2 font-medium">Result</th><th className="px-3 py-2 font-medium">Detail</th></tr>
        </thead>
        <tbody>
          {rows.map((r) => (
            <tr key={r.row} data-state={r.state} className={cn('border-b border-line-soft align-top', r.state === 'ERROR' && 'bg-danger/10')}>
              <td className="px-3 py-2 tabular-nums">{r.row}</td>
              <td className="px-3 py-2"><div className="font-medium">{r.employee_id || '—'}</div>{r.name && <div className="text-caption text-ink-muted">{r.name}</div>}</td>
              <td className="px-3 py-2 whitespace-nowrap">{/^\d{4}-\d{2}-\d{2}$/.test(r.date) ? fmtDate(r.date) : (r.date || '—')}</td>
              <td className="px-3 py-2">{r.status || '—'}</td>
              <td className="px-3 py-2 whitespace-nowrap">{r.state === 'ERROR' ? <Badge tone="danger">Error</Badge> : <Badge tone={ACTION_TONE[r.action ?? ''] ?? 'neutral'}>{committed && r.applied ? `${r.action} · applied` : r.action}</Badge>}</td>
              <td className="px-3 py-2 text-danger">{r.errors && Object.entries(r.errors).map(([k, v]) => <div key={k}><span className="font-medium">{k}:</span> {v}</div>)}</td>
            </tr>))}
        </tbody>
      </table>
    </div>
  )
}

export function AttendanceImportPage() {
  const toast = useToast(); const qc = useQueryClient()
  const input = useRef<HTMLInputElement>(null)
  const [file, setFile] = useState<File | null>(null)
  const [csv, setCsv] = useState<File | null>(null)
  const [reason, setReason] = useState('')
  const [fileErr, setFileErr] = useState<string>()
  const [result, setResult] = useState<ImportResult | null>(null)
  const [over, setOver] = useState(false)

  const pick = (f?: File | null) => {
    if (!f) return
    setResult(null); setCsv(null)
    const n = f.name.toLowerCase()
    if (!n.endsWith('.csv') && !n.endsWith('.xlsx')) { setFile(null); return setFileErr('Unsupported file type. Upload a .csv or .xlsx file.') }
    if (f.size > MAX_BYTES) { setFile(null); return setFileErr('The file is larger than 2 MB (at most 1000 rows).') }
    setFileErr(undefined); setFile(f)
  }
  const reset = () => { setFile(null); setCsv(null); setResult(null); setFileErr(undefined) }

  const preview = useMutation({
    mutationFn: async () => {
      const c = await toCsvFile(file!)   // .xlsx is converted in the browser; the server only reads CSV
      setCsv(c)
      return attendanceApi.importFile(c, 'preview', reason)
    },
    onSuccess: setResult,
    onError: (e) => { setResult(null); toast.error(e) },
  })
  const [ask, setAsk] = useState<{ period: ClosedPeriod; items: { emp_code: string; date: string }[] } | null>(null)
  const commit = useMutation({
    mutationFn: async (s?: { choice: SettleChoice; items: { emp_code: string; date: string }[] }) => {
      const r = await attendanceApi.importFile(csv!, 'commit', reason)
      if (!s) return { r }
      try { return { r, settled: await settle(s.choice, s.items) } } catch (e) { return { r, failed: e } }
    },
    onSuccess: ({ r, settled, failed }) => {
      setAsk(null); setResult(r)
      toast.success(`Import complete: ${r.added} added, ${r.updated} updated, ${r.unchanged} unchanged${settled ? `. Closed months: ${settled}` : ''}`)
      if (failed) toast.error(failed)
      void qc.invalidateQueries({ queryKey: ['attendance'] })
    },
    onError: toast.error,
  })
  // rows that change a month whose payroll is closed need a settlement choice before they are committed
  const check = useMutation({
    mutationFn: async () => {
      const changed = result!.rows.filter((r) => r.state === 'OK' && r.action !== 'UNCHANGED')
      const periods = new Map<string, ClosedPeriod | null>()
      for (const date of new Set(changed.map((r) => r.date))) {
        const p = await attendanceApi.closedPeriod(date)
        periods.set(date, p.closed ? (p as ClosedPeriod) : null)
      }
      const items = changed.filter((r) => periods.get(r.date)).map((r) => ({ emp_code: r.employee_id, date: r.date }))
      return { items, period: items.length ? periods.get(items[0]!.date)! : null }
    },
    onSuccess: ({ items, period }) => { if (period) setAsk({ period, items }); else commit.mutate(undefined) },
    onError: toast.error,
  })
  const tpl = useMutation({ mutationFn: () => downloadFile('/attendance/admin/import/template', {}, 'attendance-import-template.csv'), onError: toast.error })

  const committed = result?.mode === 'commit'
  const changes = (result?.added ?? 0) + (result?.updated ?? 0)
  return (<>
    <PageHeader title="Bulk Attendance Import" crumbs={[{ label: 'Attendance', to: '/admin/attendance' }, { label: 'Bulk import' }]}
      actions={<Button variant="outlined" icon={<Download className="size-4" />} loading={tpl.isPending} onClick={() => tpl.mutate()}>Download CSV template</Button>} />
    <Card className="mb-4">
      <CardHeader title="1. Choose the client's attendance sheet" subtitle="CSV or Excel (.xlsx), up to 1000 rows and 2 MB. Columns: employee_id, date, status, in_time, out_time, client_reference, remarks." />
      <CardBody className="space-y-4">
        <div role="button" tabIndex={0} aria-label="Choose attendance file" onClick={() => input.current?.click()}
          onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); input.current?.click() } }}
          onDragOver={(e) => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
          onDrop={(e) => { e.preventDefault(); setOver(false); pick(e.dataTransfer.files[0]) }}
          className={cn('flex min-h-[88px] cursor-pointer flex-col items-center justify-center gap-1 rounded border-2 border-dashed px-4 py-4 text-center transition-colors', over ? 'border-primary bg-primary-50' : fileErr ? 'border-danger' : 'border-line hover:border-primary')}>
          <input ref={input} data-testid="attendance-file" type="file" accept=".csv,.xlsx,text/csv,application/vnd.openxmlformats-officedocument.spreadsheetml.sheet" className="sr-only" tabIndex={-1}
            onChange={(e) => { pick(e.target.files?.[0]); e.target.value = '' }} />
          {file ? (
            <div className="flex max-w-full flex-wrap items-center justify-center gap-2 text-small">
              {file.name.toLowerCase().endsWith('.xlsx') ? <FileSpreadsheet className="size-5 text-primary" aria-hidden /> : <FileUp className="size-5 text-primary" aria-hidden />}
              <span className="break-all font-medium">{file.name}</span><span className="text-ink-muted">{(file.size / 1024).toFixed(0)} KB</span>
              <button type="button" aria-label="Remove file" onClick={(e) => { e.stopPropagation(); reset() }} className="rounded-full p-1 hover:bg-black/10"><X className="size-4" /></button>
            </div>) : (<><FileUp className="size-6 text-primary" aria-hidden /><p className="text-small"><span className="font-medium text-primary">Choose a file</span> — drop a .csv or .xlsx here or click to browse</p></>)}
        </div>
        {fileErr && <p role="alert" className="text-caption text-danger">{fileErr}</p>}
        <Textarea label="Batch reason (optional)" rows={2} maxLength={500} value={reason} onChange={(e) => setReason(e.target.value)}
          hint="Used for rows that have no remarks. Each row's remarks, when present, win." />
        <div className="flex flex-wrap justify-end gap-2">
          {file && <Button variant="text" onClick={reset}>Clear</Button>}
          <Button disabled={!file} loading={preview.isPending} onClick={() => preview.mutate()}>Preview import</Button>
        </div>
      </CardBody>
    </Card>

    {result && (
      <Card>
        <CardHeader title={committed ? '3. Import result' : '2. Preview'} subtitle={committed ? 'Rows already imported are skipped, so re-running the same file changes nothing.' : 'Nothing is saved yet. Rows with errors are skipped on commit.'}
          action={committed ? <span className="inline-flex items-center gap-1 text-small text-success"><CheckCircle2 className="size-4" aria-hidden />Committed</span> : undefined} />
        <CardBody className="space-y-4">
          <div className="flex flex-wrap gap-x-6 gap-y-3" data-testid="import-summary">
            <Stat l="Rows" v={result.total} /><Stat l="Valid" v={result.valid} tone="text-success" /><Stat l="Errors" v={result.invalid} tone={result.invalid ? 'text-danger' : undefined} />
            <Stat l="Add" v={result.added} /><Stat l="Update" v={result.updated} /><Stat l="Unchanged" v={result.unchanged} />
          </div>
          {result.invalid > 0 && <p role="alert" className="text-small text-warning">{result.invalid} row(s) have errors and will be skipped. Fix them in your file and preview again, or commit the valid rows.</p>}
          <RowsTable rows={result.rows} committed={committed} />
          {!committed && (
            <div className="flex flex-wrap justify-end gap-2">
              <Button variant="text" onClick={() => setResult(null)}>Cancel</Button>
              <Button disabled={changes === 0} loading={commit.isPending || check.isPending} onClick={() => check.mutate()}>{changes === 0 ? 'Nothing to commit' : `Commit ${changes} change${changes === 1 ? '' : 's'}`}</Button>
            </div>)}
          {committed && <div className="flex justify-end"><Button variant="outlined" onClick={reset}>Import another file</Button></div>}
        </CardBody>
      </Card>)}
    {ask && <SettlementPrompt period={ask.period} loading={commit.isPending} onCancel={() => setAsk(null)} onConfirm={(choice) => commit.mutate({ choice, items: ask.items })} />}
  </>)
}
