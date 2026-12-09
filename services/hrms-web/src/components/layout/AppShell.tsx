import { useEffect, useRef, useState } from 'react'
import { Outlet, useLocation } from 'react-router-dom'
import { useAuth } from '@/lib/auth/AuthContext'
import { cn } from '@/lib/cn'
import { navFor } from '@/routes/nav'
import { BottomNav } from './BottomNav'
import { Sidebar } from './Sidebar'
import { Topbar } from './Topbar'

/** Chrome shared by every signed-in page: top bar, role-based sidebar, content area and footer. */
export function AppShell() {
  const { user } = useAuth()
  const [collapsed, setCollapsed] = useState(false)
  const [mobile, setMobile] = useState(false)
  const [desktop, setDesktop] = useState(() => window.matchMedia('(min-width: 1024px)').matches)
  const menuRef = useRef<HTMLButtonElement>(null)
  const { pathname } = useLocation()
  useEffect(() => setMobile(false), [pathname])
  useEffect(() => {
    const mq = window.matchMedia('(min-width: 1024px)')
    const on = () => { setDesktop(mq.matches); if (mq.matches) setMobile(false) }
    mq.addEventListener('change', on)
    return () => mq.removeEventListener('change', on)
  }, [])
  // Escape closes the drawer and hands focus back to the hamburger that opened it.
  useEffect(() => {
    if (!mobile) return
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') { setMobile(false); menuRef.current?.focus() } }
    document.addEventListener('keydown', k)
    return () => document.removeEventListener('keydown', k)
  }, [mobile])
  const closeDrawer = (restore = true) => { setMobile(false); if (restore) menuRef.current?.focus() }
  if (!user) return null
  const items = navFor(user.role)
  const toggle = () => (window.matchMedia('(min-width: 1024px)').matches ? setCollapsed((c) => !c) : setMobile((m) => !m))
  return (
    <div className="min-h-screen bg-page">
      <a href="#main" className="sr-only focus:not-sr-only focus:fixed focus:left-2 focus:top-2 focus:z-[2000] focus:rounded focus:bg-white focus:px-3 focus:py-2">Skip to content</a>
      <Topbar onMenu={toggle} items={items} menuRef={menuRef} drawerOpen={mobile} />
      <Sidebar items={items} collapsed={collapsed} desktop={desktop} mobileOpen={mobile} hidden={!desktop && !mobile} onClose={closeDrawer} />
      <div className={cn('flex min-h-screen flex-col pt-topbar transition-[padding] duration-200 ease-mui', collapsed ? 'lg:pl-sidebar-collapsed' : 'lg:pl-sidebar')}>
        {/* pb-24 keeps the last row of any page clear of the fixed bottom bar on phones */}
        <main id="main" className="flex-1 p-3 pb-24 sm:p-4 sm:pb-24 md:pb-6"><Outlet /></main>
        <footer className="mb-[calc(56px+env(safe-area-inset-bottom))] py-3 text-center text-small text-ink-muted md:mb-0">© {new Date().getFullYear()} company. All rights reserved.</footer>
      </div>
      <BottomNav role={user.role} drawerOpen={mobile} onMore={() => setMobile((m) => !m)} />
    </div>
  )
}
