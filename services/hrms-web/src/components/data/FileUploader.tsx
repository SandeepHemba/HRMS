import { FileUp, X } from 'lucide-react'
import { useRef, useState } from 'react'
import { cn } from '@/lib/cn'

/** Drag-and-drop / click-to-pick file field with client-side type and size checks (the server re-checks). */
export function FileUploader({ label, accept = ['application/pdf', 'image/jpeg', 'image/png'], maxBytes = 5 * 1024 * 1024, value, onChange, error, hint }: {
  label: string; accept?: string[]; maxBytes?: number; value: File | null; onChange: (f: File | null) => void; error?: string; hint?: string
}) {
  const input = useRef<HTMLInputElement>(null)
  const [over, setOver] = useState(false)
  const [local, setLocal] = useState<string>()

  const take = (f?: File | null) => {
    if (!f) return
    if (!accept.includes(f.type)) return setLocal(`Unsupported file type. Allowed: ${accept.map((a) => a.split('/')[1]!.toUpperCase()).join(', ')}.`)
    if (f.size > maxBytes) return setLocal(`File is larger than ${(maxBytes / 1024 / 1024).toFixed(0)} MB.`)
    setLocal(undefined)
    onChange(f)
  }
  const msg = error ?? local
  return (
    <div>
      <div role="button" tabIndex={0} aria-label={label}
        onClick={() => input.current?.click()} onKeyDown={(e) => { if (e.key === 'Enter' || e.key === ' ') { e.preventDefault(); input.current?.click() } }}
        onDragOver={(e) => { e.preventDefault(); setOver(true) }} onDragLeave={() => setOver(false)}
        onDrop={(e) => { e.preventDefault(); setOver(false); take(e.dataTransfer.files[0]) }}
        className={cn('flex min-h-[88px] cursor-pointer flex-col items-center justify-center gap-1 rounded border-2 border-dashed px-4 py-4 text-center transition-colors',
          over ? 'border-primary bg-primary-50' : msg ? 'border-danger' : 'border-line hover:border-primary')}>
        <input ref={input} type="file" accept={accept.join(',')} className="sr-only" tabIndex={-1} onChange={(e) => { take(e.target.files?.[0]); e.target.value = '' }} />
        {value ? (
          <div className="flex items-center gap-2 text-small">
            <FileUp className="size-5 text-primary" aria-hidden />
            <span className="font-medium">{value.name}</span>
            <span className="text-ink-muted">{(value.size / 1024).toFixed(0)} KB</span>
            <button type="button" aria-label="Remove file" onClick={(e) => { e.stopPropagation(); onChange(null) }} className="rounded-full p-1 hover:bg-black/10"><X className="size-4" /></button>
          </div>
        ) : (
          <>
            <FileUp className="size-6 text-primary" aria-hidden />
            <p className="text-small"><span className="font-medium text-primary">{label}</span> — drop a file or click to browse</p>
            {hint && <p className="text-caption text-ink-muted">{hint}</p>}
          </>)}
      </div>
      {msg && <p role="alert" className="mx-1 mt-1 text-caption text-danger">{msg}</p>}
    </div>
  )
}
