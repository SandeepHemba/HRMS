import { useQuery } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { DataTable } from '@/components/data/DataTable'
import { PageHeader } from '@/components/layout/PageHeader'
import { leaveApi } from '@/lib/api/endpoints'
import type { LeaveType } from '@/lib/api/types'

const yes = (b: boolean) => (b ? <Badge tone="success">Yes</Badge> : <Badge>No</Badge>)
const cols: ColumnDef<LeaveType>[] = [
  { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } },
  { accessorKey: 'accrual', header: 'Accrual' }, { accessorKey: 'annual_days', header: 'Days / year' }, { accessorKey: 'carry_forward_max', header: 'Carry forward' },
  { accessorKey: 'paid', header: 'Paid', cell: (c) => yes(c.getValue<boolean>()), meta: { exportValue: (r) => (r.paid ? 'Yes' : 'No') } },
  { accessorKey: 'half_day_allowed', header: 'Half day', cell: (c) => yes(c.getValue<boolean>()), meta: { exportValue: (r) => (r.half_day_allowed ? 'Yes' : 'No') } },
  { accessorKey: 'active', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'ACTIVE' : 'INACTIVE'} />, meta: { exportValue: (r) => (r.active ? 'Active' : 'Inactive') } },
]
export function LeaveTypesPage() {
  const q = useQuery({ queryKey: ['leave', 'types'], queryFn: leaveApi.types })
  return (<><PageHeader title="Leave Types" crumbs={[{ label: 'Leave' }]} subtitle="Defaults are seeded when the company is approved." /><DataTable<LeaveType> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Leave types" /></>)
}
