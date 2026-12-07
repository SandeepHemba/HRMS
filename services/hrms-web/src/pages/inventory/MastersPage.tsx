import { useMutation, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil, Power } from 'lucide-react'
import { useState, type ReactNode } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { Badge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Checkbox } from '@/components/ui/Checkbox'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { Tabs } from '@/components/ui/Tabs'
import { useToast } from '@/components/ui/Toast'
import { inventoryApi, type Group, type Item, type Party, type Slab, type Store } from '@/lib/api/inventory'
import { fmtPaise, paiseToRupees, rupeesToPaise } from '@/lib/money'
import { pct, STATE_NOTE, titleOpts, useMasters } from './shared'

const ActiveBadge = ({ on }: { on: boolean }) => <Badge tone={on ? 'success' : 'neutral'} dot>{on ? 'Active' : 'Inactive'}</Badge>

/** Create/edit modal shell: the caller supplies the fields and the save call. */
function EditModal({ open, title, onClose, save, saving, children }: { open: boolean; title: string; onClose: () => void; save: () => void; saving: boolean; children: ReactNode }) {
  return (
    <Modal open={open} onClose={onClose} title={title} footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button loading={saving} onClick={save}>Save</Button></>}>
      <div className="grid gap-4 sm:grid-cols-2">{children}</div>
    </Modal>
  )
}

function useSave<T>(fn: (id: string | null, body: T) => Promise<unknown>, key: string, label: string, done: () => void) {
  const qc = useQueryClient(); const toast = useToast()
  return useMutation({ mutationFn: ({ id, body }: { id: string | null; body: T }) => fn(id, body),
    onSuccess: () => { toast.success(`${label} saved`); void qc.invalidateQueries({ queryKey: ['inv', key] }); done() }, onError: toast.error })
}

