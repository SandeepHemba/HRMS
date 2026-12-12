import { Eye, Trash2, Upload, X } from 'lucide-react'
import { useEffect, useRef, useState } from 'react'
import { IconButton } from '@/components/ui/Button'
import { useToast } from '@/components/ui/Toast'
import { fetchProof, type TaxProof, type TaxSection } from '@/lib/api/payroll'
import { fmtDateTime } from '@/lib/format'

export const SECTION_LABEL: Record<TaxSection, string> = { '80C': 'Section 80C', '80D': 'Section 80D', HRA: 'HRA — rent paid', '80CCD': 'NPS 80CCD(1B)', OTHER: 'Other deductions' }
const TYPES = ['application/pdf', 'image/jpeg', 'image/png']
const MAX_BYTES = 5 * 1024 * 1024

/** The files of one declared section, each with an inline preview and a download. */
export function ProofList({ proofs, own, onRemove }: { proofs: TaxProof[]; own: boolean; onRemove?: (p: TaxProof) => void }) {
  const toast = useToast()
  const [open, setOpen] = useState<{ id: string; url: string; type: string; name: string }>()
  useEffect(() => () => { if (open) URL.revokeObjectURL(open.url) }, [open])

  const load = async (p: TaxProof) => URL.createObjectURL(await fetchProof(p.id, own))
  const preview = async (p: TaxProof) => {
    if (open?.id === p.id) return setOpen(undefined)
    try { setOpen({ id: p.id, url: await load(p), type: p.content_type, name: p.file_name }) } catch (e) { toast.error(e) }
  }
  const download = async (p: TaxProof) => {
    try {
      const a = document.createElement('a')
      a.href = await load(p); a.download = p.file_name; a.click()
      setTimeout(() => URL.revokeObjectURL(a.href), 1000)
    } catch (e) { toast.error(e) }
  }
  if (proofs.length === 0) return <p className="text-caption text-ink-muted">No proof uploaded yet.</p>
  return (
    <ul className="space-y-1">
      {proofs.map((p) => (
        <li key={p.id} className="text-small">
          <div className="flex items-center gap-1">
            <div className="min-w-0 flex-1">
              <button type="button" className="max-w-full break-all text-left font-medium text-primary hover:underline" onClick={() => void download(p)} aria-label={`Download ${p.file_name}`}>{p.file_name}</button>
              <div className="text-caption text-ink-muted">{Math.max(1, Math.round(p.size_bytes / 1024))} KB · {fmtDateTime(p.uploaded_at)}</div>
            </div>
            <IconButton label={`Preview ${p.file_name}`} onClick={() => void preview(p)}>{open?.id === p.id ? <X className="size-4" /> : <Eye className="size-4" />}</IconButton>
            {onRemove && <IconButton label={`Remove ${p.file_name}`} onClick={() => onRemove(p)}><Trash2 className="size-4" /></IconButton>}
          </div>
          {open?.id === p.id && (open.type === 'application/pdf'
            ? <iframe title={`Preview of ${open.name}`} src={open.url} className="h-80 w-full rounded border border-line" />
            : <img alt={`Preview of ${open.name}`} src={open.url} className="max-h-80 max-w-full rounded border border-line" />)}
        </li>
      ))}
    </ul>
  )
}

/** Picks one receipt and hands it over at once; the server checks type and size again. */
export function AddProof({ label, busy, onPick }: { label: string; busy?: boolean; onPick: (f: File) => void }) {
  const input = useRef<HTMLInputElement>(null)
  const toast = useToast()
  return (<>
    <input ref={input} type="file" aria-label={label} accept={TYPES.join(',')} className="sr-only" tabIndex={-1}
      onChange={(e) => {
        const f = e.target.files?.[0]; e.target.value = ''
        if (!f) return
        if (!TYPES.includes(f.type)) return toast.error(new Error('Only PDF, JPG or PNG receipts are accepted.'))
        if (f.size > MAX_BYTES) return toast.error(new Error('The file is larger than 5 MB.'))
        onPick(f)
      }} />
    <button type="button" disabled={busy} onClick={() => input.current?.click()} className="inline-flex items-center gap-1 text-small font-medium text-primary hover:underline disabled:opacity-50">
      <Upload className="size-4" aria-hidden />{busy ? 'Uploading…' : 'Upload proof'}
    </button>
  </>)
}
