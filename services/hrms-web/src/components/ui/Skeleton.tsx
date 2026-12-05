import { cn } from '@/lib/cn'

export const Skeleton = ({ className }: { className?: string }) => <div aria-hidden className={cn('skeleton h-4 w-full', className)} />

export function Spinner({ className }: { className?: string }) {
  return <span role="status" aria-label="Loading" className={cn('inline-block size-6 animate-spin rounded-full border-[3px] border-primary-200 border-t-primary', className)} />
}

export function PageLoader() {
  return <div className="grid min-h-[40vh] place-items-center"><Spinner className="size-9" /></div>
}