function ItemsTab() {
  const m = useMasters()
  const [edit, setEdit] = useState<Item | 'new' | null>(null)
  const [off, setOff] = useState<Item | null>(null)
  const [f, setF] = useState({ code: '', name: '', item_type: 'UNIFORM', group_id: '', gst_slab_id: '', hsn_code: '', uom: 'PCS', size_applicable: false, sizes: '', cost: '', reorder_level: '0', is_active: true })
  const open = (it: Item | 'new') => {
    setEdit(it)
    setF(it === 'new' ? { code: '', name: '', item_type: 'UNIFORM', group_id: '', gst_slab_id: '', hsn_code: '', uom: 'PCS', size_applicable: false, sizes: '', cost: '', reorder_level: '0', is_active: true }
      : { code: it.code, name: it.name, item_type: it.item_type, group_id: it.group_id ?? '', gst_slab_id: it.gst_slab_id ?? '', hsn_code: it.hsn_code ?? '', uom: it.uom, size_applicable: it.size_applicable, sizes: it.sizes.join(', '), cost: paiseToRupees(it.unit_cost_paise), reorder_level: String(it.reorder_level), is_active: it.is_active })
  }
  const save = useSave((id, b: unknown) => inventoryApi.saveItem(id, b), 'items', 'Item', () => setEdit(null))
  const flip = useSave((id, b: unknown) => inventoryApi.saveItem(id, b), 'items', 'Item', () => {})
  const toggleBody = (r: Item) => ({ name: r.name, item_type: r.item_type, group_id: r.group_id, gst_slab_id: r.gst_slab_id, hsn_code: r.hsn_code, uom: r.uom, size_applicable: r.size_applicable, sizes: r.sizes, unit_cost_paise: r.unit_cost_paise, reorder_level: r.reorder_level, is_active: !r.is_active })
  const doFlip = (r: Item, done?: () => void) => flip.mutate({ id: r.id, body: toggleBody(r) }, { onSettled: done })
  const cost = rupeesToPaise(f.cost || '0')
  const submit = () => save.mutate({ id: edit === 'new' ? null : (edit as Item).id, body: {
    ...(edit === 'new' && { code: f.code }), name: f.name, item_type: f.item_type, group_id: f.group_id || null, gst_slab_id: f.gst_slab_id || null, hsn_code: f.hsn_code || null, uom: f.uom,
    size_applicable: f.size_applicable, sizes: f.size_applicable ? f.sizes.split(',').map((s) => s.trim()).filter(Boolean) : [], unit_cost_paise: Number.isNaN(cost) ? 0 : cost, reorder_level: Number(f.reorder_level) || 0, is_active: f.is_active } })
  const groupName = (id: string | null) => m.groups.find((g) => g.id === id)?.name ?? '—'
  const cols: ColumnDef<Item, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Item', meta: { filter: 'text' } },
    { accessorKey: 'item_type', header: 'Type', cell: (c) => titleOpts([c.getValue<string>()])[0]!.label },
    { id: 'group', header: 'Group', accessorFn: (r) => groupName(r.group_id) },
    { accessorKey: 'sizes', header: 'Sizes', cell: (c) => c.getValue<string[]>().join(', ') || '—', meta: { exportValue: (r: Item) => r.sizes.join(', ') } },
    { accessorKey: 'unit_cost_paise', header: 'Unit cost', cell: (c) => fmtPaise(c.getValue<number>()), meta: { exportValue: (r: Item) => r.unit_cost_paise / 100 } },
    { accessorKey: 'reorder_level', header: 'Reorder at' },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <ActiveBadge on={c.getValue<boolean>()} />, meta: { exportValue: (r: Item) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <DataTable<Item> columns={cols} data={m.items} loading={m.loading} getRowId={(r) => r.id} exportName="Inventory items" onAdd={() => open('new')} addLabel="Add item"
      rowActions={(r) => <><IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton><IconButton label={`${r.is_active ? 'Deactivate' : 'Activate'} ${r.name}`} onClick={() => (r.is_active ? setOff(r) : doFlip(r))}><Power className={`size-4 ${r.is_active ? 'text-danger' : 'text-success'}`} /></IconButton></>} />
    <ConfirmDialog open={!!off} title="Deactivate item?" message={`${off?.name ?? 'This item'} will no longer be issuable or purchasable. Stock and history are kept.`} confirmLabel="Deactivate" loading={flip.isPending} onCancel={() => setOff(null)} onConfirm={() => { if (off) doFlip(off, () => setOff(null)) }} />
    <EditModal open={!!edit} title={edit === 'new' ? 'Add item' : 'Edit item'} onClose={() => setEdit(null)} save={submit} saving={save.isPending}>
      <Input label="Code" required disabled={edit !== 'new'} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} maxLength={30} />
      <Input label="Name" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
      <Select label="Type" placeholder={null} value={f.item_type} onChange={(e) => setF({ ...f, item_type: e.target.value })} options={titleOpts(['UNIFORM', 'ACCESSORY', 'PPE', 'OTHER'])} />
      <Select label="Group" value={f.group_id} onChange={(e) => setF({ ...f, group_id: e.target.value })} options={m.groups.map((g) => ({ value: g.id, label: g.name }))} />
      <Select label="GST slab" placeholder="From group" value={f.gst_slab_id} onChange={(e) => setF({ ...f, gst_slab_id: e.target.value })} options={m.slabs.map((s) => ({ value: s.id, label: `${s.name} (${pct(s.rate_bps)})` }))} hint="Leave empty to inherit the group's slab" />
      <Input label="HSN code" value={f.hsn_code} onChange={(e) => setF({ ...f, hsn_code: e.target.value })} maxLength={8} />
      <Input label="Unit cost (₹)" inputMode="decimal" value={f.cost} onChange={(e) => setF({ ...f, cost: e.target.value })} error={Number.isNaN(cost) ? 'Enter an amount like 450.00' : undefined} />
      <Input label="Reorder level" type="number" min={0} value={f.reorder_level} onChange={(e) => setF({ ...f, reorder_level: e.target.value })} />
      <Checkbox label="Comes in sizes" checked={f.size_applicable} onChange={(e) => setF({ ...f, size_applicable: e.target.checked })} />
      {f.size_applicable && <Input label="Sizes" wrapperClassName="sm:col-span-2" value={f.sizes} onChange={(e) => setF({ ...f, sizes: e.target.value })} hint="Comma separated, e.g. S, M, L, XL" />}
      {edit !== 'new' && <Checkbox label="Active" variant="switch" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} />}
    </EditModal>
  </>)
}

