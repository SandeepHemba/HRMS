import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Eye, HandCoins } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { inventoryApi, type Recovery, type ReplacementRequest } from '@/lib/api/inventory'
import { fmtDate } from '@/lib/format'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { titleOpts, useMasters } from './shared'

const label = (s: string) => titleOpts([s])[0]!.label

function ReviewModal({ r, onClose }: { r: ReplacementRequest; onClose: () => void }) {
  const m = useMasters(); const qc = useQueryClient(); const toast = useToast()
  const item = m.items.find((i) => i.id === r.item_id)
  const [f, setF] = useState({ chargeable: r.is_chargeable, amount: paiseToRupees(r.charge_amount_paise || (item?.unit_cost_paise ?? 0) * r.qty), issue: true, store_id: '', notes: '' })
  const amt = rupeesToPaise(f.amount || '0')
  const done = r.status !== 'PENDING'
  const go = useMutation({ mutationFn: (a: 'approve' | 'reject') => inventoryApi.decide(r.id, a, a === 'approve'
    ? { is_chargeable: f.chargeable, charge_amount_paise: f.chargeable ? amt : 0, issue_replacement: f.issue, store_id: f.issue ? f.store_id : undefined, review_notes: f.notes }
    : { review_notes: f.notes }),
  onSuccess: (_, a) => { toast.success(a === 'approve' ? (f.issue ? 'Approved and replacement issued' : 'Approved') : 'Request rejected'); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  return (
    <Modal open onClose={onClose} title={`${r.employee_name} · ${r.item}`}
      footer={done ? <Button variant="text" onClick={onClose}>Close</Button> : <><Button variant="text" onClick={onClose}>Cancel</Button>
        <Button variant="danger" loading={go.isPending} disabled={!f.notes.trim()} onClick={() => go.mutate('reject')}>Reject</Button>
        <Button loading={go.isPending} disabled={Number.isNaN(amt) || (f.issue && !f.store_id)} onClick={() => go.mutate('approve')}>Approve</Button></>}>
      <dl className="mb-4 grid grid-cols-2 gap-x-4 gap-y-1 text-small">
        <dt className="text-ink-muted">Reason</dt><dd>{label(r.reason)}</dd><dt className="text-ink-muted">Quantity</dt><dd>{r.qty}</dd>
        <dt className="text-ink-muted">Requested size</dt><dd>{r.requested_size || '—'}</dd><dt className="text-ink-muted">Employee note</dt><dd>{r.employee_note ?? '—'}</dd>
        <dt className="text-ink-muted">Status</dt><dd><StatusBadge status={r.status} /></dd>{r.review_notes && <><dt className="text-ink-muted">Review notes</dt><dd>{r.review_notes}</dd></>}
      </dl>
      {!done && <div className="grid gap-4 sm:grid-cols-2">
        <Checkbox label="Chargeable to employee" hint="Recovered from salary" checked={f.chargeable} onChange={(e) => setF({ ...f, chargeable: e.target.checked })} />
        {f.chargeable && <Input label="Charge (₹)" inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} error={Number.isNaN(amt) ? 'Enter an amount like 450.00' : undefined} />}
        <Checkbox label="Issue the replacement now" checked={f.issue} onChange={(e) => setF({ ...f, issue: e.target.checked })} />
        {f.issue && <Select label="From store" required value={f.store_id} onChange={(e) => setF({ ...f, store_id: e.target.value })} options={m.stores.filter((s) => s.is_active).map((s) => ({ value: s.id, label: s.name }))} />}
        <Input label="Review notes" wrapperClassName="sm:col-span-2" value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} hint="Required when rejecting" />
      </div>}
    </Modal>
  )
}

function RequestsTab() {
  const [status, setStatus] = useState('PENDING'); const [sel, setSel] = useState<ReplacementRequest | null>(null)
  const q = useQuery({ queryKey: ['inv', 'requests', status], queryFn: () => inventoryApi.requests(status || undefined) })
  const cols: ColumnDef<ReplacementRequest, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } }, { accessorKey: 'item', header: 'Item' },
    { accessorKey: 'qty', header: 'Qty' }, { accessorKey: 'reason', header: 'Reason', cell: (c) => label(c.getValue<string>()), meta: { exportValue: (r: ReplacementRequest) => label(r.reason) } },
    { accessorKey: 'is_chargeable', header: 'Charge', cell: (c) => (c.getValue<boolean>() ? <Badge tone="warning">Chargeable</Badge> : <Badge>Free</Badge>), meta: { exportValue: (r: ReplacementRequest) => (r.is_chargeable ? 'Chargeable' : 'Free') } },
    { accessorKey: 'created_at', header: 'Raised', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <DataTable<ReplacementRequest> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Replacement requests"
      toolbar={<Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-44" value={status} onChange={(e) => setStatus(e.target.value)} options={titleOpts(['PENDING', 'APPROVED', 'FULFILLED', 'REJECTED'])} />}
      rowActions={(r) => <IconButton label={`Review request from ${r.employee_name}`} onClick={() => setSel(r)}><Eye className="size-4" /></IconButton>} />
    {sel && <ReviewModal r={sel} onClose={() => setSel(null)} />}
  </>)
}

