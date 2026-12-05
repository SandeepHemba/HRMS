import { ExternalLink, FileText } from 'lucide-react'
import { useQuery } from '@tanstack/react-query'
import { useState } from 'react'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import { Spinner } from '@/components/ui/Skeleton'
import type { PresignedFile } from '@/lib/api/types'

/** Shows a private document through a short-lived presigned URL, fetched only when opened. */
export function PresignedFileViewer({ queryKey, fetchUrl, title = 'Document', label = 'View document' }: {
  queryKey: readonly unknown[]; fetchUrl: () => Promise<PresignedFile>; title?: string; label?: string
}) {
  const [open, setOpen] = useState(false)
  const q = useQuery({ queryKey: [...queryKey, 'presigned'], queryFn: fetchUrl, enabled: open, staleTime: 0, gcTime: 0 })
  return (
    <>
      <Button variant="outlined" size="sm" icon={<FileText className="size-4" />} onClick={() => setOpen(true)}>{label}</Button>
      <Modal open={open} onClose={() => setOpen(false)} title={title} size="lg"
        footer={q.data && <a href={q.data.url} target="_blank" rel="noreferrer noopener"><Button variant="text" icon={<ExternalLink className="size-4" />}>Open in new tab</Button></a>}>
        {q.isLoading && <div className="grid h-72 place-items-center"><Spinner /></div>}
        {q.isError && <p className="text-danger" role="alert">The document link could not be created. Please try again.</p>}
        {q.data && (/\.(png|jpe?g)(\?|$)/i.test(q.data.url)
          ? <img src={q.data.url} alt={title} className="mx-auto max-h-[70vh] rounded" />
          : <iframe src={q.data.url} title={title} className="h-[70vh] w-full rounded border border-line-soft" sandbox="allow-same-origin" />)}
        {q.data && <p className="mt-2 text-caption text-ink-muted">This link expires shortly; reopen the document to get a fresh one.</p>}
      </Modal>
    </>
  )
}
