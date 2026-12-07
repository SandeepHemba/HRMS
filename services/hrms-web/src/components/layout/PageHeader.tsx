import { Fragment, type ReactNode } from 'react'
import { Link } from 'react-router-dom'
import { Card } from '@/components/ui/Card'

export interface Crumb { label: string; to?: string }

/** Breadcrumb trail plus the white title card used on every page of the reference. */
export function PageHeader({ title, crumbs = [], actions, subtitle }: { title: string; crumbs?: Crumb[]; actions?: ReactNode; subtitle?: ReactNode }) {
  const trail: Crumb[] = [{ label: 'HRMS', to: '/' }, ...crumbs]
  return (
    <header className="mb-3">
      <nav aria-label="Breadcrumb" className="mb-2 flex flex-wrap items-center gap-1.5 text-[13px] text-ink-muted">
        {trail.map((c, i) => (
          <Fragment key={`${c.label}-${i}`}>
            {i > 0 && <span aria-hidden>/</span>}
            {c.to ? <Link to={c.to} className="-mx-1 inline-block px-1 py-1 hover:text-primary hover:underline">{c.label}</Link> : <span>{c.label}</span>}
          </Fragment>))}
        <span aria-hidden>/</span>
        <span className="text-lg text-ink" aria-current="page">{title}</span>
      </nav>
      <Card className="flex flex-wrap items-center justify-between gap-3 px-4 py-3">
        <div>
          <h1 className="text-[1.05rem] font-medium leading-tight">{title}</h1>
          {subtitle && <p className="text-small text-ink-muted">{subtitle}</p>}
        </div>
        {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
      </Card>
    </header>
  )
}
