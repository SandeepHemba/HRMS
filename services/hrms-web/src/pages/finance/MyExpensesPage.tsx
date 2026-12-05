import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { FileUploader } from '@/components/data/FileUploader'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { DatePicker } from '@/components/ui/DatePicker'
import { Drawer } from '@/components/ui/Drawer'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { financeApi, perKmAmount, type Advance, type Claim, type ExpenseHead } from '@/lib/api/finance'
import { fmtDate, todayIso } from '@/lib/format'
import { fmtPaise, rupeesToPaise } from '@/lib/money'
import { ClaimLines, KV, RupeeInput, ReceiptLink, ViewButton, label } from './shared'

interface Draft { head: string; date: string; desc: string; km: string; amount: string }
const blank = (): Draft => ({ head: '', date: todayIso(), desc: '', km: '', amount: '' })

function lineAmount(d: Draft, h?: ExpenseHead): number {
  if (!h) return 0
  if (h.expense_type === 'TRAVEL_PER_KM') return perKmAmount(Number(d.km) || 0, h.rate_per_km_paise)
  if (h.expense_type === 'TRAVEL_FIXED_ALLOWANCE') return h.fixed_allowance_paise
  const p = rupeesToPaise(d.amount)
  return Number.isNaN(p) ? 0 : p
}