function RecoveriesTab() {
  const qc = useQueryClient(); const toast = useToast()
  const [status, setStatus] = useState('PENDING'); const [sel, setSel] = useState<Recovery | null>(null); const [reason, setReason] = useState('')
  const q = useQuery({ queryKey: ['inv', 'recoveries', status], queryFn: () => inventoryApi.recoveries(status || undefined) })
  const waive = useMutation({ mutationFn: () => inventoryApi.waive(sel!.id, reason), onSuccess: () => { toast.success('Recovery waived'); setSel(null); setReason(''); void qc.invalidateQueries({ queryKey: ['inv', 'recoveries'] }) }, onError: toast.error })
  const cols: ColumnDef<Recovery, any>[] = [
    { accessorKey: 'emp_code', header: 'ID', meta: { filter: 'text' } }, { accessorKey: 'employee_name', header: 'Employee', meta: { filter: 'text' } },
    { accessorKey: 'source_type', header: 'Source', cell: (c) => label(c.getValue<string>()), meta: { exportValue: (r: Recovery) => label(r.source_type) } },
    { accessorKey: 'amount_paise', header: 'Amount', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Recovery) => r.amount_paise / 100 } },
    { accessorKey: 'recovered_paise', header: 'Recovered', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Recovery) => r.recovered_paise / 100 } },
    { accessorKey: 'created_at', header: 'Raised', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <p className="mb-3 text-small text-ink-muted">Pending recoveries are picked up by the next payroll run and shown as the Uniform deduction; they are marked deducted when that run is locked.</p>
    <DataTable<Recovery> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Salary recoveries"
      toolbar={<Select label="Status" placeholder="All" wrapperClassName="w-full sm:w-44" value={status} onChange={(e) => setStatus(e.target.value)} options={titleOpts(['PENDING', 'DEDUCTED', 'WAIVED'])} />}
      rowActions={(r) => r.status === 'PENDING' ? <IconButton label={`Waive recovery for ${r.employee_name}`} onClick={() => setSel(r)}><HandCoins className="size-4" /></IconButton> : null} />
    <Modal open={!!sel} onClose={() => setSel(null)} title={sel ? `Waive ${fmtPaise(sel.amount_paise)} · ${sel.employee_name}` : ''}
      footer={<><Button variant="text" onClick={() => setSel(null)}>Cancel</Button><Button variant="danger" loading={waive.isPending} disabled={!reason.trim()} onClick={() => waive.mutate()}>Waive</Button></>}>
      <Input label="Reason" required value={reason} onChange={(e) => setReason(e.target.value)} hint="Kept in the audit trail. A recovery already reserved by an open payroll run cannot be waived." />
    </Modal>
  </>)
}

export function InventoryRequestsPage() {
  return (<>
    <PageHeader title="Replacements & Recoveries" crumbs={[{ label: 'Uniform & Inventory' }]} subtitle="Review replacement requests and manage amounts to be recovered from salary." />
    <Tabs tabs={[{ id: 'req', label: 'Replacement requests', content: <RequestsTab /> }, { id: 'rec', label: 'Salary recoveries', content: <RecoveriesTab /> }]} />
  </>)
}
