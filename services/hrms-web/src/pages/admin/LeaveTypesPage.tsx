import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil, SlidersHorizontal } from 'lucide-react'
import { useState } from 'react'
import { z } from 'zod'
import { Badge, StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { useToast } from '@/components/ui/Toast'
import { DataTable } from '@/components/data/DataTable'
import { FormBuilder } from '@/components/data/Form'
import { PageHeader } from '@/components/layout/PageHeader'
import { leaveApi } from '@/lib/api/endpoints'
import type { LeaveType, LeaveTypeInput } from '@/lib/api/types'
import { BalanceAdjustModal } from './BalanceAdjustModal'

const yes = (b: boolean) => (b ? <Badge tone="success">Yes</Badge> : <Badge>No</Badge>)
const cols: ColumnDef<LeaveType>[] = [
  { accessorKey: 'code', header: 'Code', meta: { filter: 'text' } }, { accessorKey: 'name', header: 'Name', meta: { filter: 'text' } },
  { accessorKey: 'accrual', header: 'Accrual' }, { accessorKey: 'annual_days', header: 'Days / year' }, { accessorKey: 'carry_forward_max', header: 'Carry forward' },
  { accessorKey: 'paid', header: 'Paid', cell: (c) => yes(c.getValue<boolean>()), meta: { exportValue: (r) => (r.paid ? 'Yes' : 'No') } },
  { accessorKey: 'half_day_allowed', header: 'Half day', cell: (c) => yes(c.getValue<boolean>()), meta: { exportValue: (r) => (r.half_day_allowed ? 'Yes' : 'No') } },
  { accessorKey: 'active', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<boolean>() ? 'ACTIVE' : 'INACTIVE'} />, meta: { exportValue: (r) => (r.active ? 'Active' : 'Inactive') } },
]

// an empty number input reads as NaN
const optionalDays = z.preprocess((v) => (typeof v === 'number' && Number.isNaN(v) ? undefined : v), z.number().int().min(1, 'At least 1').optional())
const days = z.number({ error: 'Enter a number' }).min(0, 'Cannot be negative').max(366, 'At most 366')
const schema = z.object({
  code: z.string().trim().regex(/^[A-Za-z0-9_-]{1,10}$/, '1-10 characters: letters, digits, _ or -'),
  name: z.string().trim().min(1, 'Required').max(80),
  accrual: z.enum(['YEARLY', 'MONTHLY', 'NONE']),
  annual_days: days, carry_forward_max: days,
  max_consecutive_days: optionalDays,
  gender: z.enum(['', 'MALE', 'FEMALE', 'OTHER']),
  paid: z.boolean(), tracked: z.boolean(), half_day_allowed: z.boolean(), count_weekly_offs: z.boolean(), active: z.boolean(),
}).refine((v) => v.accrual === 'NONE' || (v.tracked && v.annual_days > 0), { path: ['accrual'], message: 'A yearly or monthly type needs a tracked balance and days per year' })
type F = z.infer<typeof schema>

const blank: F = { code: '', name: '', accrual: 'YEARLY', annual_days: 12, carry_forward_max: 0, max_consecutive_days: undefined, gender: '', paid: true, tracked: true, half_day_allowed: true, count_weekly_offs: false, active: true }

export function LeaveTypesPage() {
  const toast = useToast()
  const qc = useQueryClient()
  const [editing, setEditing] = useState<LeaveType | 'new' | null>(null)
  const [adjusting, setAdjusting] = useState(false)
  const q = useQuery({ queryKey: ['leave', 'types'], queryFn: leaveApi.types })
  const row = editing && editing !== 'new' ? editing : null
  const save = useMutation({
    mutationFn: (v: F) => {
      const body: LeaveTypeInput = { ...v, code: v.code.toUpperCase(), gender: v.gender || undefined }
      return row ? leaveApi.updateType(row.id, body) : leaveApi.createType(body)
    },
    onSuccess: () => { toast.success(row ? 'Leave type updated' : 'Leave type added'); setEditing(null); void qc.invalidateQueries({ queryKey: ['leave'] }) },
  })
  const initial: F = row
    ? { code: row.code, name: row.name, accrual: row.accrual, annual_days: row.annual_days, carry_forward_max: row.carry_forward_max, max_consecutive_days: row.max_consecutive_days,
      gender: (row.gender ?? '') as F['gender'], paid: row.paid, tracked: row.tracked, half_day_allowed: row.half_day_allowed, count_weekly_offs: row.count_weekly_offs, active: row.active }
    : blank
  return (
    <>
      <PageHeader title="Leave Types" crumbs={[{ label: 'Leave' }]} subtitle="Defaults are seeded when the company is approved."
        actions={<Button variant="outlined" icon={<SlidersHorizontal className="size-4" />} onClick={() => setAdjusting(true)}>Adjust balance</Button>} />
      <DataTable<LeaveType> columns={cols} data={q.data?.items ?? []} loading={q.isLoading} getRowId={(r) => r.id} exportName="Leave types"
        onAdd={() => setEditing('new')} addLabel="Add"
        rowActions={(r) => <IconButton label={`Edit ${r.name}`} onClick={() => setEditing(r)}><Pencil className="size-4" /></IconButton>} />
      <Modal open={!!editing} onClose={() => setEditing(null)} title={row ? `Edit ${row.name}` : 'Add leave type'}
        footer={<><Button variant="text" onClick={() => setEditing(null)}>Cancel</Button><Button type="submit" form="leave-type-form" loading={save.isPending}>Save</Button></>}>
        {editing && (
          <FormBuilder<F> id="leave-type-form" hideActions schema={schema} defaultValues={initial} onSubmit={(v) => save.mutateAsync(v)}
            fields={[
              { name: 'code', label: 'Code', required: true, disabled: !!row, maxLength: 10, hint: row ? 'The code cannot change' : undefined },
              { name: 'name', label: 'Name', required: true, maxLength: 80 },
              { name: 'accrual', label: 'Accrual', kind: 'select', required: true, options: [{ value: 'YEARLY', label: 'Yearly' }, { value: 'MONTHLY', label: 'Monthly' }, { value: 'NONE', label: 'None' }] },
              { name: 'annual_days', label: 'Days per year', kind: 'number', required: true },
              { name: 'carry_forward_max', label: 'Carry forward (max days)', kind: 'number', required: true },
              { name: 'max_consecutive_days', label: 'Max consecutive days', kind: 'number', hint: 'Optional' },
              { name: 'gender', label: 'Applies to', kind: 'select', placeholder: 'Everyone', options: [{ value: 'MALE', label: 'Male' }, { value: 'FEMALE', label: 'Female' }, { value: 'OTHER', label: 'Other' }],
                disabled: !!row?.gender, hint: row?.gender ? 'A restriction cannot be removed once set' : undefined },
              { name: 'paid', label: 'Paid leave', kind: 'switch' },
              { name: 'tracked', label: 'Keeps a balance', kind: 'switch' },
              { name: 'half_day_allowed', label: 'Half days allowed', kind: 'switch' },
              { name: 'count_weekly_offs', label: 'Weekly offs count as leave', kind: 'switch' },
              ...(row ? [{ name: 'active' as const, label: 'Active', kind: 'switch' as const }] : []),
            ]} />)}
      </Modal>
      {adjusting && <BalanceAdjustModal onClose={() => setAdjusting(false)} />}
    </>
  )
}
