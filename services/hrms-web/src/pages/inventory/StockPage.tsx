import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { inventoryApi, type Balance, type LedgerRow } from '@/lib/api/inventory'
import { fmtDate, todayIso } from '@/lib/format'
import { fmtPaise, rupeesToPaise } from '@/lib/money'
import { titleOpts, useMasters } from './shared'

type Mode = 'receipt' | 'adjust' | 'writeoff'

function StockModal({ mode, onClose }: { mode: Mode; onClose: () => void }) {
  const m = useMasters(); const qc = useQueryClient(); const toast = useToast()
  const [f, setF] = useState({ store_id: '', item_id: '', size: '', qty: '', cost: '', supplier: '', invoice_no: '', reason: '', date: todayIso() })
  const item = m.items.find((i) => i.id === f.item_id)
  const cost = rupeesToPaise(f.cost || '0')
  const go = useMutation({
    mutationFn: () => mode === 'writeoff'
      ? inventoryApi.writeOff({ store_id: f.store_id, item_id: f.item_id, size: f.size || undefined, qty: Number(f.qty), reason: f.reason })
      : mode === 'receipt'
      ? inventoryApi.receive({ store_id: f.store_id, item_id: f.item_id, size: f.size, qty: Number(f.qty), unit_cost_paise: Number.isNaN(cost) ? 0 : cost, supplier: f.supplier, invoice_no: f.invoice_no, date: f.date })
      : inventoryApi.adjust({ store_id: f.store_id, item_id: f.item_id, size: f.size, qty: Number(f.qty), reason: f.reason, date: f.date }),
    onSuccess: () => { toast.success(mode === 'receipt' ? 'Stock received' : mode === 'writeoff' ? 'Written off' : 'Stock adjusted'); void qc.invalidateQueries({ queryKey: ['inv'] }); onClose() }, onError: toast.error })
  const ok = f.store_id && f.item_id && Number(f.qty) !== 0 && (!item?.size_applicable || f.size) && (mode === 'receipt' ? Number(f.qty) > 0 : mode === 'writeoff' ? Number(f.qty) > 0 && f.reason.trim().length >= 3 : f.reason.trim().length >= 3)
  return (
    <Modal open onClose={onClose} title={mode === 'receipt' ? 'Receive stock' : mode === 'writeoff' ? 'Write off damaged / lost stock' : 'Adjust stock'} footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={go.isPending} disabled={!ok} onClick={() => go.mutate()}>Save</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select label="Store" required value={f.store_id} onChange={(e) => setF({ ...f, store_id: e.target.value })} options={m.stores.filter((s) => s.is_active).map((s) => ({ value: s.id, label: s.name }))} />
        <Select label="Item" required value={f.item_id} onChange={(e) => setF({ ...f, item_id: e.target.value, size: '', cost: '' })} options={m.items.filter((i) => i.is_active).map((i) => ({ value: i.id, label: `${i.name} (${i.code})` }))} />
        {item?.size_applicable && <Select label="Size" required value={f.size} onChange={(e) => setF({ ...f, size: e.target.value })} options={item.sizes.map((s) => ({ value: s, label: s }))} />}
        <Input label={mode === 'receipt' || mode === 'writeoff' ? 'Quantity' : 'Quantity (+ add, − remove)'} required type="number" value={f.qty} onChange={(e) => setF({ ...f, qty: e.target.value })} />
        <DatePicker label="Date" value={f.date} onChange={(e) => setF({ ...f, date: e.target.value })} />
        {mode === 'receipt' ? <>
          <Input label="Unit cost (₹)" inputMode="decimal" value={f.cost} onChange={(e) => setF({ ...f, cost: e.target.value })} placeholder={item ? String(item.unit_cost_paise / 100) : ''} error={Number.isNaN(cost) ? 'Enter an amount like 450.00' : undefined} />
          <Input label="Supplier" value={f.supplier} onChange={(e) => setF({ ...f, supplier: e.target.value })} />
          <Input label="Invoice no." value={f.invoice_no} onChange={(e) => setF({ ...f, invoice_no: e.target.value })} />
        </> : <Input label="Reason" required wrapperClassName="sm:col-span-2" value={f.reason} onChange={(e) => setF({ ...f, reason: e.target.value })} hint={mode === 'writeoff' ? 'Posts a Damage / Loss voucher' : 'Counted shortfall, damage, found stock…'} />}
      </div>
      {mode === 'receipt' && <p className="mt-3 text-small text-ink-muted">For GST purchases from a supplier, post a Purchase voucher instead; it adds the stock and records the tax.</p>}
    </Modal>
  )
}