function GroupsTab() {
  const m = useMasters()
  const [edit, setEdit] = useState<Group | 'new' | null>(null)
  const [f, setF] = useState({ code: '', name: '', gst_slab_id: '', hsn_code: '', is_active: true })
  const open = (g: Group | 'new') => { setEdit(g); setF(g === 'new' ? { code: '', name: '', gst_slab_id: '', hsn_code: '', is_active: true } : { code: g.code, name: g.name, gst_slab_id: g.gst_slab_id ?? '', hsn_code: g.hsn_code ?? '', is_active: g.is_active }) }
  const save = useSave((id, b: unknown) => inventoryApi.saveGroup(id, b), 'groups', 'Group', () => setEdit(null))
  const cols: ColumnDef<Group, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Group', meta: { filter: 'text' } },
    { id: 'slab', header: 'GST slab', accessorFn: (r) => { const s = m.slabs.find((x) => x.id === r.gst_slab_id); return s ? `${s.name} (${pct(s.rate_bps)})` : '—' } },
    { id: 'hsn', header: 'HSN', accessorFn: (r) => r.hsn_code ?? '—' },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <ActiveBadge on={c.getValue<boolean>()} />, meta: { exportValue: (r: Group) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <DataTable<Group> columns={cols} data={m.groups} loading={m.loading} getRowId={(r) => r.id} exportName="Item groups" onAdd={() => open('new')} addLabel="Add group"
      rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <EditModal open={!!edit} title={edit === 'new' ? 'Add group' : 'Edit group'} onClose={() => setEdit(null)} saving={save.isPending}
      save={() => save.mutate({ id: edit === 'new' ? null : (edit as Group).id, body: { ...(edit === 'new' && { code: f.code }), name: f.name, gst_slab_id: f.gst_slab_id || null, hsn_code: f.hsn_code, is_active: f.is_active } })}>
      <Input label="Code" required disabled={edit !== 'new'} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} maxLength={20} />
      <Input label="Name" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
      <Select label="GST slab" value={f.gst_slab_id} onChange={(e) => setF({ ...f, gst_slab_id: e.target.value })} options={m.slabs.map((s) => ({ value: s.id, label: `${s.name} (${pct(s.rate_bps)})` }))} hint="No slab means exempt" />
      <Input label="HSN code" value={f.hsn_code} onChange={(e) => setF({ ...f, hsn_code: e.target.value })} maxLength={8} />
      {edit !== 'new' && <Checkbox label="Active" variant="switch" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} />}
    </EditModal>
  </>)
}

function StoresTab() {
  const m = useMasters()
  const [edit, setEdit] = useState<Store | 'new' | null>(null)
  const [f, setF] = useState({ code: '', name: '', is_active: true })
  const open = (s: Store | 'new') => { setEdit(s); setF(s === 'new' ? { code: '', name: '', is_active: true } : { code: s.code, name: s.name, is_active: s.is_active }) }
  const save = useSave((id, b: unknown) => inventoryApi.saveStore(id, b), 'stores', 'Store', () => setEdit(null))
  const cols: ColumnDef<Store, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Store', meta: { filter: 'text' } },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <ActiveBadge on={c.getValue<boolean>()} />, meta: { exportValue: (r: Store) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <DataTable<Store> columns={cols} data={m.stores} loading={m.loading} getRowId={(r) => r.id} exportName="Stores" onAdd={() => open('new')} addLabel="Add store"
      rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <EditModal open={!!edit} title={edit === 'new' ? 'Add store' : 'Edit store'} onClose={() => setEdit(null)} saving={save.isPending}
      save={() => save.mutate({ id: edit === 'new' ? null : (edit as Store).id, body: { ...(edit === 'new' && { code: f.code }), name: f.name, is_active: f.is_active } })}>
      <Input label="Code" required disabled={edit !== 'new'} value={f.code} onChange={(e) => setF({ ...f, code: e.target.value.toUpperCase() })} maxLength={20} />
      <Input label="Name" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
      {edit !== 'new' && <Checkbox label="Active" variant="switch" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} />}
    </EditModal>
  </>)
}

function SlabsTab() {
  const m = useMasters()
  const [edit, setEdit] = useState<Slab | 'new' | null>(null)
  const [f, setF] = useState({ name: '', hsn_code: '', rate: '', is_active: true })
  const open = (s: Slab | 'new') => { setEdit(s); setF(s === 'new' ? { name: '', hsn_code: '', rate: '', is_active: true } : { name: s.name, hsn_code: s.hsn_code ?? '', rate: String(s.rate_bps / 100), is_active: s.is_active }) }
  const save = useSave((id, b: unknown) => inventoryApi.saveSlab(id, b), 'slabs', 'GST slab', () => setEdit(null))
  const bps = Math.round(Number(f.rate) * 100)
  const cols: ColumnDef<Slab, any>[] = [
    { accessorKey: 'name', header: 'Slab', meta: { filter: 'text' } }, { accessorKey: 'rate_bps', header: 'Rate', cell: (c) => pct(c.getValue<number>()), meta: { exportValue: (r: Slab) => r.rate_bps / 100 } },
    { id: 'hsn', header: 'Default HSN', accessorFn: (r) => r.hsn_code ?? '—' },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <ActiveBadge on={c.getValue<boolean>()} />, meta: { exportValue: (r: Slab) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <DataTable<Slab> columns={cols} data={m.slabs} loading={m.loading} getRowId={(r) => r.id} exportName="GST slabs" onAdd={() => open('new')} addLabel="Add slab"
      rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <EditModal open={!!edit} title={edit === 'new' ? 'Add GST slab' : 'Edit GST slab'} onClose={() => setEdit(null)} saving={save.isPending}
      save={() => save.mutate({ id: edit === 'new' ? null : (edit as Slab).id, body: { name: f.name, hsn_code: f.hsn_code, rate_bps: Number.isFinite(bps) ? bps : 0, is_active: f.is_active } })}>
      <Input label="Name" required value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} hint="e.g. GST 5%" />
      <Input label="Rate (%)" required type="number" min={0} max={40} step={0.01} value={f.rate} onChange={(e) => setF({ ...f, rate: e.target.value })} hint="Split into CGST + SGST within the state, IGST across states" />
      <Input label="Default HSN" value={f.hsn_code} onChange={(e) => setF({ ...f, hsn_code: e.target.value })} maxLength={8} />
      {edit !== 'new' && <Checkbox label="Active" variant="switch" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} />}
    </EditModal>
  </>)
}

