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
import { PageLoader } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type Decl, type DeclLine, type ProofMode } from '@/lib/api/payroll'
import { fmtDateTime } from '@/lib/format'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { ProofList, SECTION_LABEL } from './TaxProofs'

const REFRESH = 15_000
const MODES: { value: ProofMode; label: string }[] = [
  { value: 'OFF', label: 'Off — pending amounts count' },
  { value: 'Q4', label: 'Q4 — proofs needed Jan to Mar' },
  { value: 'ON', label: 'On — proofs needed now' },
]

export function TdsQueuePage() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('PENDING')
  const [sel, setSel] = useState<Decl | null>(null)
  const q = useQuery({ queryKey: ['payroll', 'decls', status], queryFn: () => payrollApi.decls({ status: status || undefined }), refetchInterval: REFRESH })
  const mode = useQuery({ queryKey: ['payroll', 'proof-mode'], queryFn: payrollApi.proofSettings })
  const setMode = useMutation({ mutationFn: (m: ProofMode) => payrollApi.setProofSettings({ financial_year: mode.data!.financial_year, mode: m }),
    onSuccess: () => { toast.success('Actual-proof mode saved. Draft payroll recalculated.'); void qc.invalidateQueries({ queryKey: ['payroll'] }) }, onError: toast.error })
  const cols: ColumnDef<Decl, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Name', meta: { filter: 'text' } },
    { accessorKey: 'financial_year', header: 'FY' }, { accessorKey: 'regime', header: 'Regime' },
    { accessorKey: 'declared_total_paise', header: 'Declared', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Decl) => r.declared_total_paise / 100 } },
    { accessorKey: 'verified_total_paise', header: 'Approved', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Decl) => r.verified_total_paise / 100 } },
    { accessorKey: 'verification_status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <PageHeader title="Tax Proof Review" crumbs={[{ label: 'Payroll' }]} subtitle="Approved amounts are used for tax. The list refreshes by itself." />
    <div className="mb-4 max-w-sm">
      <Select label="Actual-proof mode" placeholder={null} value={mode.data?.mode ?? 'OFF'} disabled={!mode.data || setMode.isPending}
        onChange={(e) => setMode.mutate(e.target.value as ProofMode)} options={MODES} />
    </div>
    <DataTable<Decl> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Tax declarations"
      toolbar={<Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-40" value={status} onChange={(e) => setStatus(e.target.value)} options={['PENDING', 'VERIFIED', 'REJECTED'].map((v) => ({ value: v, label: v.toLowerCase() }))} />}
      rowActions={(r) => <IconButton label={`Review ${r.employee_name}`} onClick={() => setSel(r)}><Eye className="size-4" /></IconButton>} />
    <Modal size="lg" open={!!sel} onClose={() => setSel(null)} title={sel ? `${sel.employee_name} · ${sel.financial_year} · ${sel.regime} regime` : ''}
      footer={<Button variant="text" onClick={() => setSel(null)}>Close</Button>}>
      {sel && <Review id={sel.id} />}
    </Modal>
  </>)
}

function Review({ id }: { id: string }) {
  const q = useQuery({ queryKey: ['payroll', 'decl', id], queryFn: () => payrollApi.decl(id), refetchInterval: REFRESH })
  if (!q.data) return <PageLoader />
  const d = q.data
  return (
    <div className="space-y-3">
      <p className="text-small text-ink-muted">Declared {fmtPaise(d.declared_total_paise)} · approved so far {fmtPaise(d.verified_total_paise)}
        {d.declarations.landlord_pan && <> · landlord PAN <span className="font-medium text-ink">{d.declarations.landlord_pan}</span></>}</p>
      {(d.lines ?? []).map((l) => <ReviewLine key={l.section} id={id} line={l} />)}
      {(d.lines ?? []).length === 0 && <p className="text-small">No amounts were declared.</p>}
    </div>
  )
}

function ReviewLine({ id, line }: { id: string; line: DeclLine }) {
  const qc = useQueryClient(); const toast = useToast()
  const [amount, setAmount] = useState(paiseToRupees(line.verified_paise ?? line.declared_paise))
  const [remarks, setRemarks] = useState(line.reviewer_remarks ?? '')
  const paise = rupeesToPaise(amount || 'x')
  const decide = useMutation({
    mutationFn: (status: 'APPROVED' | 'REJECTED') => payrollApi.reviewLine(id, line.section, { status, remarks, verified_paise: status === 'APPROVED' ? paise : undefined }),
    onSuccess: (d, status) => {
      toast.success(`${SECTION_LABEL[line.section]} ${status.toLowerCase()}`)
      qc.setQueryData(['payroll', 'decl', id], d)
      void qc.invalidateQueries({ queryKey: ['payroll', 'decls'] })
    }, onError: toast.error,
  })
  const hra = line.section === 'HRA'
  const over = paise > line.declared_paise
  return (
    <section aria-label={SECTION_LABEL[line.section]} className="rounded border border-line-soft p-3">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="font-medium">{SECTION_LABEL[line.section]}</h3><StatusBadge status={line.status} />
      </div>
      <p className="mb-2 text-small text-ink-muted">Declared {fmtPaise(line.declared_paise)}{hra && ` (exemption ${fmtPaise(line.declared_eligible_paise)})`}
        {line.status === 'APPROVED' && ` · approved ${fmtPaise(line.verified_paise ?? 0)}${hra ? ` (exemption ${fmtPaise(line.verified_eligible_paise ?? 0)})` : ''}`}</p>
      <ProofList proofs={line.proofs} own={false} />
      <div className="mt-3 grid gap-3 sm:grid-cols-2">
        <Input label={hra ? 'Approved annual rent (₹)' : 'Approved amount (₹)'} inputMode="decimal" value={amount} onChange={(e) => setAmount(e.target.value)} error={amount && Number.isNaN(paise) ? 'Enter a valid amount' : over ? `Cannot be more than the declared ${fmtPaise(line.declared_paise)}` : undefined} />
        <Input label="Remarks" value={remarks} maxLength={300} onChange={(e) => setRemarks(e.target.value)} hint="Required when rejecting" />
      </div>
      <div className="mt-2 flex flex-wrap items-center justify-between gap-2">
        <span className="text-caption text-ink-muted">{line.reviewed_at ? `Reviewed by ${line.reviewed_by_name || 'HR'} on ${fmtDateTime(line.reviewed_at)}` : 'Not reviewed yet'}</span>
        <div className="flex gap-2">
          <Button size="sm" variant="danger" loading={decide.isPending} disabled={remarks.trim().length < 3} onClick={() => decide.mutate('REJECTED')}>Reject</Button>
          <Button size="sm" loading={decide.isPending} disabled={Number.isNaN(paise) || over} onClick={() => decide.mutate('APPROVED')}>Approve</Button>
        </div>
      </div>
    </section>
  )
}