function BalancesTab() {
  const m = useMasters()
  const [store, setStore] = useState(''); const [item, setItem] = useState('')
  const [mode, setMode] = useState<Mode | null>(null)
  const q = useQuery({ queryKey: ['inv', 'balances', store, item], queryFn: () => inventoryApi.balances({ store_id: store || undefined, item_id: item || undefined }) })
  const cols: ColumnDef<Balance, any>[] = [
    { accessorKey: 'store', header: 'Store', meta: { filter: 'text' } }, { accessorKey: 'item_code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'item', header: 'Item', meta: { filter: 'text' } },
    { id: 'size', header: 'Size', accessorFn: (r) => r.size || '—' }, { accessorKey: 'qty', header: 'In stock' },
    { id: 'low', header: 'Level', accessorFn: (r) => (r.low ? 'Low' : 'OK'), cell: (c) => <Badge tone={c.getValue<string>() === 'Low' ? 'warning' : 'success'} dot>{c.getValue<string>()}</Badge> },
  ]
  return (<>
    <DataTable<Balance> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => `${r.store_id}${r.item_id}${r.size}`} exportName="Stock balances"
      toolbar={<div className="flex w-full flex-col gap-2 sm:w-auto sm:flex-row">
        <Select label="Store" placeholder="All stores" wrapperClassName="w-full sm:w-44" value={store} onChange={(e) => setStore(e.target.value)} options={m.stores.map((s) => ({ value: s.id, label: s.name }))} />
        <Select label="Item" placeholder="All items" wrapperClassName="w-full sm:w-52" value={item} onChange={(e) => setItem(e.target.value)} options={m.items.map((i) => ({ value: i.id, label: i.name }))} />
        <Button onClick={() => setMode('receipt')}>Receive stock</Button><Button variant="outlined" onClick={() => setMode('adjust')}>Adjust</Button><Button variant="outlined" onClick={() => setMode('writeoff')}>Write off</Button></div>} />
    {mode && <StockModal mode={mode} onClose={() => setMode(null)} />}
  </>)
}

function LedgerTab() {
  const m = useMasters()
  const [store, setStore] = useState(''); const [item, setItem] = useState('')
  const q = useQuery({ queryKey: ['inv', 'ledger', store, item], queryFn: () => inventoryApi.ledger({ store_id: store || undefined, item_id: item || undefined }) })
  const cols: ColumnDef<LedgerRow, any>[] = [
    { accessorKey: 'txn_date', header: 'Date', cell: (c) => fmtDate(c.getValue<string>()) }, { accessorKey: 'store', header: 'Store' }, { accessorKey: 'item', header: 'Item', meta: { filter: 'text' } },
    { id: 'size', header: 'Size', accessorFn: (r) => r.size || '—' }, { accessorKey: 'txn_type', header: 'Type', meta: { filter: 'text' }, cell: (c) => titleOpts([c.getValue<string>()])[0]!.label },
    { accessorKey: 'qty', header: 'Qty', cell: (c) => { const v = c.getValue<number>(); return <span className={v < 0 ? 'text-danger' : 'text-success'}>{v > 0 ? `+${v}` : v}</span> }, meta: { exportValue: (r: LedgerRow) => r.qty } },
    { accessorKey: 'unit_cost_paise', header: 'Unit cost', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: LedgerRow) => r.unit_cost_paise / 100 } },
    { id: 'note', header: 'Reference', accessorFn: (r) => [r.supplier, r.invoice_no, r.note].filter(Boolean).join(' · ') || '—' },
  ]
  return <DataTable<LedgerRow> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Stock ledger"
    toolbar={<div className="flex w-full flex-col gap-2 sm:w-auto sm:flex-row">
      <Select label="Store" placeholder="All stores" wrapperClassName="w-full sm:w-44" value={store} onChange={(e) => setStore(e.target.value)} options={m.stores.map((s) => ({ value: s.id, label: s.name }))} />
      <Select label="Item" placeholder="All items" wrapperClassName="w-full sm:w-52" value={item} onChange={(e) => setItem(e.target.value)} options={m.items.map((i) => ({ value: i.id, label: i.name }))} /></div>} />
}

export function InventoryStockPage() {
  return (<>
    <PageHeader title="Stock" crumbs={[{ label: 'Uniform & Inventory' }]} subtitle="Balances move only through receipts, issues, returns and adjustments; the ledger is append-only." />
    <Tabs tabs={[{ id: 'bal', label: 'Balances', content: <BalancesTab /> }, { id: 'led', label: 'Stock ledger', content: <LedgerTab /> }]} />
  </>)
}
