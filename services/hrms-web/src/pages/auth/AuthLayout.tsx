import type { ReactNode } from 'react'

/** Centered card on the page background, shared by every signed-out screen. */
export function AuthLayout({ title, subtitle, children, wide }: { title: string; subtitle?: ReactNode; children: ReactNode; wide?: boolean }) {
  return (
    <div className="grid min-h-screen place-items-center bg-page p-4 max-[359px]:p-3">
      <div className={`w-full ${wide ? 'max-w-2xl' : 'max-w-md'}`}>
        <div className="mb-4 flex items-center justify-center gap-2">
          <span className="grid size-10 place-items-center rounded-lg bg-primary text-xl font-bold text-white" aria-hidden>H</span>
          <span className="text-h5 font-medium text-primary">HRMS</span>
        </div>
        <div className="rounded bg-surface p-5 shadow-e4 min-[360px]:p-6 sm:p-8">
          <h1 className="text-h5 font-medium text-primary">{title}</h1>
          {subtitle && <p className="mt-1 text-small text-ink-muted">{subtitle}</p>}
          <div className="mt-6">{children}</div>
        </div>
      </div>
    </div>
  )
}
