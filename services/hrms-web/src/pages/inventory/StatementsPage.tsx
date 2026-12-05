import { useMutation, useQuery } from '@tanstack/react-query'
import { Download } from 'lucide-react'
import { useState } from 'react'
import { PageHeader } from '@/components/layout/PageHeader'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { DatePicker } from '@/components/ui/DatePicker'
import { EmptyState } from '@/components/ui/EmptyState'
import { Select } from '@/components/ui/Select'
import { Skeleton } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { downloadStatement, inventoryApi } from '@/lib/api/inventory'
import { todayIso } from '@/lib/format'
import { useMasters } from './shared'

const KINDS = [
  { value: 'party-ledger', label: 'Party ledger', party: true }, { value: 'receipts', label: 'Receipts' }, { value: 'payments', label: 'Payments' },
  { value: 'stock', label: 'Stock valuation & movement', store: true }, { value: 'gst-purchase', label: 'GST purchase register' }, { value: 'gst-sales', label: 'GST sales register' },
]
const monthStart = () => { const d = new Date(); return `${d.getFullYear()}-${String(d.getMonth() + 1).padStart(2, '0')}-01` }
const isTotal = (row: string[]) => row.some((c) => c.trim().toUpperCase() === 'TOTAL')
const isNum = (s: string) => /^-?[\d,]+(\.\d+)?%?( (Dr|Cr))?$/.test(s)
/** A column is numeric when every non-blank cell outside the TOTAL row is a number. */
const numericCol = (rows: string[][], j: number) => { const v = rows.filter((r) => !isTotal(r)).map((r) => (r[j] ?? '').trim()).filter(Boolean); return v.length > 0 && v.every(isNum) }

export function InventoryStatementsPage() {
  const m = useMasters(); const toast = useToast()
  const [f, setF] = useState({ kind: 'party-ledger', from: monthStart(), to: todayIso(), party_id: '', store_id: '' })
  const k = KINDS.find((x) => x.value === f.kind)!
  const params = { from_date: f.from, to_date: f.to, party_id: k.party ? f.party_id : undefined, store_id: k.store ? f.store_id || undefined : undefined }
  const ready = !!f.from && !!f.to && f.from <= f.to && (!k.party || !!f.party_id)
  const q = useQuery({ queryKey: ['inv', 'statement', f.kind, params], queryFn: () => inventoryApi.statement(f.kind, params), enabled: ready })
  const dl = useMutation({ mutationFn: (fmt: 'csv' | 'xlsx') => downloadStatement(f.kind, params, fmt), onError: toast.error })
  return (<>
    <PageHeader title="Statements & GST Registers" crumbs={[{ label: 'Uniform & Inventory' }]} subtitle="Pick a statement and a date range; export the same figures as CSV or Excel." />
    <Card><CardBody>
      <div className="grid gap-4 sm:grid-cols-2 lg:grid-cols-4">
        <Select label="Statement" placeholder={null} value={f.kind} onChange={(e) => setF({ ...f, kind: e.target.value })} options={KINDS.map(({ value, label }) => ({ value, label }))} />
        <DatePicker label="From" value={f.from} onChange={(e) => setF({ ...f, from: e.target.value })} />
        <DatePicker label="To" value={f.to} onChange={(e) => setF({ ...f, to: e.target.value })} error={f.from > f.to ? 'Must be on or after From' : undefined} />
        {k.party && <Select label="Party" required value={f.party_id} onChange={(e) => setF({ ...f, party_id: e.target.value })} options={m.parties.map((p) => ({ value: p.id, label: p.name }))} />}
        {k.store && <Select label="Store" placeholder="All stores" value={f.store_id} onChange={(e) => setF({ ...f, store_id: e.target.value })} options={m.stores.map((s) => ({ value: s.id, label: s.name }))} />}
      </div>
      <div className="mt-4 flex flex-wrap justify-end gap-2">
        <Button variant="outlined" disabled={!ready} loading={dl.isPending && dl.variables === 'csv'} onClick={() => dl.mutate('csv')}><Download className="size-4" /> CSV</Button>
        <Button variant="outlined" disabled={!ready} loading={dl.isPending && dl.variables === 'xlsx'} onClick={() => dl.mutate('xlsx')}><Download className="size-4" /> Excel</Button>
      </div>
    </CardBody></Card>
    <div className="mt-4 space-y-4">
      {!ready ? <EmptyState title={k.party && !f.party_id ? 'Choose a party' : 'Check the dates'} description="The statement appears here once the filters are complete." />
        : q.isLoading ? <Skeleton className="h-40 w-full" />
        : (q.data?.tables ?? []).map((t) => (
          <Card key={t.name}><CardHeader title={t.name} /><CardBody>
            {t.rows.length === 0 ? <p className="text-small text-ink-muted">No entries in this period.</p> :
              <div className="overflow-x-auto"><table className="w-full text-small"><caption className="sr-only">{t.name}</caption>
                <thead><tr className="border-b border-line-soft text-ink-muted">{t.header.map((h, i) => <th key={i} className={`whitespace-nowrap py-1.5 pr-4 font-medium ${numericCol(t.rows, i) ? 'text-right' : 'text-left'}`}>{h}</th>)}</tr></thead>
                <tbody>{t.rows.map((r, i) => (<tr key={i} className={`border-b border-line-soft/60 ${isTotal(r) ? 'font-medium' : ''}`}>{r.map((c, j) => <td key={j} className={`whitespace-nowrap py-1.5 pr-4 ${numericCol(t.rows, j) ? 'text-right tabular-nums' : ''}`}>{c}</td>)}</tr>))}</tbody></table></div>}
          </CardBody></Card>))}
    </div>
  </>)
}
