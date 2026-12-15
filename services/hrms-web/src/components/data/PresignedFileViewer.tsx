import { ExternalLink, FileText } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { Spinner } from '@/components/ui/Skeleton'
import type { PresignedFile } from '@/lib/api/types'

/**
 * A local copy of a PDF for the preview frame. The presigned link is sent as a download and Chrome draws no PDF in a
 * sandboxed frame, so the frame would stay blank. The type is forced, so the copy can only ever be read as a PDF.
 */
async function asPdf(url: string): Promise<string | undefined> {
  try {
    const r = await fetch(url)
    if (!r.ok || !r.headers.get('content-type')?.startsWith('application/pdf')) return undefined
    return URL.createObjectURL(new Blob([await r.arrayBuffer()], { type: 'application/pdf' }))
  } catch {
    return undefined
  }
}

/** Shows a private document through a short-lived presigned URL, fetched only when opened. */
export function PresignedFileViewer({ queryKey, fetchUrl, title = 'Document', label = 'View document' }: {
  queryKey: readonly unknown[]; fetchUrl: () => Promise<PresignedFile>; title?: string; label?: string
}) {
  const [open, setOpen] = useState(false)
  const q = useQuery({ queryKey: [...queryKey, 'presigned'], queryFn: async () => { const file = await fetchUrl(); return { ...file, pdf: await asPdf(file.url) } }, enabled: open, staleTime: 0, gcTime: 0 })
  const pdf = q.data?.pdf
  useEffect(() => () => { if (pdf) URL.revokeObjectURL(pdf) }, [pdf])
  return (
    <>
      <Button variant="outlined" size="sm" icon={<FileText className="size-4" />} onClick={() => setOpen(true)}>{label}</Button>
      <Modal open={open} onClose={() => setOpen(false)} title={title} size="lg"
        footer={q.data && <a href={q.data.url} target="_blank" rel="noreferrer noopener"><Button variant="text" icon={<ExternalLink className="size-4" />}>Open in new tab</Button></a>}>
        {q.isLoading && <div className="grid h-72 place-items-center"><Spinner /></div>}
        {q.isError && <p className="text-danger" role="alert">The document link could not be created. Please try again.</p>}
        {q.data && (/\.(png|jpe?g)(\?|$)/i.test(q.data.url)
          ? <img src={q.data.url} alt={title} className="mx-auto max-h-[70vh] rounded" />
          : pdf
            ? <iframe src={pdf} title={title} className="h-[70vh] w-full rounded border border-line-soft" />
            // A sandboxed frame on the download link stays blank in Chrome, so say so and offer the link instead.
            : <div className="grid h-72 place-items-center rounded border border-line-soft text-center" role="status">
                <p className="max-w-sm text-body text-ink-muted">This document cannot be previewed here. Use <strong>Open in new tab</strong> below to view or download it.</p>
              </div>)}
        {q.data && <p className="mt-2 text-caption text-ink-muted">This link expires shortly; reopen the document to get a fresh one.</p>}
      </Modal>
    </>
  )
}
