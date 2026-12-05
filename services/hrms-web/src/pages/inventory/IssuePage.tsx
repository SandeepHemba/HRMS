import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Plus, Shirt, Trash2 } from 'lucide-react'
import { useEffect, useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { employeeApi } from '@/lib/api/endpoints'
import { inventoryApi, type Allocation, type Entitlement, type SizeRow } from '@/lib/api/inventory'
import type { Employee } from '@/lib/api/types'
import { fmtDate, fullName, todayIso } from '@/lib/format'
import { rupeesToPaise } from '@/lib/money'
import { useDesignations, useMasters } from './shared'

function IssueForm({ emp, onDone }: { emp: Employee; onDone: () => void }) {
  const m = useMasters(); const qc = useQueryClient(); const toast = useToast()
  const [f, setF] = useState({ item_id: '', store_id: '', size: '', qty: '1', issue_date: todayIso(), note: '' })
  const item = m.items.find((i) => i.id === f.item_id)
  const go = useMutation({ mutationFn: () => inventoryApi.issue({ employee_id: emp.id, item_id: f.item_id, store_id: f.store_id, size: f.size, qty: Number(f.qty), issue_date: f.issue_date, note: f.note }),
    onSuccess: () => { toast.success('Issued'); void qc.invalidateQueries({ queryKey: ['inv'] }); onDone() }, onError: toast.error })
  return (
    <div className="grid gap-4 sm:grid-cols-2">
      <Select label="Item" required value={f.item_id} onChange={(e) => setF({ ...f, item_id: e.target.value, size: '' })} options={m.items.filter((i) => i.is_active).map((i) => ({ value: i.id, label: `${i.name} (${i.code})` }))} />
      <Select label="From store" required value={f.store_id} onChange={(e) => setF({ ...f, store_id: e.target.value })} options={m.stores.filter((s) => s.is_active).map((s) => ({ value: s.id, label: s.name }))} />
      {item?.size_applicable && <Select label="Size" required value={f.size} onChange={(e) => setF({ ...f, size: e.target.value })} options={item.sizes.map((s) => ({ value: s, label: s }))} />}
      <Input label="Quantity" type="number" min={1} value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
      <DatePicker label="Issue date" value={f.issue_date} onChange={(e) => setF({ ...f, issue_date: e.target.value })} />
      <Input label="Note" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
      <div className="sm:col-span-2 flex justify-end"><Button loading={go.isPending} disabled={!f.item_id || !f.store_id || (item?.size_applicable && !f.size) || Number(f.qty) < 1} onClick={() => go.mutate()}>Issue</Button></div>
    </div>
  )
}

function ReturnModal({ a, onClose }: { a: Allocation; onClose: () => void }) {
  const qc = useQueryClient(); const toast = useToast()
  const out = a.qty - a.returned_qty
  const [f, setF] = useState({ qty: String(out), action: 'RESTOCK', note: '', chargeable: false, amount: '' })
  const amt = rupeesToPaise(f.amount || '0')
  const go = useMutation({ mutationFn: () => inventoryApi.returnItem(a.id, { qty: Number(f.qty), action: f.action, note: f.note, chargeable: f.action === 'SCRAP' && f.chargeable, amount_paise: f.chargeable && f.amount ? amt : 0 }),
    onSuccess: () => { toast.success(f.action === 'RESTOCK' ? 'Returned to stock' : f.chargeable ? 'Scrapped, recovery queued for payroll' : 'Scrapped'); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  return (
    <Modal open onClose={onClose} title={`Return ${a.item}${a.size ? ` (${a.size})` : ''}`} footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={go.isPending} disabled={Number.isNaN(amt) || Number(f.qty) < 1 || Number(f.qty) > out} onClick={() => go.mutate()}>Record return</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label={`Quantity (max ${out})`} type="number" min={1} max={out} value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
        <Select label="Condition" placeholder={null} value={f.action} onChange={(e) => setF({ ...f, action: e.target.value })} options={[{ value: 'RESTOCK', label: 'Good: back to stock' }, { value: 'SCRAP', label: 'Unusable: scrap' }]} />
        {f.action === 'SCRAP' && <>
          <Checkbox label="Chargeable to employee" hint="Recovered from salary through payroll" checked={f.chargeable} onChange={(e) => setF({ ...f, chargeable: e.target.checked })} />
          {f.chargeable && <Input label="Amount (₹)" inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} hint="Leave empty for unit cost × quantity" error={Number.isNaN(amt) ? 'Enter an amount like 150.00' : undefined} />}
        </>}
        <Input label="Note" wrapperClassName="sm:col-span-2" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
      </div>
    </Modal>
  )
}

function ExchangeModal({ a, onClose }: { a: Allocation; onClose: () => void }) {
  const m = useMasters(); const qc = useQueryClient(); const toast = useToast()
  const out = a.qty - a.returned_qty
  const item = m.items.find((i) => i.id === a.item_id)
  const [f, setF] = useState({ qty: String(out), size: '', cond: 'RESTOCK', chargeable: false, amount: '', note: '' })
  const amt = rupeesToPaise(f.amount || '0')
  const go = useMutation({ mutationFn: () => inventoryApi.exchange(a.id, { qty: Number(f.qty), new_size: f.size, return_condition: f.cond as 'RESTOCK' | 'SCRAP', chargeable: f.cond === 'SCRAP' && f.chargeable, amount_paise: f.chargeable && f.amount ? amt : 0, note: f.note }),
    onSuccess: () => { toast.success('Exchanged'); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  return (
    <Modal open onClose={onClose} title={`Exchange ${a.item}${a.size ? ` (${a.size})` : ''}`} footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={go.isPending} disabled={!f.size || Number.isNaN(amt) || Number(f.qty) < 1 || Number(f.qty) > out} onClick={() => go.mutate()}>Exchange</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label={`Quantity (max ${out})`} type="number" min={1} max={out} value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
        <Select label="New size" required value={f.size} onChange={(e) => setF({ ...f, size: e.target.value })} options={(item?.sizes ?? []).filter((s) => s !== a.size).map((s) => ({ value: s, label: s }))} />
        <Select label="Returned unit" placeholder={null} value={f.cond} onChange={(e) => setF({ ...f, cond: e.target.value })} options={[{ value: 'RESTOCK', label: 'Good: back to stock' }, { value: 'SCRAP', label: 'Unusable: scrap' }]} wrapperClassName="sm:col-span-2" />
        {f.cond === 'SCRAP' && <>
          <Checkbox label="Chargeable to employee" hint="Recovered from salary through payroll" checked={f.chargeable} onChange={(e) => setF({ ...f, chargeable: e.target.checked })} />
          {f.chargeable && <Input label="Amount (₹)" inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} hint="Leave empty for unit cost × quantity" error={Number.isNaN(amt) ? 'Enter an amount like 150.00' : undefined} />}
        </>}
        <Input label="Note" wrapperClassName="sm:col-span-2" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
      </div>
    </Modal>
  )
}

function DamageModal({ a, onClose }: { a: Allocation; onClose: () => void }) {
  const qc = useQueryClient(); const toast = useToast()
  const out = a.qty - a.returned_qty
  const [f, setF] = useState({ qty: String(out), kind: 'DAMAGED', chargeable: false, amount: '', note: '' })
  const amt = rupeesToPaise(f.amount || '0')
  const go = useMutation({ mutationFn: () => inventoryApi.damageLoss(a.id, { kind: f.kind as 'DAMAGED' | 'LOST', qty: Number(f.qty), chargeable: f.chargeable, amount_paise: f.chargeable && f.amount ? amt : 0, note: f.note }),
    onSuccess: () => { toast.success(f.chargeable ? 'Recorded, recovery queued for payroll' : 'Recorded'); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  return (
    <Modal open onClose={onClose} title={`Damage / loss: ${a.item}${a.size ? ` (${a.size})` : ''}`} footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={go.isPending} disabled={Number.isNaN(amt) || Number(f.qty) < 1 || Number(f.qty) > out} onClick={() => go.mutate()}>Record</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label={`Quantity (max ${out})`} type="number" min={1} max={out} value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
        <Select label="What happened" placeholder={null} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} options={[{ value: 'DAMAGED', label: 'Damaged beyond use' }, { value: 'LOST', label: 'Lost' }]} />
        <Checkbox label="Chargeable to employee" hint="Recovered from salary through payroll" checked={f.chargeable} onChange={(e) => setF({ ...f, chargeable: e.target.checked })} />
        {f.chargeable && <Input label="Amount (₹)" inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} hint="Leave empty for unit cost × quantity" error={Number.isNaN(amt) ? 'Enter an amount like 150.00' : undefined} />}
        <Input label="Note" wrapperClassName="sm:col-span-2" value={f.note} onChange={(e) => setF({ ...f, note: e.target.value })} />
      </div>
    </Modal>
  )
}

function SizesEditor({ emp }: { emp: Employee }) {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['inv', 'sizes', emp.id], queryFn: () => inventoryApi.sizes(emp.id) })
  const [rows, setRows] = useState<SizeRow[]>([])
  useEffect(() => { if (q.data) setRows(q.data.items) }, [q.data])
  const save = useMutation({ mutationFn: () => inventoryApi.saveSizes(emp.id, rows.filter((r) => r.size_key.trim() && r.size.trim())), onSuccess: () => { toast.success('Sizes saved'); void qc.invalidateQueries({ queryKey: ['inv', 'sizes'] }) }, onError: toast.error })
  return (
    <div className="space-y-3">
      {rows.map((r, i) => (
        <div key={i} className="grid grid-cols-[1fr_1fr_auto] items-start gap-2">
          <Input label="Garment" value={r.size_key} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, size_key: e.target.value } : x)))} />
          <Input label="Size" value={r.size} onChange={(e) => setRows(rows.map((x, j) => (j === i ? { ...x, size: e.target.value } : x)))} />
          <IconButton label="Remove size" onClick={() => setRows(rows.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>
        </div>))}
      <div className="flex flex-wrap justify-between gap-2"><Button variant="outlined" onClick={() => setRows([...rows, { size_key: '', size: '' }])}><Plus className="size-4" /> Add size</Button><Button loading={save.isPending} onClick={() => save.mutate()}>Save sizes</Button></div>
    </div>
  )
}

function EmployeePanel({ emp }: { emp: Employee }) {
  const q = useQuery({ queryKey: ['inv', 'allocations', emp.id], queryFn: () => inventoryApi.allocations({ employee_id: emp.id }) })
  const [ret, setRet] = useState<Allocation | null>(null)
  const [exc, setExc] = useState<Allocation | null>(null)
  const [dmg, setDmg] = useState<Allocation | null>(null)
  const [issue, setIssue] = useState(false)
  const cols: ColumnDef<Allocation, any>[] = [
    { accessorKey: 'item', header: 'Item', meta: { filter: 'text' } }, { id: 'size', header: 'Size', accessorFn: (r) => r.size || '—' }, { accessorKey: 'qty', header: 'Qty' }, { accessorKey: 'returned_qty', header: 'Returned' },
    { accessorKey: 'issue_date', header: 'Issued', cell: (c) => fmtDate(c.getValue<string>()) },
    { id: 'next', header: 'Next due', accessorFn: (r) => r.next_replacement_date, cell: (c) => fmtDate(c.getValue<string | null>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (
    <div className="space-y-3">
      <div className="flex justify-end"><Button onClick={() => setIssue(!issue)}>{issue ? 'Hide issue form' : 'Issue item'}</Button></div>
      {issue && <IssueForm emp={emp} onDone={() => setIssue(false)} />}
      <DataTable<Allocation> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id}
        rowActions={(r) => r.status !== 'RETURNED' && r.qty > r.returned_qty ? <div className="flex flex-wrap justify-end"><Button variant="text" onClick={() => setRet(r)}>Return</Button><Button variant="text" onClick={() => setExc(r)}>Exchange</Button><Button variant="text" onClick={() => setDmg(r)}>Damage / loss</Button></div> : null} />
      {ret && <ReturnModal a={ret} onClose={() => setRet(null)} />}
      {exc && <ExchangeModal a={exc} onClose={() => setExc(null)} />}
      {dmg && <DamageModal a={dmg} onClose={() => setDmg(null)} />}
    </div>
  )
}

function AllocationsTab() {
  const [sel, setSel] = useState<Employee | null>(null)
  const q = useQuery({ queryKey: ['employees', 'inv-list'], queryFn: () => employeeApi.list({ status: 'ACTIVE', page_size: 100 }) })
  const cols: ColumnDef<Employee, any>[] = [
    { accessorKey: 'emp_code', header: 'Employee ID', meta: { filter: 'text' } }, { id: 'name', header: 'Name', accessorFn: (r) => fullName(r), meta: { filter: 'text' } },
    { accessorKey: 'designation', header: 'Designation' }, { accessorKey: 'department', header: 'Department' },
  ]
  return (<>
    <DataTable<Employee> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Uniform employees"
      rowActions={(r) => <IconButton label={`Uniforms of ${fullName(r)}`} onClick={() => setSel(r)}><Shirt className="size-4" /></IconButton>} />
    <Modal open={!!sel} onClose={() => setSel(null)} size="lg" title={sel ? `${fullName(sel)} · ${sel.emp_code}` : ''}>
      {sel && <Tabs tabs={[{ id: 'a', label: 'Issued items', content: <EmployeePanel emp={sel} /> }, { id: 's', label: 'Sizes', content: <SizesEditor emp={sel} /> }]} />}
    </Modal>
  </>)
}

function EntitlementsTab() {
  const m = useMasters(); const des = useDesignations(); const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['inv', 'entitlements'], queryFn: inventoryApi.entitlements })
  const [open, setOpen] = useState(false)
  const [f, setF] = useState({ designation_id: '', item_id: '', qty: '2', cycle_days: '180' })
  const add = useMutation({ mutationFn: () => inventoryApi.addEntitlement({ designation_id: f.designation_id, item_id: f.item_id, qty: Number(f.qty), cycle_days: Number(f.cycle_days) }),
    onSuccess: () => { toast.success('Entitlement saved'); setOpen(false); void qc.invalidateQueries({ queryKey: ['inv', 'entitlements'] }) }, onError: toast.error })
  const del = useMutation({ mutationFn: (id: string) => inventoryApi.delEntitlement(id), onSuccess: () => { toast.success('Entitlement removed'); void qc.invalidateQueries({ queryKey: ['inv', 'entitlements'] }) }, onError: toast.error })
  const cols: ColumnDef<Entitlement, any>[] = [
    { accessorKey: 'designation', header: 'Designation', meta: { filter: 'text' } }, { accessorKey: 'item', header: 'Item', meta: { filter: 'text' } }, { accessorKey: 'qty', header: 'Qty per cycle' },
    { accessorKey: 'cycle_days', header: 'Replace every (days)' },
  ]
  return (<>
    <DataTable<Entitlement> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Entitlements" onAdd={() => setOpen(true)} addLabel="Add entitlement"
      rowActions={(r) => <IconButton label={`Remove ${r.item} entitlement`} onClick={() => del.mutate(r.id)}><Trash2 className="size-4" /></IconButton>} />
    <Modal open={open} onClose={() => setOpen(false)} title="Add entitlement" footer={<><Button variant="text" onClick={() => setOpen(false)}>Cancel</Button><Button loading={add.isPending} disabled={!f.designation_id || !f.item_id} onClick={() => add.mutate()}>Save</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Designation" required value={f.designation_id} onChange={(e) => setF({ ...f, designation_id: e.target.value })} options={(des.data?.items ?? []).map((d) => ({ value: d.id, label: d.name }))} />
        <Select label="Item" required value={f.item_id} onChange={(e) => setF({ ...f, item_id: e.target.value })} options={m.items.filter((i) => i.is_active).map((i) => ({ value: i.id, label: i.name }))} />
        <Input label="Quantity per cycle" type="number" min={1} value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
        <Input label="Replace every (days)" type="number" min={1} value={f.cycle_days} onChange={(e) => setF({ ...f, cycle_days: e.target.value })} />
      </div>
    </Modal>
  </>)
}

export function InventoryIssuePage() {
  return (<>
    <PageHeader title="Issue & Returns" crumbs={[{ label: 'Uniform & Inventory' }]} subtitle="Issue items to employees, take returns, and set what each designation is entitled to." />
    <Tabs tabs={[{ id: 'emp', label: 'Employees', content: <AllocationsTab /> }, { id: 'ent', label: 'Entitlements', content: <EntitlementsTab /> }]} />
  </>)
}
