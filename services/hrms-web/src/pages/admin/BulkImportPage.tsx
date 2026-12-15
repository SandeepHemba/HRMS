import { useMutation } from '@tanstack/react-query'
import { Download, FileSpreadsheet, Upload } from 'lucide-react'
import { useState } from 'react'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { useToast } from '@/components/ui/Toast'
import { adminApi, downloadImportTemplate, type BulkResult } from '@/lib/api/admin'

// Quote the cell and neutralise spreadsheet formulas (a name such as =HYPERLINK(...) must not execute when opened in Excel).
const csvCell = (s: string) => `"${(/^[=+\-@\t\r]/.test(s) ? "'" + s : s).replace(/"/g, '""')}"`

function downloadCredentials(res: BulkResult) {
  const lines = ['row,name,employee_id,temporary_password', ...res.rows.filter((r) => r.status === 'CREATED').map((r) => [r.row, csvCell(r.name), r.emp_code, csvCell(r.temporary_password ?? '')].join(','))]
  const a = document.createElement('a')
  a.href = URL.createObjectURL(new Blob([lines.join('\n')], { type: 'text/csv' })); a.download = 'new-employee-credentials.csv'; a.click()
  setTimeout(() => URL.revokeObjectURL(a.href), 2000)
}

export function BulkImportPage() {
  const toast = useToast()
  const [file, setFile] = useState<File | null>(null)
  const [res, setRes] = useState<BulkResult | null>(null)
  const run = useMutation({ mutationFn: (mode: 'preview' | 'commit') => adminApi.bulk(file!, mode), onSuccess: (r) => { setRes(r); if (r.mode === 'commit') toast.success(`${r.created} employees created`) }, onError: toast.error })
  const pick = (f: File | null) => { setFile(f); setRes(null) }
  const committed = res?.mode === 'commit'
  return (<>
    <PageHeader title="Bulk Employee Import" crumbs={[{ label: 'Employees', to: '/admin/employees' }]} subtitle="Upload a CSV, review row-by-row errors, then import. Employee IDs and temporary passwords are generated for you." />
    <div className="space-y-4">
      <Card><CardHeader title="1. Choose a file" action={<Button variant="text" size="sm" icon={<Download className="size-4" />} onClick={() => void downloadImportTemplate().catch(toast.error)}>Template</Button>} />
        <CardBody className="space-y-4">
          <p className="text-small text-ink-muted">Columns: first_name, last_name, gender, dob, email, mobile, designation_code, department_code, location_code, project_code, shift_code, supervisor_emp_code, doj, role. Codes come from your masters; up to 500 rows, 1 MB.</p>
          <div><label htmlFor="bulk-file" className="mb-1 block text-small font-medium">CSV file</label>
            <input id="bulk-file" type="file" accept=".csv,text/csv" onChange={(e) => pick(e.target.files?.[0] ?? null)} className="block w-full rounded border border-line p-2 text-small file:mr-3 file:rounded file:border-0 file:bg-primary file:px-3 file:py-1.5 file:text-white" />
            {file && file.size > 1024 * 1024 && <p className="mt-1 text-caption text-danger">The file is larger than 1 MB.</p>}</div>
          <div className="flex flex-wrap gap-2"><Button icon={<FileSpreadsheet className="size-4" />} disabled={!file || committed || file.size > 1024 * 1024} loading={run.isPending && run.variables === 'preview'} onClick={() => run.mutate('preview')}>Validate</Button></div>
        </CardBody></Card>
      {res && (
        <Card><CardHeader title={committed ? '3. Import result' : '2. Preview'} />
          <CardBody className="space-y-4">
            <p className="text-small" role="status">{res.total} rows · <b className="text-success">{committed ? `${res.created} created` : `${res.valid} valid`}</b> · <b className={res.invalid ? 'text-danger' : ''}>{res.invalid} with errors</b></p>
            <div className="max-h-[60vh] overflow-auto rounded border border-line-soft">
              <table className="w-full min-w-[560px] text-small">
                <caption className="sr-only">Import rows</caption>
                <thead className="sticky top-0 bg-surface-alt text-left text-caption text-ink-muted"><tr><th className="p-2">Row</th><th className="p-2">Name</th><th className="p-2">Status</th><th className="p-2">{committed ? 'Employee ID / temporary password' : 'Problems'}</th></tr></thead>
                <tbody>
                  {res.rows.map((r) => (
                    <tr key={r.row} className="border-t border-line-soft/60 align-top">
                      <td className="p-2">{r.row}</td><td className="p-2">{r.name}</td><td className="p-2"><StatusBadge status={r.status === 'OK' ? 'ACTIVE' : r.status === 'CREATED' ? 'APPROVED' : 'REJECTED'} /></td>
                      <td className="p-2">{r.status === 'CREATED' ? <span className="font-mono">{r.emp_code} · {r.temporary_password}</span>
                        : r.errors ? <ul className="list-disc pl-4 text-danger">{Object.entries(r.errors).map(([k, v]) => <li key={k}>{k === '_' ? v : `${k.replace(/_/g, ' ')}: ${v}`}</li>)}</ul> : <span className="text-ink-muted">Ready</span>}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            {!committed && <div className="flex flex-wrap items-center gap-3"><Button icon={<Upload className="size-4" />} disabled={res.valid === 0} loading={run.isPending && run.variables === 'commit'} onClick={() => run.mutate('commit')}>Import {res.valid} valid {res.valid === 1 ? 'row' : 'rows'}</Button>{res.invalid > 0 && <span className="text-small text-ink-muted">Rows with errors are skipped; fix them in the file and import again.</span>}</div>}
            {committed && res.created > 0 && <div className="space-y-2 rounded border border-warning/40 bg-warning-soft p-3 text-small"><p>Temporary passwords are shown only now and cannot be retrieved later. Employees must change them at first sign-in.</p><Button variant="outlined" size="sm" icon={<Download className="size-4" />} onClick={() => downloadCredentials(res)}>Download credentials (CSV)</Button></div>}
          </CardBody></Card>
      )}
    </div>
  </>)
}
