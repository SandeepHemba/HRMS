import { useState, type ReactNode } from 'react'
import { Textarea } from './Input'
import { Modal, ModalActions } from './Modal'

/** Confirmation for destructive or irreversible actions; can require a reason (rejections, cancellations). */
export function ConfirmDialog({ open, title, message, confirmLabel = 'Confirm', onConfirm, onCancel, loading, reasonLabel, reasonMin = 0 }: {
  open: boolean; title: ReactNode; message?: ReactNode; confirmLabel?: string; loading?: boolean
  onConfirm: (reason: string) => void; onCancel: () => void; reasonLabel?: string; reasonMin?: number
}) {
  const [reason, setReason] = useState('')
  const needsReason = !!reasonLabel
  const invalid = needsReason && reason.trim().length < reasonMin
  const close = () => { setReason(''); onCancel() }
  return (
    <Modal open={open} onClose={close} title={title} size="sm"
      footer={<ModalActions onCancel={close} submitLabel={confirmLabel} loading={loading} disabled={invalid} onSubmit={() => onConfirm(reason.trim())} />}>
      {message && <p className="text-body text-ink-muted">{message}</p>}
      {needsReason && <div className="mt-4"><Textarea label={reasonLabel!} value={reason} onChange={(e) => setReason(e.target.value)} rows={3} data-autofocus hint={reasonMin ? `At least ${reasonMin} characters` : undefined} /></div>}
    </Modal>
  )
}
