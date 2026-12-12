import { useMutation, useQueryClient } from '@tanstack/react-query'
import { StatusBadge } from '@/components/ui/Badge'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { useToast } from '@/components/ui/Toast'
import { payrollApi, type MyDecl, type TaxSection } from '@/lib/api/payroll'
import { fmtDateTime } from '@/lib/format'
import { fmtPaise } from '@/lib/money'
import { AddProof, ProofList, SECTION_LABEL } from './TaxProofs'

/** The employee's proofs per declared section, with HR's decision on each. */
export function MyTaxProofs({ data }: { data: MyDecl }) {
  const qc = useQueryClient(); const toast = useToast()
  const refresh = () => void qc.invalidateQueries({ queryKey: ['payroll', 'my-decl'] })
  const upload = useMutation({ mutationFn: (v: { section: TaxSection; file: File }) => payrollApi.uploadProof(data.financial_year, v.section, v.file),
    onSuccess: () => { toast.success('Proof uploaded'); refresh() }, onError: toast.error })
  const remove = useMutation({ mutationFn: (id: string) => payrollApi.removeProof(id),
    onSuccess: () => { toast.success('Proof removed'); refresh() }, onError: toast.error })
  const lines = data.declaration?.lines ?? []
  if (lines.length === 0) return null
  return (
    <Card>
      <CardHeader title="Tax proofs" subtitle="PDF, JPG or PNG up to 5 MB for each declared section." />
      <CardBody className="space-y-3">
        {data.proof_required && <p role="status" className="text-small text-warning">Actual-proof mode is on: only approved amounts reduce your tax this month.</p>}
        {lines.map((l) => (
          <section key={l.section} aria-label={SECTION_LABEL[l.section]} className="rounded border border-line-soft p-3">
            <div className="flex flex-wrap items-center justify-between gap-2"><h3 className="font-medium">{SECTION_LABEL[l.section]}</h3><StatusBadge status={l.status} /></div>
            <p className="mb-2 text-small text-ink-muted">Declared {fmtPaise(l.declared_paise)}{l.status === 'APPROVED' && ` · approved ${fmtPaise(l.verified_paise ?? 0)}`}</p>
            {l.reviewer_remarks && <p className={`mb-1 text-small ${l.status === 'REJECTED' ? 'text-danger' : ''}`}>HR remarks: {l.reviewer_remarks}</p>}
            {l.reviewed_at && <p className="mb-1 text-caption text-ink-muted">Reviewed by {l.reviewed_by_name || 'HR'} on {fmtDateTime(l.reviewed_at)}</p>}
            <ProofList proofs={l.proofs} own onRemove={l.status === 'APPROVED' ? undefined : (p) => remove.mutate(p.id)} />
            {l.status !== 'APPROVED' && <div className="mt-2"><AddProof label={`Upload proof for ${SECTION_LABEL[l.section]}`} busy={upload.isPending && upload.variables?.section === l.section} onPick={(file) => upload.mutate({ section: l.section, file })} /></div>}
          </section>
        ))}
      </CardBody>
    </Card>
  )
}
