import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Eye, Pencil, UserPlus } from 'lucide-react'
import { useMemo, useState } from 'react'
import { useNavigate } from 'react-router-dom'
import { Button, IconButton } from '@/components/ui/Button'
import { StatusBadge } from '@/components/ui/Badge'
import { Select } from '@/components/ui/Select'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { employeeApi } from '@/lib/api/endpoints'
import type { Employee } from '@/lib/api/types'
import { fmtDate, fullName } from '@/lib/format'
import { ProjectFilter } from '@/components/data/ProjectFilter'
import { useMasters } from '../shared/useMasters'

export function EmployeeListPage({ base = '/admin/employees', canCreate = true }: { base?: string; canCreate?: boolean }) {
  const nav = useNavigate()
  const m = useMasters()
  const [status, setStatus] = useState('')
  const [dept, setDept] = useState('')
  const [project, setProject] = useState('')
  const q = useQuery({
    queryKey: ['employees', 'list', status, dept, project],
    queryFn: () => employeeApi.list({ status: status || undefined, department_id: dept || undefined, project_id: project || undefined, page_size: 100 }),
  })
  const columns = useMemo<ColumnDef<Employee>[]>(() => [
    { accessorKey: 'emp_code', header: 'Emp ID', meta: { filter: 'text' } },
    { id: 'name', header: 'Name', accessorFn: fullName, meta: { filter: 'text' } },
    { accessorKey: 'role', header: 'Role', cell: (c) => c.getValue<string>().toLowerCase().replace(/^./, (x) => x.toUpperCase()) },
    { accessorKey: 'department', header: 'Department' },
    { accessorKey: 'designation', header: 'Designation' },
    { accessorKey: 'project_code', header: 'Project', cell: (c) => c.getValue<string | undefined>() ?? '—', meta: { exportValue: (r: Employee) => r.project_code ?? '' } },
    { accessorKey: 'supervisor_name', header: 'Supervisor' },
    { accessorKey: 'doj', header: 'Joined', cell: (c) => fmtDate(c.getValue<string>()), meta: { exportValue: (r) => r.doj } },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
  ], [])
  return (
    <>
      <PageHeader title="Employees" crumbs={[{ label: 'People' }]}
        actions={canCreate ? <Button icon={<UserPlus className="size-4" />} onClick={() => nav(`${base}/new`)}>Onboard employee</Button> : undefined} />
      <DataTable<Employee> columns={columns} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Employees" onRowClick={(r) => nav(`${base}/${r.id}`)}
        toolbar={<>
          <Select label="Status" value={status} onChange={(e) => setStatus(e.target.value)} placeholder="All" wrapperClassName="w-full sm:w-40"
            options={['ACTIVE', 'ON_NOTICE', 'SUSPENDED', 'EXITED'].map((v) => ({ value: v, label: v.replace('_', ' ').toLowerCase() }))} />
          <Select label="Department" value={dept} onChange={(e) => setDept(e.target.value)} placeholder="All" wrapperClassName="w-full sm:w-48" options={m.departments.map((d) => ({ value: d.id, label: d.name }))} />
          <ProjectFilter value={project} onChange={setProject} className="w-full sm:w-48" />
        </>}
        rowActions={(r) => (
          <>
            <IconButton label="View" onClick={() => nav(`${base}/${r.id}`)}><Eye className="size-4" /></IconButton>
            {canCreate && <IconButton label="Edit" onClick={() => nav(`${base}/${r.id}/edit`)}><Pencil className="size-4" /></IconButton>}
          </>)} />
      {q.data && q.data.total > q.data.items.length && <p className="mt-2 text-small text-ink-muted">Showing the first {q.data.items.length} of {q.data.total}. Filter by status or department to narrow down.</p>}
    </>
  )
}
