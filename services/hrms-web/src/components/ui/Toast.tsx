import { AlertCircle, CheckCircle2, Info, X } from 'lucide-react'
import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react'
import { isApiError } from '@/lib/api/errors'
import { cn } from '@/lib/cn'

type Kind = 'success' | 'error' | 'info'
interface ToastItem { id: number; kind: Kind; text: string }
interface Api { success: (t: string) => void; error: (e: unknown) => void; info: (t: string) => void }

const Ctx = createContext<Api | null>(null)
const styles: Record<Kind, string> = { success: 'bg-success', error: 'bg-danger', info: 'bg-info' }
const icons = { success: CheckCircle2, error: AlertCircle, info: Info }

export function ToastProvider({ children }: { children: ReactNode }) {
  const [items, setItems] = useState<ToastItem[]>([])
  const seq = useRef(0)
  const dismiss = useCallback((id: number) => setItems((l) => l.filter((t) => t.id !== id)), [])
  const push = useCallback((kind: Kind, text: string) => {
    const id = ++seq.current
    setItems((l) => [...l.slice(-3), { id, kind, text }])
    setTimeout(() => dismiss(id), kind === 'error' ? 7000 : 4000)
  }, [dismiss])
  const api = useMemo<Api>(() => ({
    success: (t) => push('success', t),
    info: (t) => push('info', t),
    // Accepts anything thrown: API errors map to their user-facing message.
    error: (e) => push('error', isApiError(e) ? e.userMessage : e instanceof Error ? e.message : String(e)),
  }), [push])
  return (
    <Ctx.Provider value={api}>
      {children}
      <div className="pointer-events-none fixed top-[calc(0.5rem+env(safe-area-inset-top))] left-1/2 md:top-auto md:bottom-4 z-[1400] flex w-[min(92vw,420px)] -translate-x-1/2 flex-col gap-2" aria-live="polite">
        {items.map((t) => {
          const Icon = icons[t.kind]
          return (
            <div key={t.id} role={t.kind === 'error' ? 'alert' : 'status'} className={cn('pointer-events-auto flex animate-pop-in items-start gap-3 rounded px-4 py-3 text-small text-white shadow-e8', styles[t.kind])}>
              <Icon className="mt-0.5 size-5 shrink-0" aria-hidden />
              <p className="flex-1">{t.text}</p>
              <button type="button" aria-label="Dismiss" onClick={() => dismiss(t.id)} className="-mr-1 rounded p-0.5 hover:bg-white/20"><X className="size-4" /></button>
            </div>
          )
        })}
      </div>
    </Ctx.Provider>
  )
}

export function useToast(): Api {
  const v = useContext(Ctx)
  if (!v) throw new Error('useToast must be used inside <ToastProvider>')
  return v
}
