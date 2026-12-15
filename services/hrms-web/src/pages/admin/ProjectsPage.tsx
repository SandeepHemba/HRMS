import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil } from 'lucide-react'
import { useState } from 'react'
import { z } from 'zod'
import { Button, IconButton } from '@/components/ui/Button'
import { StatusBadge } from '@/components/ui/Badge'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { FormBuilder, type FieldDef } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { orgApi } from '@/lib/api/endpoints'
import type { Project } from '@/lib/api/types'
import { fmtDate } from '@/lib/format'
import { useMasters } from '@/pages/shared/useMasters'

const STATUSES = [{ value: 'PLANNED', label: 'Planned' }, { value: 'ACTIVE', label: 'Active' }, { value: 'ON_HOLD', label: 'On hold' }, { value: 'COMPLETED', label: 'Completed' }]

const schema = z.object({
  code: z.string().trim().min(1, 'Required').max(20, 'Max 20 characters'),
  name: z.string().trim().min(1, 'Required').max(120, 'Max 120 characters'),
  client_name: z.string().trim().max(120, 'Max 120 characters'),
  location_id: z.string(),
  start_date: z.string(),
  end_date: z.string(),
  status: z.enum(['PLANNED', 'ACTIVE', 'ON_HOLD', 'COMPLETED']),
}).refine((v) => !v.start_date || !v.end_date || v.end_date >= v.start_date, { path: ['end_date'], message: 'Cannot be before the start date' })
type F = z.infer<typeof schema>

const blank: F = { code: '', name: '', client_name: '', location_id: '', start_date: '', end_date: '', status: 'ACTIVE' }
const toForm = (p: Project): F => ({ code: p.code, name: p.name, client_name: p.client_name, location_id: p.location_id ?? '', start_date: p.start_date ?? '', end_date: p.end_date ?? '', status: p.status })

/** Project master: where an employee works for a client. Attendance, payroll and expense reports filter by it. */
export function ProjectsPage() {
  const qc = useQueryClient()
  const toast = useToast()
  const { locations } = useMasters()
  const [editing, setEditing] = useState<Project | 'new' | null>(null)
  const list = useQuery({ queryKey: ['org', 'projects'], queryFn: () => orgApi.list<Project>('projects') })
  const save = useMutation({
    mutationFn: (f: F) => {
      const body = { ...f, location_id: f.location_id || null }
      return editing === 'new' || !editing ? orgApi.create<Project>('projects', body) : orgApi.update<Project>('projects', editing.id, body)
    },
    onSuccess: () => { toast.success('Saved'); setEditing(null); void qc.invalidateQueries({ queryKey: ['org', 'projects'] }) },
  })
  const fields: FieldDef<F>[] = [
    { name: 'code', label: 'Code', required: true, disabled: editing !== 'new', hint: editing === 'new' ? 'Capital letters, digits, - or _' : 'The code cannot be changed' },
    { name: 'name', label: 'Project name', required: true },
    { name: 'client_name', label: 'Client' },
    { name: 'location_id', label: 'Work location', kind: 'select', placeholder: 'None', options: locations.map((l) => ({ value: l.id, label: `${l.code} · ${l.name}` })) },
    { name: 'start_date', label: 'Start date', kind: 'date' },
    { name: 'end_date', label: 'End date', kind: 'date' },
    { name: 'status', label: 'Status', kind: 'select', options: STATUSES, hint: 'A completed project takes no new employees' },
  ]
  const columns: ColumnDef<Project, any>[] = [
    { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } },
    { accessorKey: 'name', header: 'Project', meta: { filter: 'text' } },
    { accessorKey: 'client_name', header: 'Client', cell: (c) => c.getValue<string>() || '—', meta: { filter: 'text', exportValue: (r: Project) => r.client_name } },
    { accessorKey: 'location', header: 'Location', cell: (c) => c.getValue<string | undefined>() ?? '—', meta: { exportValue: (r: Project) => r.location ?? '' } },
    { accessorKey: 'start_date', header: 'Start', cell: (c) => fmtDate(c.getValue<string | undefined>()), meta: { exportValue: (r: Project) => fmtDate(r.start_date) } },
    { accessorKey: 'end_date', header: 'End', cell: (c) => fmtDate(c.getValue<string | undefined>()), meta: { exportValue: (r: Project) => fmtDate(r.end_date) } },
    { accessorKey: 'employee_count', header: 'Employees' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} />, meta: { exportValue: (r: Project) => r.status } },
  ]
  return (
    <>
      <PageHeader title="Project" crumbs={[{ label: 'Master Data' }]} />
      <DataTable<Project> columns={columns} data={list.data?.items ?? []} loading={list.isLoading} getRowId={(r) => r.id} onAdd={() => setEditing('new')} exportName="Projects"
        rowActions={(r) => <IconButton label="Edit" onClick={() => setEditing(r)}><Pencil className="size-4" /></IconButton>} />
      <Modal open={!!editing} onClose={() => setEditing(null)} title={editing === 'new' ? 'Add Project' : 'Edit Project'}
        footer={<><Button variant="text" onClick={() => setEditing(null)}>Cancel</Button><Button type="submit" form="project-form" loading={save.isPending}>Save</Button></>}>
        {editing && <FormBuilder<F> id="project-form" hideActions schema={schema} fields={fields} defaultValues={editing === 'new' ? blank : toForm(editing)} onSubmit={(f) => save.mutateAsync(f)} />}
      </Modal>
    </>
  )
}
