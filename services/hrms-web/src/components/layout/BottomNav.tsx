import { Ellipsis } from 'lucide-react'
import { Link, useLocation } from 'react-router-dom'
import type { Role } from '@/lib/api/types'
import { cn } from '@/lib/cn'
import { bottomTabsFor, tabMatches } from '@/routes/nav'

/** Height of the bar's content row; the drawer, main padding and toasts offset themselves by this plus the safe-area inset. */
export const BOTTOM_NAV_H = 56

const itemCls = 'flex min-h-[56px] min-w-0 flex-col items-center justify-center gap-0.5 px-0.5 text-[11px] tracking-tight transition-colors'

/** Thumb-reach navigation for phones (< md): role-aware pinned destinations plus "More", which opens the full labelled drawer. */
export function BottomNav({ role, drawerOpen, onMore }: { role: Role; drawerOpen: boolean; onMore: () => void }) {
  const { pathname } = useLocation()
  const tabs = bottomTabsFor(role)
  const active = tabs.findIndex((t) => tabMatches(t, pathname))
  // "More" is lit while the drawer is open, or when the current page is not one of the pinned tabs.
  const moreActive = drawerOpen || active < 0
  return (
    <nav aria-label="Primary" data-testid="bottom-nav"
      className="fixed inset-x-0 bottom-0 z-[35] bg-surface pb-[env(safe-area-inset-bottom)] shadow-[0_-1px_0_rgba(0,0,0,.12),0_-2px_8px_rgba(0,0,0,.08)] md:hidden">
      <ul className="grid" style={{ gridTemplateColumns: `repeat(${tabs.length + 1}, minmax(0, 1fr))` }}>
        {tabs.map((t, i) => {
          const on = !drawerOpen && i === active
          const Icon = t.icon
          return (
            <li key={t.to} className="min-w-0">
              <Link to={t.to} aria-current={on ? 'page' : undefined} className={cn(itemCls, on ? 'font-medium text-primary-700' : 'text-ink-muted active:bg-black/5')}>
                <span className={cn('grid h-7 w-12 place-items-center rounded-full transition-colors', on && 'bg-primary-100')}><Icon className="size-5" aria-hidden /></span>
                <span className="max-w-full truncate leading-none">{t.label}</span>
              </Link>
            </li>)
        })}
        <li className="min-w-0">
          <button type="button" aria-expanded={drawerOpen} aria-controls="app-nav" onClick={onMore} data-active={moreActive}
            className={cn(itemCls, 'w-full', moreActive ? 'font-medium text-primary-700' : 'text-ink-muted active:bg-black/5')}>
            <span className={cn('grid h-7 w-12 place-items-center rounded-full transition-colors', moreActive && 'bg-primary-100')}><Ellipsis className="size-5" aria-hidden /></span>
            <span className="leading-none">More</span>
          </button>
        </li>
      </ul>
    </nav>
  )
}
