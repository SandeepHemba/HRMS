import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Eye } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type Decl } from '@/lib/api/payroll'
import { fmtPaise } from '@/lib/money'

export const DECL_ROWS: [keyof Decl['declarations'], string][] = [['sec_80c_paise', 'Section 80C'], ['sec_80d_paise', 'Section 80D'], ['nps_80ccd1b_paise', 'NPS 80CCD(1B)'], ['hra_rent_annual_paise', 'Annual rent paid'], ['hra_exemption_paise', 'HRA exemption (derived)'], ['other_paise', 'Other']]

export function TdsQueuePage() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('PENDING')
  const [sel, setSel] = useState<Decl | null>(null)
  const [remarks, setRemarks] = useState('')
  const q = useQuery({ queryKey: ['payroll', 'decls', status], queryFn: () => payrollApi.decls({ status: status || undefined }) })
  const decide = useMutation({ mutationFn: (s: 'VERIFIED' | 'REJECTED') => payrollApi.verifyDecl(sel!.id, { status: s, remarks }),
    onSuccess: () => { toast.success('Declaration updated'); setSel(null); setRemarks(''); void qc.invalidateQueries({ queryKey: ['payroll', 'decls'] }) }, onError: toast.error })
  const cols: ColumnDef<Decl, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Name', meta: { filter: 'text' } },
    { accessorKey: 'financial_year', header: 'FY' }, { accessorKey: 'regime', header: 'Regime' },
    { accessorKey: 'declared_total_paise', header: 'Declared', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Decl) => r.declared_total_paise / 100 } },
    { accessorKey: 'verification_status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <PageHeader title="TDS Declarations" crumbs={[{ label: 'Payroll' }]} subtitle="Verified figures are used for tax; pending declarations are used provisionally." />
    <DataTable<Decl> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="TDS declarations"
      toolbar={<Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-40" value={status} onChange={(e) => setStatus(e.target.value)} options={['PENDING', 'VERIFIED', 'REJECTED'].map((v) => ({ value: v, label: v.toLowerCase() }))} />}
      rowActions={(r) => <IconButton label={`Review ${r.employee_name}`} onClick={() => { setSel(r); setRemarks(r.remarks ?? '') }}><Eye className="size-4" /></IconButton>} />
    <Modal open={!!sel} onClose={() => setSel(null)} title={sel ? `${sel.employee_name} · ${sel.financial_year} · ${sel.regime} regime` : ''}
      footer={<><Button variant="text" onClick={() => setSel(null)}>Close</Button><Button variant="danger" loading={decide.isPending} onClick={() => decide.mutate('REJECTED')} disabled={!remarks.trim()}>Reject</Button><Button loading={decide.isPending} onClick={() => decide.mutate('VERIFIED')}>Verify</Button></>}>
      {sel && <><table className="mb-4 w-full text-small"><caption className="sr-only">Declared figures</caption><tbody>{DECL_ROWS.map(([k, l]) => (<tr key={k} className="border-b border-line-soft/60"><td className="py-1.5">{l}</td><td className="py-1.5 text-right tabular-nums">{fmtPaise(Number(sel.declarations[k] ?? 0))}</td></tr>))}</tbody></table>
        <Input label="Remarks" value={remarks} onChange={(e) => setRemarks(e.target.value)} hint="Required when rejecting" /></>}
    </Modal>
  </>)
}
