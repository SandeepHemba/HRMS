import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useState } from 'react'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { leaveApi } from '@/lib/api/endpoints'
import { isApiError } from '@/lib/api/errors'
import { useEmployeeOptions } from '../people/shared'

/** A manual correction of one leave balance: always a new ledger line with its reason. */
export function BalanceAdjustModal({ employeeId, onClose }: { employeeId?: string; onClose: () => void }) {
  const toast = useToast()
  const qc = useQueryClient()
  const { options: employees } = useEmployeeOptions()
  const types = useQuery({ queryKey: ['leave', 'types'], queryFn: leaveApi.types })
  const [emp, setEmp] = useState(employeeId ?? '')
  const [type, setType] = useState('')
  const [year, setYear] = useState(String(new Date().getFullYear()))
  const [delta, setDelta] = useState('')
  const [reason, setReason] = useState('')
  const [errors, setErrors] = useState<Record<string, string>>({})
  const bal = useQuery({ queryKey: ['leave', 'balances', emp, Number(year)], queryFn: () => leaveApi.balances(emp, Number(year)), enabled: !!emp && year.length === 4 })
  const current = bal.data?.items.find((b) => b.leave_type_id === type)?.balance
  const n = Number(delta)
  const result = current !== undefined && delta !== '' && Number.isFinite(n) ? Math.round((current + n) * 100) / 100 : undefined
  const negative = result !== undefined && result < 0
  const deltaError = errors.days ?? (negative ? `The balance cannot go below zero: ${current} is available` : delta !== '' && (!Number.isFinite(n) || n === 0) ? 'Enter a number other than zero' : undefined)

  const adjust = useMutation({
    mutationFn: () => leaveApi.adjust({ employee_id: emp, leave_type_id: type, year: Number(year), days: n, reason: reason.trim() }),
    onSuccess: () => { toast.success('Balance adjusted'); void qc.invalidateQueries({ queryKey: ['leave'] }); onClose() },
    onError: (e) => {
      if (isApiError(e) && Object.keys(e.details).length) setErrors(e.details)
      else setErrors({ form: isApiError(e) ? e.userMessage : 'Could not adjust the balance' })
    },
  })
  const ready = !!emp && !!type && delta !== '' && Number.isFinite(n) && n !== 0 && !negative && reason.trim().length >= 5 && year.length === 4
  const changed = () => setErrors({})

  return (
    <Modal open onClose={onClose} title="Adjust leave balance" footer={<ModalActions onCancel={onClose} submitLabel="Adjust" loading={adjust.isPending} disabled={!ready} onSubmit={() => adjust.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Select wrapperClassName="sm:col-span-2" label="Employee" required value={emp} onChange={(e) => { setEmp(e.target.value); changed() }} options={employees} error={errors.employee_id} />
        <Select label="Leave type" required value={type} onChange={(e) => { setType(e.target.value); changed() }} error={errors.leave_type_id}
          options={(types.data?.items ?? []).filter((t) => t.tracked && t.active).map((t) => ({ value: t.id, label: `${t.code} – ${t.name}` }))} />
        <Input label="Year" required type="number" value={year} onChange={(e) => { setYear(e.target.value); changed() }} error={errors.year} />
        <Input wrapperClassName="sm:col-span-2" label="Days to add or remove" required type="number" step="0.5" value={delta} onChange={(e) => { setDelta(e.target.value); changed() }}
          error={deltaError} hint="Use a negative number to remove days" />
        {current !== undefined && <p className="text-small text-ink-muted sm:col-span-2" role="status">Current balance {current}{result !== undefined && !negative ? ` → ${result}` : ''}</p>}
        <Textarea wrapperClassName="sm:col-span-2" label="Reason" required rows={3} maxLength={500} value={reason} onChange={(e) => { setReason(e.target.value); changed() }} error={errors.reason} hint="At least 5 characters; kept in the audit log" />
        {errors.form && <p role="alert" className="text-small text-danger sm:col-span-2">{errors.form}</p>}
      </div>
    </Modal>
  )
}
