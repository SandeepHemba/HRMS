import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Eye, Plus, Trash2 } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Button, IconButton } from '@/components/ui/Button'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { inventoryApi, type Voucher, type VoucherInput } from '@/lib/api/inventory'
import { fmtDate, todayIso } from '@/lib/format'
import { fmtPaise, rupeesToPaise } from '@/lib/money'
import { pct, titleOpts, useMasters } from './shared'

const TYPES = ['PURCHASE', 'SALE', 'RECEIPT', 'PAYMENT', 'ISSUE', 'RETURN', 'EXCHANGE', 'DAMAGE_LOSS', 'ADJUSTMENT']
const POSTABLE = ['PURCHASE', 'SALE', 'RECEIPT', 'PAYMENT']
interface Line { item_id: string; size: string; qty: string; rate: string }
const blankLine: Line = { item_id: '', size: '', qty: '1', rate: '' }

function PostModal({ onClose }: { onClose: () => void }) {
  const m = useMasters(); const qc = useQueryClient(); const toast = useToast()
  const [f, setF] = useState({ type: 'PURCHASE', date: todayIso(), party_id: '', store_id: '', invoice: '', place: '', amount: '', mode: 'CASH', notes: '' })
  const [lines, setLines] = useState<Line[]>([{ ...blankLine }])
  const goods = f.type === 'PURCHASE' || f.type === 'SALE'
  const parties = m.parties.filter((p) => p.is_active && (f.type === 'PURCHASE' ? p.party_type === 'SUPPLIER' : f.type === 'SALE' ? p.party_type === 'EMPLOYEE' || p.party_type === 'SUPPLIER' : true))
  const set = (i: number, p: Partial<Line>) => setLines(lines.map((l, j) => (j === i ? { ...l, ...p } : l)))
  const amt = rupeesToPaise(f.amount || '0')
  const rates = lines.map((l) => rupeesToPaise(l.rate || '0'))
  const body = (): VoucherInput => ({ voucher_type: f.type, voucher_date: f.date, party_id: f.party_id, notes: f.notes,
    ...(goods ? { store_id: f.store_id, invoice_number: f.invoice, place_of_supply: f.place || undefined, lines: lines.map((l, i) => ({ item_id: l.item_id, size: l.size, qty: Number(l.qty), rate_paise: rates[i]! })) }
      : { amount_paise: amt, payment_mode: f.mode }) })
  const go = useMutation({ mutationFn: () => inventoryApi.postVoucher(body()), onSuccess: (v) => { toast.success(`${v.voucher_number} posted`); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  const valid = f.party_id && (goods ? f.store_id && lines.every((l, i) => l.item_id && Number(l.qty) > 0 && !Number.isNaN(rates[i]!)) : amt > 0)
  return (
    <Modal open onClose={onClose} size="lg" title="Post voucher" footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={go.isPending} disabled={!valid} onClick={() => go.mutate()}>Post</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Voucher type" placeholder={null} value={f.type} onChange={(e) => setF({ ...f, type: e.target.value, party_id: '' })} options={titleOpts(POSTABLE)} />
        <DatePicker label="Date" value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} />
        <Select label={f.type === 'PURCHASE' ? 'Supplier' : 'Party'} required value={f.party_id} onChange={(e) => setF({ ...f, party_id: e.target.value })} options={parties.map((p) => ({ value: p.id, label: `${p.name}${p.state_code ? ` (${p.state_code})` : ''}` }))} />
        {goods ? <>
          <Select label="Store" required value={f.store_id} onChange={(e) => setF({ ...f, store_id: e.target.value })} options={m.stores.filter((s) => s.is_active).map((s) => ({ value: s.id, label: s.name }))} />
          <Input label="Invoice number" value={f.invoice} onChange={(e) => setF({ ...f, invoice: e.target.value })} />
          <Input label="Place of supply (state code)" maxLength={2} value={f.place} onChange={(e) => setF({ ...f, place: e.target.value })} hint="Defaults to the party's state; decides CGST+SGST vs IGST" />
        </> : <>
          <Input label="Amount (₹)" required inputMode="decimal" value={f.amount} onChange={(e) => setF({ ...f, amount: e.target.value })} error={Number.isNaN(amt) ? 'Enter an amount like 500.00' : undefined} />
          <Select label="Mode" placeholder={null} value={f.mode} onChange={(e) => setF({ ...f, mode: e.target.value })} options={titleOpts(['CASH', 'UPI', 'BANK_TRANSFER', 'CHEQUE', 'SALARY'])} />
        </>}
        <Input label="Notes" wrapperClassName="sm:col-span-2" value={f.notes} onChange={(e) => setF({ ...f, notes: e.target.value })} />
      </div>
      {goods && <div className="mt-4 space-y-3">
        <h3 className="text-subtitle">Lines</h3>
        {lines.map((l, i) => {
          const item = m.items.find((x) => x.id === l.item_id)
          const slab = m.slabs.find((s) => s.id === (item?.gst_slab_id ?? m.groups.find((g) => g.id === item?.group_id)?.gst_slab_id))
          return (
            <div key={i} className="grid grid-cols-2 items-start gap-2 rounded border border-line-soft p-3 sm:grid-cols-[2fr_1fr_1fr_1fr_auto]">
              <Select wrapperClassName="col-span-2 sm:col-span-1" label="Item" value={l.item_id} onChange={(e) => { const it = m.items.find((x) => x.id === e.target.value); set(i, { item_id: e.target.value, size: '', rate: it ? String(it.unit_cost_paise / 100) : '' }) }} options={m.items.filter((x) => x.is_active).map((x) => ({ value: x.id, label: x.name }))} hint={item ? (slab ? `GST ${pct(slab.rate_bps)}` : 'GST exempt') : undefined} />
              {item?.size_applicable ? <Select label="Size" value={l.size} onChange={(e) => set(i, { size: e.target.value })} options={item.sizes.map((s) => ({ value: s, label: s }))} /> : <div className="hidden sm:block" />}
              <Input label="Qty" type="number" min={1} value={l.qty} onChange={(e) => set(i, { qty: e.target.value })} />
              <Input label="Rate (₹)" inputMode="decimal" value={l.rate} onChange={(e) => set(i, { rate: e.target.value })} error={Number.isNaN(rates[i]!) ? 'Invalid' : undefined} />
              <IconButton label="Remove line" disabled={lines.length === 1} onClick={() => setLines(lines.filter((_, j) => j !== i))}><Trash2 className="size-4" /></IconButton>
            </div>)
        })}
        <Button variant="outlined" onClick={() => setLines([...lines, { ...blankLine }])}><Plus className="size-4" /> Add line</Button>
        <p className="text-small text-ink-muted">Rates are before tax. CGST/SGST or IGST is worked out on posting from the company and party states.</p>
      </div>}
    </Modal>
  )
}

function Detail({ id, onClose }: { id: string; onClose: () => void }) {
  const q = useQuery({ queryKey: ['inv', 'voucher', id], queryFn: () => inventoryApi.voucher(id) })
  const v = q.data
  return (
    <Modal open onClose={onClose} size="lg" title={v ? `${v.voucher_number} · ${fmtDate(v.voucher_date)}` : 'Voucher'} footer={<Button variant="text" onClick={onClose}>Close</Button>}>
      {v && <>
        <p className="mb-3 text-small text-ink-muted">{v.party ?? '—'}{v.invoice_number ? ` · Invoice ${v.invoice_number}` : ''}{v.tax_type && v.tax_type !== 'NONE' ? ` · ${v.tax_type === 'INTRA' ? 'CGST + SGST' : 'IGST'}` : ''}{v.notes ? ` · ${v.notes}` : ''}</p>
        {v.lines && v.lines.length > 0 && <div className="overflow-x-auto"><table className="w-full text-small"><caption className="sr-only">Voucher lines</caption>
          <thead><tr className="border-b border-line-soft text-left text-ink-muted"><th className="py-1.5 pr-3 font-medium">Item</th><th className="py-1.5 pr-3 font-medium">HSN</th><th className="py-1.5 pr-3 text-right font-medium">Qty</th><th className="py-1.5 pr-3 text-right font-medium">Rate</th><th className="py-1.5 pr-3 text-right font-medium">Taxable</th><th className="py-1.5 pr-3 text-right font-medium">Tax</th><th className="py-1.5 text-right font-medium">Total</th></tr></thead>
          <tbody>{v.lines.map((l, i) => (<tr key={i} className="border-b border-line-soft/60"><td className="py-1.5 pr-3">{l.item}{l.size ? ` (${l.size})` : ''}</td><td className="py-1.5 pr-3">{l.hsn_code ?? '—'}</td><td className="py-1.5 pr-3 text-right tabular-nums">{l.qty}</td>
            <td className="py-1.5 pr-3 text-right tabular-nums">{fmtPaise(l.rate_paise)}</td><td className="py-1.5 pr-3 text-right tabular-nums">{fmtPaise(l.taxable_amount_paise)}</td><td className="py-1.5 pr-3 text-right tabular-nums">{fmtPaise(l.cgst_paise + l.sgst_paise + l.igst_paise)}</td><td className="py-1.5 text-right tabular-nums">{fmtPaise(l.total_amount_paise)}</td></tr>))}</tbody></table></div>}
        <dl className="mt-3 ml-auto grid max-w-xs grid-cols-2 gap-y-1 text-small">
          <dt className="text-ink-muted">Taxable</dt><dd className="text-right tabular-nums">{fmtPaise(v.taxable_amount_paise)}</dd>
          {v.cgst_paise > 0 && <><dt className="text-ink-muted">CGST</dt><dd className="text-right tabular-nums">{fmtPaise(v.cgst_paise)}</dd><dt className="text-ink-muted">SGST</dt><dd className="text-right tabular-nums">{fmtPaise(v.sgst_paise)}</dd></>}
          {v.igst_paise > 0 && <><dt className="text-ink-muted">IGST</dt><dd className="text-right tabular-nums">{fmtPaise(v.igst_paise)}</dd></>}
          <dt className="font-medium">Total</dt><dd className="text-right font-medium tabular-nums">{fmtPaise(v.total_amount_paise)}</dd>
        </dl></>}
    </Modal>
  )
}

export function InventoryVouchersPage() {
  const [type, setType] = useState(''); const [from, setFrom] = useState(''); const [to, setTo] = useState('')
  const [post, setPost] = useState(false); const [view, setView] = useState<string | null>(null)
  const q = useQuery({ queryKey: ['inv', 'vouchers', type, from, to], queryFn: () => inventoryApi.vouchers({ voucher_type: type || undefined, from_date: from || undefined, to_date: to || undefined }) })
  const cols: ColumnDef<Voucher, any>[] = [
    { accessorKey: 'voucher_number', header: 'Voucher', meta: { filter: 'text' } }, { accessorKey: 'voucher_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'voucher_type', header: 'Type', cell: (c) => titleOpts([c.getValue<string>()])[0]!.label }, { id: 'party', header: 'Party', accessorFn: (r) => r.party ?? '—', meta: { filter: 'text' } },
    { id: 'inv', header: 'Invoice', accessorFn: (r) => r.invoice_number ?? '—' },
    { accessorKey: 'taxable_amount_paise', header: 'Taxable', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Voucher) => r.taxable_amount_paise / 100 } },
    { id: 'tax', header: 'Tax', accessorFn: (r) => r.cgst_paise + r.sgst_paise + r.igst_paise, cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Voucher) => (r.cgst_paise + r.sgst_paise + r.igst_paise) / 100 } },
    { accessorKey: 'total_amount_paise', header: 'Total', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Voucher) => r.total_amount_paise / 100 } },
  ]
  return (<>
    <PageHeader title="Vouchers" crumbs={[{ label: 'Uniform & Inventory' }]} subtitle="Purchases, sales, receipts and payments. Posted vouchers cannot be edited or deleted." actions={<Button onClick={() => setPost(true)}>Post voucher</Button>} />
    <DataTable<Voucher> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Vouchers"
      toolbar={<div className="flex w-full flex-col gap-2 sm:w-auto sm:flex-row">
        <Select label="Type" placeholder="All types" wrapperClassName="w-full sm:w-40" value={type} onChange={(e) => setType(e.target.value)} options={titleOpts(TYPES)} />
        <DatePicker label="From" wrapperClassName="w-full sm:w-40" value={from} onChange={(e) => setFrom(e.target.value)} /><DatePicker label="To" wrapperClassName="w-full sm:w-40" value={to} onChange={(e) => setTo(e.target.value)} /></div>}
      rowActions={(r) => <IconButton label={`View ${r.voucher_number}`} onClick={() => setView(r.id)}><Eye className="size-4" /></IconButton>} />
    {post && <PostModal onClose={() => setPost(false)} />}
    {view && <Detail id={view} onClose={() => setView(null)} />}
  </>)
}
