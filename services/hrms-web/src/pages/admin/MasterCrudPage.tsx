import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil, Power } from 'lucide-react'
import { useState } from 'react'
import type { DefaultValues, FieldValues } from 'react-hook-form'
import type { ZodType } from 'zod'
import { Button, IconButton } from '@/components/ui/Button'
import { StatusBadge } from '@/components/ui/Badge'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { FormBuilder, type FieldDef } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { orgApi } from '@/lib/api/endpoints'

export interface MasterConfig<V extends { id: string; active: boolean }, F extends FieldValues> {
  kind: 'departments' | 'designations' | 'locations' | 'shifts'
  title: string
  columns: ColumnDef<V, any>[]
  schema: ZodType<F, any>
  fields: FieldDef<F>[]
  blank: DefaultValues<F>
  toForm: (row: V) => DefaultValues<F>
  toBody: (f: F) => unknown
}

/** One list + add/edit modal + activate toggle, driven entirely by config. Used by every org master. */
export function MasterCrudPage<V extends { id: string; active: boolean }, F extends FieldValues>({ cfg }: { cfg: MasterConfig<V, F> }) {
  const qc = useQueryClient()
  const toast = useToast()
  const [editing, setEditing] = useState<V | 'new' | null>(null)
  const [off, setOff] = useState<V | null>(null)
  const key = ['org', cfg.kind]
  const list = useQuery({ queryKey: key, queryFn: () => orgApi.list<V>(cfg.kind) })
  const save = useMutation({
    mutationFn: (f: F) => editing === 'new' || !editing ? orgApi.create<V>(cfg.kind, cfg.toBody(f)) : orgApi.update<V>(cfg.kind, editing.id, cfg.toBody(f)),
    onSuccess: () => { toast.success('Saved'); setEditing(null); void qc.invalidateQueries({ queryKey: key }) },
  })
  const toggle = useMutation({
    mutationFn: (r: V) => orgApi.update<V>(cfg.kind, r.id, { ...(cfg.toBody(cfg.toForm(r) as F) as object), active: !r.active }),
    onSuccess: () => void qc.invalidateQueries({ queryKey: key }), onError: toast.error,
  })
  const columns: ColumnDef<V, any>[] = [
    ...cfg.columns,
    { accessorKey: 'active', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'ACTIVE' : 'INACTIVE'} />, meta: { exportValue: (r) => (r.active ? 'Active' : 'Inactive') } },
  ]
  return (
    <>
      <PageHeader title={cfg.title} crumbs={[{ label: 'Master Data' }]} />
      <DataTable<V> columns={columns} data={list.data?.items ?? []} loading={list.isLoading} getRowId={(r) => r.id} onAdd={() => setEditing('new')} exportName={cfg.title}
        rowActions={(r) => (
          <>
            <IconButton label="Edit" onClick={() => setEditing(r)}><Pencil className="size-4" /></IconButton>
            <IconButton label={r.active ? 'Deactivate' : 'Activate'} onClick={() => (r.active ? setOff(r) : toggle.mutate(r))}><Power className={`size-4 ${r.active ? 'text-danger' : 'text-success'}`} /></IconButton>
          </>)} />
      <ConfirmDialog open={!!off} title={`Deactivate ${cfg.title.toLowerCase()}?`} message="It will no longer be available for new records. Existing records keep their history. You can reactivate it any time." confirmLabel="Deactivate" loading={toggle.isPending}
        onCancel={() => setOff(null)} onConfirm={() => { if (off) toggle.mutate(off, { onSettled: () => setOff(null) }) }} />
      <Modal open={!!editing} onClose={() => setEditing(null)} title={editing === 'new' ? `Add ${cfg.title}` : `Edit ${cfg.title}`}
        footer={<><Button variant="text" onClick={() => setEditing(null)}>Cancel</Button><Button type="submit" form="master-form" loading={save.isPending}>Save</Button></>}>
        {editing && (
          <FormBuilder<F> id="master-form" hideActions schema={cfg.schema} fields={cfg.fields}
            defaultValues={editing === 'new' ? cfg.blank : cfg.toForm(editing)}
            onSubmit={(f) => save.mutateAsync(f)} />)}
      </Modal>
    </>
  )
}
