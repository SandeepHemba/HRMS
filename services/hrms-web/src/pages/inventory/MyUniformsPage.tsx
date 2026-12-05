import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Plus, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { inventoryApi, type Allocation, type Recovery, type ReplacementRequest, type SizeRow } from '@/lib/api/inventory'
import { fmtDate } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import { titleOpts, useMasters } from './shared'

const REASONS = ['WORN_OUT', 'DAMAGED', 'LOST', 'SIZE_CHANGE']

function RequestModal({ a, onClose }: { a: Allocation; onClose: () => void }) {
  const m = useMasters(); const qc = useQueryClient(); const toast = useToast()
  const item = m.items.find((i) => i.id === a.item_id)
  const [f, setF] = useState({ reason: 'WORN_OUT', qty: '1', size: a.size, note: '' })
  const go = useMutation({ mutationFn: () => inventoryApi.request({ allocation_id: a.id, qty: Number(f.qty), reason: f.reason, requested_size: f.size, note: f.note }),
    onSuccess: () => { toast.success('Replacement request sent'); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  const charge = f.reason === 'DAMAGED' || f.reason === 'LOST'
  return (
    <Modal open onClose={onClose} title={`Request replacement · ${a.item}`} footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={go.isPending} disabled={Number(f.qty) < 1 || Number(f.qty) > a.qty - a.returned_qty} onClick={() => go.mutate()}>Send request</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Reason" placeholder={null} value={f.reason} onChange={(e) => setF({ ...f, reason: e.target.value })} options={titleOpts(REASONS)} />
        <Input label="Quantity" type="number" min={1} max={a.qty - a.returned_qty} value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
        {item?.size_applicable && <Select label="Size needed" value={f.size} onChange={(e) => setF({ ...f, size: e.target.value })} options={item.sizes.map((s) => ({ value: s, label: s }))} />}
        <Input label="Note" wrapperClassName="sm:col-span-2" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
      </div>
      {charge && <p className="mt-3 text-small text-warning">Damaged or lost items are normally chargeable; the cost may be deducted from your salary if the request is approved.</p>}
    </Modal>
  )
}

function ItemsTab() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['inv', 'mine'], queryFn: inventoryApi.myAllocations })
  const [req, setReq] = useState<Allocation | null>(null)
  const confirm = useMutation({ mutationFn: (id: string) => inventoryApi.confirm(id), onSuccess: () => { toast.success('Receipt confirmed'); void qc.invalidateQueries({ queryKey: ['inv', 'mine'] }) }, onError: toast.error })
  const cols: ColumnDef<Allocation, any>[] = [
    { accessorKey: 'item', header: 'Item', meta: { filter: 'text' } }, { id: 'size', header: 'Size', accessorFn: (r) => r.size || '—' }, { accessorKey: 'qty', header: 'Qty' },
    { accessorKey: 'issue_date', header: 'Issued', cell: (c) => fmtDate(c.getValue<string>()) },
    { id: 'next', header: 'Replace after', accessorFn: (r) => r.next_replacement_date, cell: (c) => fmtDate(c.getValue<string | null>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { id: 'conf', header: 'Receipt', accessorFn: (r) => (r.confirmed_at ? 'Confirmed' : 'Awaiting you'), cell: (c) => <Badge tone={c.getValue<string>() === 'Confirmed' ? 'success' : 'warning'} dot>{c.getValue<string>()}</Badge> },
  ]
  return (<>
    <DataTable<Allocation> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="My uniforms" emptyTitle="Nothing issued yet"
      rowActions={(r) => r.status === 'ISSUED' && r.qty > r.returned_qty ? <div className="flex gap-1">{!r.confirmed_at && <Button variant="text" onClick={() => confirm.mutate(r.id)} loading={confirm.isPending && confirm.variables === r.id}>Confirm receipt</Button>}<Button variant="text" onClick={() => setReq(r)}>Replace</Button></div> : null} />
    {req && <RequestModal a={req} onClose={() => setReq(null)} />}
  </>)
}

function RequestsTab() {
  const q = useQuery({ queryKey: ['inv', 'my-requests'], queryFn: inventoryApi.myRequests })
  const cols: ColumnDef<ReplacementRequest, any>[] = [
    { accessorKey: 'item', header: 'Item' }, { accessorKey: 'qty', header: 'Qty' }, { accessorKey: 'reason', header: 'Reason', cell: (c) => titleOpts([c.getValue<string>()])[0]!.label },
    { accessorKey: 'created_at', header: 'Raised', cell: (c) => fmtDate(c.getValue<string>()) },
    { id: 'charge', header: 'Charge', accessorFn: (r) => (r.is_chargeable ? fmtPaise(r.charge_amount_paise) : 'Free') },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> }, { id: 'notes', header: 'Review notes', accessorFn: (r) => r.review_notes ?? '—' },
  ]
  return <DataTable<ReplacementRequest> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No replacement requests" />
}

function RecoveriesTab() {
  const q = useQuery({ queryKey: ['inv', 'my-recoveries'], queryFn: inventoryApi.myRecoveries })
  const cols: ColumnDef<Recovery, any>[] = [
    { accessorKey: 'source_type', header: 'For', cell: (c) => (c.getValue<string>() === 'SCRAP_RETURN' ? 'Returned item (unusable)' : 'Chargeable replacement') },
    { accessorKey: 'amount_paise', header: 'Amount', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'recovered_paise', header: 'Deducted', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'created_at', header: 'Raised', cell: (c) => fmtDate(c.getValue<string>()) }, { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <p className="mb-3 text-small text-ink-muted">Pending amounts are deducted in your next payslip under “Uniform deduction”.</p>
    <DataTable<Recovery> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No salary deductions for uniforms" />
  </>)
}

function SizesCard() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['inv', 'my-sizes'], queryFn: inventoryApi.mySizes })
  const [rows, setRows] = useState<SizeRow[]>([])
  useEffect(() => { if (q.data) setRows(q.data.items) }, [q.data])
  const save = useMutation({ mutationFn: () => inventoryApi.saveMySizes(rows.filter((r) => r.size_key.trim() && r.size.trim())), onSuccess: () => { toast.success('Sizes saved'); void qc.invalidateQueries({ queryKey: ['inv', 'my-sizes'] }) }, onError: toast.error })
  return (
    <Card><CardHeader title="My sizes" subtitle="Used when new items are issued to you." /><CardBody className="space-y-3">
      {rows.length === 0 && <p className="text-small text-ink-muted">No sizes saved yet.</p>}
      {rows.map((r, i) => (
        <div key={i} className="grid grid-cols-[1fr_1fr_auto] items-start gap-2">
          <Input label="Garment" value={r.size_key} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, size_key: e.target.value } : x)))} placeholder="Shirt, Trouser, Shoes…" />
          <Input label="Size" value={r.size} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, size: e.target.value } : x)))} />
          <IconButton label="Remove size" onClick={() => setRows(rows.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>
        </div>))}
      <div className="flex flex-wrap justify-between gap-2"><Button variant="outlined" onClick={() => setRows([...rows, { size_key: '', size: '' }])}><Plus className="size-4" /> Add size</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save sizes</Button></div>
    </CardBody></Card>
  )
}

export function MyUniformsPage() {
  return (<>
    <PageHeader title="My Uniforms" crumbs={[{ label: 'Self service' }]} subtitle="Items issued to you, replacement requests and any salary deductions." />
    <Tabs tabs={[{ id: 'items', label: 'Issued items', content: <ItemsTab /> }, { id: 'req', label: 'Replacement requests', content: <RequestsTab /> }, { id: 'rec', label: 'Deductions', content: <RecoveriesTab /> }, { id: 'sizes', label: 'Sizes', content: <SizesCard /> }]} />
  </>)
}
