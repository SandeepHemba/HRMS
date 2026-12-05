import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { ChevronLeft, ChevronRight, ScrollText } from 'lucide-react'
import { useState } from 'react'
import { AuditDrawer } from '@/components/data/AuditDrawer'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Button } from '@/components/ui/Button'
import { DatePicker } from '@/components/ui/DatePicker'
import { Input } from '@/components/ui/Input'
import { Select } from '@/components/ui/Select'
import { ViewButton } from '../finance/shared'
import { adminApi, type AuditRow } from '@/lib/api/admin'
import { fmtDateTime } from '@/lib/format'

const PAGE = 50
const human = (s: string) => s.replace(/[._]/g, ' ').toLowerCase()

export function AuditLogPage() {
  const [f, setF] = useState({ from: '', to: '', actor: '', entity: '', action: '', q: '' })
  const [page, setPage] = useState(1)
  const [sel, setSel] = useState<AuditRow | null>(null)
  const set = (p: Partial<typeof f>) => { setF({ ...f, ...p }); setPage(1) }
  const facets = useQuery({ queryKey: ['admin', 'audit-facets'], queryFn: adminApi.auditFacets })
  const users = useQuery({ queryKey: ['admin', 'users', '', '', ''], queryFn: () => adminApi.users({ page_size: 200 }) })
  const q = useQuery({ queryKey: ['admin', 'audit', f, page], queryFn: () => adminApi.audit({ from_date: f.from || undefined, to_date: f.to || undefined, actor_user_id: f.actor || undefined,
    entity_type: f.entity || undefined, action: f.action || undefined, q: f.q || undefined, page, page_size: PAGE }), placeholderData: (p) => p })
  const total = q.data?.total ?? 0
  const pages = Math.max(1, Math.ceil(total / PAGE))
  const cols: ColumnDef<AuditRow, any>[] = [
    { accessorKey: 'created_at', header: 'When', cell: (c) => fmtDateTime(c.getValue<string>()), meta: { exportValue: (r: AuditRow) => r.created_at } },
    { accessorKey: 'actor_name', header: 'Actor', cell: (c) => c.getValue<string | null>() ?? (c.row.original.actor_role === 'SYSTEM' ? 'System' : 'Unknown') },
    { accessorKey: 'actor_role', header: 'Role', cell: (c) => human(c.getValue<string>()) },
    { accessorKey: 'action', header: 'Action', cell: (c) => <span className="font-medium">{human(c.getValue<string>())}</span> },
    { accessorKey: 'entity_type', header: 'Entity', cell: (c) => human(c.getValue<string>()) },
    { accessorKey: 'entity_id', header: 'Record', cell: (c) => <code className="text-caption">{c.getValue<string>().slice(0, 8)}</code>, meta: { exportValue: (r: AuditRow) => r.entity_id } },
  ]
  return (<>
    <PageHeader title="Audit Log" crumbs={[{ label: 'Administration' }]} subtitle="Append-only record of every change: who did what, when, and the before/after values." />
    <DataTable<AuditRow> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Audit log" emptyTitle="No audit entries for these filters"
      toolbar={<div className="grid w-full gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-6">
        <DatePicker label="From" value={f.from} max={f.to || undefined} onChange={(e) => set({ from: e.target.value })} />
        <DatePicker label="To" value={f.to} min={f.from || undefined} onChange={(e) => set({ to: e.target.value })} />
        <Select label="Actor" placeholder="Anyone" value={f.actor} onChange={(e) => set({ actor: e.target.value })} options={(users.data?.items ?? []).map((u) => ({ value: u.id, label: u.full_name }))} />
        <Select label="Entity type" placeholder="All" value={f.entity} onChange={(e) => set({ entity: e.target.value })} options={(facets.data?.entity_types ?? []).map((v) => ({ value: v, label: human(v) }))} />
        <Select label="Action" placeholder="All" value={f.action} onChange={(e) => set({ action: e.target.value })} options={(facets.data?.actions ?? []).map((v) => ({ value: v, label: human(v) }))} />
        <Input label="Search" value={f.q} onChange={(e) => set({ q: e.target.value })} /></div>}
      rowActions={(r) => <ViewButton name={`audit entry ${r.action}`} onClick={() => setSel(r)} />} />
    <div className="mt-3 flex items-center justify-between text-small text-ink-muted">
      <span aria-live="polite">{total.toLocaleString('en-IN')} entries · page {page} of {pages}</span>
      <div className="flex gap-2"><Button variant="outlined" size="sm" icon={<ChevronLeft className="size-4" />} disabled={page <= 1} onClick={() => setPage(page - 1)}>Previous</Button>
        <Button variant="outlined" size="sm" disabled={page >= pages} onClick={() => setPage(page + 1)}>Next<ChevronRight className="ml-1 size-4" /></Button></div>
    </div>
    <AuditDrawer open={!!sel} onClose={() => setSel(null)} title={sel ? `${human(sel.action)}` : 'Audit entry'}
      entries={sel ? [{ id: sel.id, action: sel.action, actor_name: sel.actor_name ?? undefined, actor_role: sel.actor_role, actor_type: sel.actor_role === 'SYSTEM' ? 'SYSTEM' : 'USER', created_at: sel.created_at, reason: sel.reason ?? undefined, previous: sel.previous_values, new: sel.new_values }] : []} />
    <p className="sr-only"><ScrollText />Audit log</p>
  </>)
}