function SuppliersTab() {
  const m = useMasters()
  const suppliers = m.parties.filter((p) => p.party_type === 'SUPPLIER')
  const [edit, setEdit] = useState<Party | 'new' | null>(null)
  const blank = { name: '', gstin: '', state_code: '', contact_phone: '', contact_email: '', address: '', is_active: true }
  const [f, setF] = useState(blank)
  const open = (p: Party | 'new') => { setEdit(p); setF(p === 'new' ? blank : { name: p.name, gstin: p.gstin ?? '', state_code: p.state_code, contact_phone: p.contact_phone ?? '', contact_email: p.contact_email ?? '', address: p.address ?? '', is_active: p.is_active }) }
  const save = useSave((id, b: unknown) => inventoryApi.saveParty(id, b), 'parties', 'Supplier', () => setEdit(null))
  const cols: ColumnDef<Party, any>[] = [
    { accessorKey: 'name', header: 'Supplier', meta: { filter: 'text' } }, { id: 'gstin', header: 'GSTIN', accessorFn: (r) => r.gstin ?? '—' },
    { accessorKey: 'state_code', header: 'State' }, { id: 'phone', header: 'Phone', accessorFn: (r) => r.contact_phone ?? '—' },
    { accessorKey: 'is_active', header: 'Status', cell: (c) => <ActiveBadge on={c.getValue<boolean>()} />, meta: { exportValue: (r: Party) => (r.is_active ? 'Active' : 'Inactive') } },
  ]
  return (<>
    <DataTable<Party> columns={cols} data={suppliers} loading={m.loading} getRowId={(r) => r.id} exportName="Suppliers" onAdd={() => open('new')} addLabel="Add supplier"
      rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>} />
    <EditModal open={!!edit} title={edit === 'new' ? 'Add supplier' : 'Edit supplier'} onClose={() => setEdit(null)} saving={save.isPending}
      save={() => save.mutate({ id: edit === 'new' ? null : (edit as Party).id, body: { ...f } })}>
      <Input label="Name" required wrapperClassName="sm:col-span-2" value={f.name} onChange={(e) => setF({ ...f, name: e.target.value })} />
      <Input label="GSTIN" value={f.gstin} onChange={(e) => setF({ ...f, gstin: e.target.value.toUpperCase() })} maxLength={15} hint="The first two digits set the state" />
      <Input label="State code" value={f.state_code} onChange={(e) => setF({ ...f, state_code: e.target.value })} maxLength={2} hint={STATE_NOTE} />
      <Input label="Phone" value={f.contact_phone} onChange={(e) => setF({ ...f, contact_phone: e.target.value })} />
      <Input label="Email" type="email" value={f.contact_email} onChange={(e) => setF({ ...f, contact_email: e.target.value })} />
      <Textarea label="Address" wrapperClassName="sm:col-span-2" value={f.address} onChange={(e) => setF({ ...f, address: e.target.value })} rows={2} />
      {edit !== 'new' && <Checkbox label="Active" variant="switch" checked={f.is_active} onChange={(e) => setF({ ...f, is_active: e.target.checked })} />}
    </EditModal>
  </>)
}

export function InventoryMastersPage() {
  return (<>
    <PageHeader title="Inventory Masters" crumbs={[{ label: 'Uniform & Inventory' }]} subtitle="Items, groups, stores, GST slabs and suppliers." />
    <Tabs tabs={[{ id: 'items', label: 'Items', content: <ItemsTab /> }, { id: 'groups', label: 'Groups', content: <GroupsTab /> }, { id: 'stores', label: 'Stores', content: <StoresTab /> },
      { id: 'slabs', label: 'GST slabs', content: <SlabsTab /> }, { id: 'suppliers', label: 'Suppliers', content: <SuppliersTab /> }]} />
  </>)
}