function Claims() {
  const qc = useQueryClient(); const toast = useToast()
  const claims = useQuery({ queryKey: ['fin', 'claims', 'mine'], queryFn: () => financeApi.claims('mine') })
  const heads = useQuery({ queryKey: ['fin', 'expense-heads', 'mine'], queryFn: () => financeApi.expenseHeads('mine') })
  const advs = useQuery({ queryKey: ['fin', 'advances', 'mine'], queryFn: () => financeApi.advances('mine') })
  const [open, setOpen] = useState(false)
  const [title, setTitle] = useState(''); const [advance, setAdvance] = useState(''); const [rows, setRows] = useState<Draft[]>([blank()])
  const [sel, setSel] = useState<string | null>(null)
  const one = useQuery({ queryKey: ['fin', 'claim', 'mine', sel], queryFn: () => financeApi.claim('mine', sel!), enabled: !!sel })
  const hs = heads.data?.items.filter((h) => h.is_active) ?? []
  const hm = new Map(hs.map((h) => [h.id, h]))
  const total = rows.reduce((s, r) => s + lineAmount(r, hm.get(r.head)), 0)
  const refresh = () => void qc.invalidateQueries({ queryKey: ['fin'] })
  const create = useMutation({
    mutationFn: () => financeApi.createClaim({ title, program_advance_id: advance || null, lines: rows.map((r) => {
      const h = hm.get(r.head)!
      return { expense_head_id: r.head, expense_date: r.date, description: r.desc || undefined, distance_km: h.expense_type === 'TRAVEL_PER_KM' ? Number(r.km) : undefined,
        amount_paise: h.expense_type === 'TRAVEL_PER_KM' || h.expense_type === 'TRAVEL_FIXED_ALLOWANCE' ? undefined : lineAmount(r, h) } }) }),
    onSuccess: (c) => { toast.success('Draft saved: attach receipts, then submit'); setOpen(false); setSel(c.id); refresh() }, onError: toast.error })
  const submit = useMutation({ mutationFn: () => financeApi.submitClaim(sel!), onSuccess: () => { toast.success('Submitted for approval'); refresh() }, onError: toast.error })
  const upload = useMutation({ mutationFn: (v: { line: string; file: File }) => financeApi.uploadReceipt(sel!, v.line, v.file), onSuccess: () => { toast.success('Receipt attached'); refresh() }, onError: toast.error })
  const set = (i: number, p: Partial<Draft>) => setRows(rows.map((r, j) => (j === i ? { ...r, ...p } : r)))
  const valid = title.trim() && rows.every((r) => { const h = hm.get(r.head); return h && r.date && lineAmount(r, h) > 0 })
  const cols: ColumnDef<Claim, any>[] = [
    { accessorKey: 'claim_no', header: 'Claim #' }, { accessorKey: 'title', header: 'Title' },
    { accessorKey: 'total_claimed_paise', header: 'Claimed', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'net_payable_paise', header: 'Net payable', cell: (c) => (c.getValue<number>() ? fmtPaise(c.getValue<number>()) : '—') },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  const c = one.data
  const needsReceipt = (c?.lines ?? []).some((l) => !l.has_receipt && hm.get(l.expense_head_id)?.requires_receipt)
  return (<>
    <DataTable<Claim> columns={cols} data={claims.data?.items ?? []} loading={claims.isLoading} getRowId={(r) => r.id} emptyTitle="No expense claims yet" onAdd={() => { setTitle(''); setAdvance(''); setRows([blank()]); setOpen(true) }} addLabel="New claim"
      rowActions={(r) => <ViewButton name={r.title} onClick={() => setSel(r.id)} />} />
    <Modal open={open} onClose={() => setOpen(false)} title="New expense claim" size="lg" footer={<ModalActions onCancel={() => setOpen(false)} submitLabel="Save draft" loading={create.isPending} disabled={!valid} onSubmit={() => create.mutate()} />}>
      <div className="space-y-4">
        <div className="grid gap-4 sm:grid-cols-2">
          <Input label="Title" value={title} onChange={(e) => setTitle(e.target.value)} />
          <Select label="Program advance (optional)" value={advance} onChange={(e) => setAdvance(e.target.value)} placeholder="None"
            options={(advs.data?.items ?? []).filter((a) => a.balance_paise > 0 && (a.status === 'DISBURSED' || a.status === 'PARTIALLY_ADJUSTED')).map((a) => ({ value: a.id, label: `${a.program_name} · balance ${fmtPaise(a.balance_paise)}` }))} />
        </div>
        {rows.map((r, i) => {
          const h = hm.get(r.head)
          return (
            <fieldset key={i} className="space-y-3 rounded border border-line-soft p-3">
              <legend className="px-1 text-caption text-ink-muted">Line {i + 1}</legend>
              <div className="grid gap-3 sm:grid-cols-2">
                <Select label="Expense type" value={r.head} onChange={(e) => set(i, { head: e.target.value })} options={hs.map((x) => ({ value: x.id, label: x.name }))} />
                <DatePicker label="Date" value={r.date} max={todayIso()} onChange={(e) => set(i, { date: e.target.value })} />
                {h?.expense_type === 'TRAVEL_PER_KM' && <Input label="Distance (km)" inputMode="decimal" value={r.km} onChange={(e) => set(i, { km: e.target.value })} hint={`${fmtPaise(h.rate_per_km_paise)} per km`} />}
                {h && h.expense_type !== 'TRAVEL_PER_KM' && h.expense_type !== 'TRAVEL_FIXED_ALLOWANCE' && <RupeeInput label="Amount (₹)" value={r.amount} onChange={(v) => set(i, { amount: v })} hint={h.max_limit_paise ? `Limit ${fmtPaise(h.max_limit_paise)}` : undefined} />}
                <Input label="Description" value={r.desc} onChange={(e) => set(i, { desc: e.target.value })} wrapperClassName="sm:col-span-2" />
              </div>
              <div className="flex items-center justify-between"><p className="text-small" aria-live="polite">{h ? <>Amount: <b>{fmtPaise(lineAmount(r, h))}</b>{h.expense_type === 'TRAVEL_PER_KM' && ' (calculated)'}{h.expense_type === 'TRAVEL_FIXED_ALLOWANCE' && ' (fixed allowance)'}</> : 'Choose an expense type'}</p>
                {rows.length > 1 && <IconButton label={`Remove line ${i + 1}`} onClick={() => setRows(rows.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>}</div>
            </fieldset>
          )
        })}
        <div className="flex items-center justify-between"><Button variant="outlined" size="sm" icon={<Plus className="size-4" />} onClick={() => setRows([...rows, blank()])}>Add line</Button><p className="text-small">Total: <b>{fmtPaise(total)}</b></p></div>
      </div>
    </Modal>
    <Drawer open={!!sel} onClose={() => setSel(null)} title={c ? `Claim #${c.claim_no} · ${c.title}` : 'Claim'} width="w-[min(100vw,680px)]"
      footer={c?.status === 'DRAFT' && <Button loading={submit.isPending} disabled={needsReceipt} onClick={() => submit.mutate()}>{needsReceipt ? 'Attach receipts to submit' : 'Submit for approval'}</Button>}>
      {c && <div className="space-y-4">
        <dl className="grid grid-cols-2 gap-3"><KV k="Status"><StatusBadge status={c.status} /></KV><KV k="Program advance">{c.program_name}</KV><KV k="Claimed">{fmtPaise(c.total_claimed_paise)}</KV><KV k="Approved">{fmtPaise(c.total_approved_paise)}</KV>
          <KV k="Adjusted from advance">{fmtPaise(c.advance_adjusted_paise)}</KV><KV k="Net payable">{fmtPaise(c.net_payable_paise)}</KV>{c.payment_ref && <KV k="Payment reference">{c.payment_ref}</KV>}
          {c.supervisor_notes && <div className="col-span-2"><KV k="Supervisor notes">{c.supervisor_notes}</KV></div>}{c.admin_notes && <div className="col-span-2"><KV k="Admin notes">{c.admin_notes}</KV></div>}</dl>
        <ClaimLines claim={c} scope="mine" />
        {c.status === 'DRAFT' && (c.lines ?? []).map((l) => (
          <FileUploader key={l.id} label={`Receipt: ${l.head_name} ${fmtDate(l.expense_date)}${l.has_receipt ? ' (replace)' : hm.get(l.expense_head_id)?.requires_receipt ? ' (required)' : ''}`} value={null} onChange={(file) => file && upload.mutate({ line: l.id, file })} />
        ))}
        {c.status !== 'DRAFT' && (c.lines ?? []).some((l) => l.has_receipt) && <p className="text-caption text-ink-muted">Receipts: {(c.lines ?? []).filter((l) => l.has_receipt).map((l) => <ReceiptLink key={l.id} line={l} scope="mine" />)}</p>}
      </div>}
    </Drawer>
  </>)
}

function Advances() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['fin', 'advances', 'mine'], queryFn: () => financeApi.advances('mine') })
  const [open, setOpen] = useState(false); const [f, setF] = useState({ program: '', purpose: '', amount: '' })
  const req = useMutation({ mutationFn: () => financeApi.requestAdvance({ program_name: f.program, purpose: f.purpose || undefined, requested_paise: rupeesToPaise(f.amount) }),
    onSuccess: () => { toast.success('Request submitted'); setOpen(false); void qc.invalidateQueries({ queryKey: ['fin'] }) }, onError: toast.error })
  const cols: ColumnDef<Advance, any>[] = [
    { accessorKey: 'program_name', header: 'Program' }, { accessorKey: 'requested_paise', header: 'Requested', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'approved_paise', header: 'Approved', cell: (c) => (c.getValue<number>() ? fmtPaise(c.getValue<number>()) : '—') },
    { accessorKey: 'adjusted_paise', header: 'Adjusted', cell: (c) => fmtPaise(c.getValue<number>()) }, { accessorKey: 'balance_paise', header: 'Balance', cell: (c) => fmtPaise(c.getValue<number>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ]
  return (<>
    <DataTable<Advance> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No program advances" onAdd={() => { setF({ program: '', purpose: '', amount: '' }); setOpen(true) }} addLabel="Request advance" />
    <Modal open={open} onClose={() => setOpen(false)} title="Request a program advance" size="sm" footer={<ModalActions onCancel={() => setOpen(false)} submitLabel="Submit" loading={req.isPending} disabled={!f.program.trim() || !(rupeesToPaise(f.amount) > 0)} onSubmit={() => req.mutate()} />}>
      <div className="space-y-4"><Input label="Program / trip" value={f.program} onChange={(e) => setF({ ...f, program: e.target.value })} /><RupeeInput label="Amount (₹)" value={f.amount} onChange={(v) => setF({ ...f, amount: v })} /><Textarea label="Purpose" rows={3} value={f.purpose} onChange={(e) => setF({ ...f, purpose: e.target.value })} /></div>
    </Modal>
  </>)
}

export function MyExpensesPage() {
  return (<>
    <PageHeader title="My Expenses & Travel" subtitle="Claim expenses with receipts, adjust program advances, and track approval." />
    <Tabs tabs={[{ id: 'claims', label: 'Claims', content: <div className="pt-4"><Claims /></div> }, { id: 'adv', label: 'Program advances', content: <div className="pt-4"><Advances /></div> }]} />
  </>)
}

export { label }
