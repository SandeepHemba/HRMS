import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { ArrowRight } from 'lucide-react'
import type { ReactNode } from 'react'
import { z } from 'zod'
import { Badge, type Tone } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { EmptyState } from '@/components/ui/EmptyState'
import { Modal } from '@/components/ui/Modal'
import { Spinner } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { FormBuilder } from '@/components/data/Form'
import { employeeApi } from '@/lib/api/endpoints'
import type { Employee, Movement, MovementType } from '@/lib/api/types'
import { fmtDate, fmtDateTime, todayIso } from '@/lib/format'
import { useMasters, useProjects, useSupervisors } from './useMasters'

const LABEL: Record<MovementType, string> = { TRANSFER: 'Transfer', PROMOTION: 'Promotion', TRANSFER_AND_PROMOTION: 'Transfer & promotion' }
const TONE: Record<MovementType, Tone> = { TRANSFER: 'info', PROMOTION: 'success', TRANSFER_AND_PROMOTION: 'primary' }
const FIELDS = [['department', 'Department'], ['designation', 'Designation'], ['location', 'Location'], ['project', 'Project'], ['supervisor', 'Reports to']] as const

/** Chronological Transfer & Promotion History: newest effective date first. `who` is an employee id, or 'me' for the own profile. */
export function MovementTimeline({ who, action }: { who: string; action?: ReactNode }) {
  const q = useQuery({ queryKey: ['employees', 'movements', who], queryFn: () => employeeApi.movements(who) })
  const items = q.data?.items ?? []
  return (
    <Card className="lg:col-span-3">
      <CardHeader title="Transfer & Promotion History" action={action} />
      <CardBody>
        {q.isLoading ? <Spinner /> : items.length === 0
          ? <EmptyState title="No transfers or promotions yet" description="Changes of department, designation, location or project appear here with their effective date." />
          : <ol className="relative space-y-5 border-l border-line-soft pl-5" aria-label="Transfer and promotion history">
            {items.map((m) => <TimelineItem key={m.id} m={m} />)}
          </ol>}
      </CardBody>
    </Card>
  )
}

function TimelineItem({ m }: { m: Movement }) {
  return (
    <li className="relative" data-testid="movement">
      <span className="absolute -left-[1.6rem] top-1.5 size-2.5 rounded-full bg-primary" aria-hidden />
      <div className="flex flex-wrap items-center gap-2">
        <span className="font-medium">{fmtDate(m.effective_date)}</span>
        <Badge tone={TONE[m.type]}>{LABEL[m.type]}</Badge>
        {m.source === 'PROFILE_UPDATE' && <Badge>Recorded from profile edit</Badge>}
      </div>
      <ul className="mt-1 space-y-0.5 text-small">
        {FIELDS.map(([k, label]) => {
          const c = m[k]
          return c ? <li key={k}><span className="text-ink-muted">{label}: </span>{c.from ?? 'None'} <ArrowRight className="mx-1 inline size-3.5 text-ink-muted" aria-label="changed to" /> <span className="font-medium">{c.to ?? 'None'}</span></li> : null
        })}
      </ul>
      {m.remarks && <p className="mt-1 text-small">{m.remarks}</p>}
      <p className="mt-1 text-caption text-ink-muted">Recorded {m.approved_by ? `by ${m.approved_by} ` : ''}on {fmtDateTime(m.created_at)}</p>
    </li>
  )
}

const schema = z.object({
  effective_date: z.string().min(1, 'Required'),
  department_id: z.string(), designation_id: z.string(), location_id: z.string(), project_id: z.string(), supervisor_id: z.string(),
  remarks: z.string().trim().min(3, 'Give a short reason (at least 3 characters)').max(500, 'Max 500 characters'),
})
type F = z.infer<typeof schema>

/** The Record Transfer / Promotion dialog. Leave a field on "No change" to keep the current value. */
export function RecordMovementModal({ employee: e, onClose }: { employee: Employee; onClose: () => void }) {
  const qc = useQueryClient()
  const toast = useToast()
  const m = useMasters()
  const { projects } = useProjects()
  const sups = useSupervisors()
  const save = useMutation({
    mutationFn: (v: F) => employeeApi.recordMovement(e.id, {
      effective_date: v.effective_date, remarks: v.remarks,
      department_id: v.department_id || undefined, designation_id: v.designation_id || undefined, location_id: v.location_id || undefined,
      project_id: v.project_id || undefined, supervisor_id: v.supervisor_id || undefined,
    }),
    onSuccess: () => { toast.success('Transfer / promotion recorded'); void qc.invalidateQueries({ queryKey: ['employees'] }); onClose() },
  })
  const other = <T extends { id: string }>(list: T[], cur?: string) => list.filter((x) => x.id !== cur)
  const opts = <T extends { id: string; name: string }>(list: T[], cur?: string) => other(list, cur).map((x) => ({ value: x.id, label: x.name }))
  return (
    <Modal open onClose={onClose} title={`Record Transfer / Promotion · ${e.first_name} ${e.last_name} (${e.emp_code})`}
      footer={<><Button variant="text" onClick={onClose}>Cancel</Button><Button type="submit" form="movement-form" loading={save.isPending}>Record</Button></>}>
      <FormBuilder<F> id="movement-form" hideActions columns={1} schema={schema}
        defaultValues={{ effective_date: todayIso(), department_id: '', designation_id: '', location_id: '', project_id: '', supervisor_id: '', remarks: '' }}
        onSubmit={(v, form) => {
          if (!v.department_id && !v.designation_id && !v.location_id && !v.project_id && !v.supervisor_id) {
            form.setError('designation_id', { message: 'Choose at least one thing that changes' })
            return undefined
          }
          return save.mutateAsync(v)
        }}
        fields={[
          { name: 'effective_date', label: 'Effective date', kind: 'date', required: true, min: e.doj, max: todayIso(), hint: 'Not before the joining date and not in the future' },
          { name: 'designation_id', label: `New designation (promotion) — now ${e.designation ?? '—'}`, kind: 'select', placeholder: 'No change', options: opts(m.designations, e.designation_id) },
          { name: 'department_id', label: `New department — now ${e.department ?? '—'}`, kind: 'select', placeholder: 'No change', options: opts(m.departments, e.department_id) },
          { name: 'location_id', label: `New location — now ${e.location ?? '—'}`, kind: 'select', placeholder: 'No change', options: opts(m.locations, e.location_id) },
          { name: 'project_id', label: `New project — now ${e.project_code ?? '—'}`, kind: 'select', placeholder: 'No change', hint: 'Completed projects take no new employees',
            options: other(projects, e.project_id).map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` })) },
          { name: 'supervisor_id', label: `New reporting supervisor — now ${e.supervisor_name ?? '—'}`, kind: 'select', placeholder: 'No change',
            options: (sups.data ?? []).filter((s) => s.id !== e.id && s.id !== e.supervisor_id).map((s) => ({ value: s.id, label: `${s.first_name} ${s.last_name} (${s.emp_code})` })) },
          { name: 'remarks', label: 'Remarks', kind: 'textarea', rows: 3, required: true, maxLength: 500 },
        ]} />
    </Modal>
  )
}

