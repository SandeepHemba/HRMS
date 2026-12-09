import type { Page } from '@playwright/test'

/**
 * Layout assertions shared by the responsive matrix. `layoutProblems` runs inside the page and returns a list of
 * human-readable defects; an empty list means the screen is clean at the current viewport.
 */

/** SPA navigation: no reload, so no token refresh (a reload per route hammers /auth/refresh and bounces the session to /login). */
export async function go(page: Page, route: string) {
  await page.evaluate((r) => { history.pushState({}, '', r); dispatchEvent(new PopStateEvent('popstate')) }, route)
  await page.waitForLoadState('networkidle').catch(() => {})
  await page.waitForTimeout(600)
}

const CHECK = () => {
  const W = innerWidth
  const vis = (e: Element) => { const r = e.getBoundingClientRect(); const s = getComputedStyle(e); return r.width > 0 && r.height > 0 && s.visibility !== 'hidden' && s.display !== 'none' }
  const closedDrawer = (e: Element) => { const n = e.closest('#app-nav'); return !!n && n.getBoundingClientRect().right <= 1 }
  const clipsX = (p: Element) => /(auto|scroll|hidden|clip)/.test(getComputedStyle(p).overflowX)
  const contained = (e: Element) => { for (let p = e.parentElement; p; p = p.parentElement) if (clipsX(p)) return true; return false }
  const desc = (e: Element) => {
    const el = e as HTMLElement
    const t = (el.getAttribute('aria-label') ?? el.textContent ?? '').trim().replace(/\s+/g, ' ').slice(0, 28)
    const c = (typeof el.className === 'string' ? el.className : '').split(' ').filter(Boolean).slice(0, 2).join('.')
    return `${el.tagName.toLowerCase()}${c ? '.' + c : ''} "${t}"`
  }
  const out: string[] = []
  const over = document.documentElement.scrollWidth - W
  if (over > 0) out.push(`page scrolls horizontally by ${over}px`)

  // nothing visible may stick out of the viewport unless a scroll container clips it
  for (const e of [...document.body.querySelectorAll('*')].slice(0, 8000)) {
    if (!vis(e) || closedDrawer(e) || e.closest('[data-testid=bottom-nav]') || e.closest('.sr-only')) continue
    const r = e.getBoundingClientRect()
    if ((r.right > W + 1 || r.left < -1) && !contained(e) && getComputedStyle(e).position !== 'fixed') out.push(`off-screen: ${desc(e)} (${Math.round(r.left)}..${Math.round(r.right)})`)
  }

  // buttons, links, tabs, table headers and titles must show their full text
  for (const e of document.querySelectorAll<HTMLElement>('button, a, [role=tab], th, label, h1, h2, h3, legend')) {
    if (!vis(e) || closedDrawer(e) || e.closest('[data-testid=bottom-nav]') || e.closest('#app-nav') || e.closest('.sr-only') || e.classList.contains('sr-only')) continue
    if (e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== 'inline') out.push(`clipped text: ${desc(e)} (${e.scrollWidth}>${e.clientWidth})`)
  }

  // table headers stay on one line (a header that wraps means the column was squashed)
  for (const th of document.querySelectorAll<HTMLElement>('table thead th')) {
    if (!vis(th) || !(th.textContent ?? '').trim()) continue
    const lh = parseFloat(getComputedStyle(th).lineHeight) || 20
    if (th.getBoundingClientRect().height > lh * 2 + 8) out.push(`table header wraps: ${desc(th)}`)
  }
  // every table sits in a horizontal scroll container (a wide table must scroll, not push the page)
  for (const t of document.querySelectorAll<HTMLElement>('table')) {
    if (!vis(t)) continue
    let ok = false
    for (let p = t.parentElement; p && p !== document.body; p = p.parentElement) if (clipsX(p)) { ok = true; break }
    if (!ok && t.getBoundingClientRect().right > W + 1) out.push('table is not inside a scroll container')
  }

  // controls must not sit on top of each other (each rect is clipped to its scrolling ancestors; the fixed top bar is excluded)
  const clip = (e: Element) => {
    const r = e.getBoundingClientRect(); let l = r.left, t = r.top, rt = r.right, b = r.bottom
    for (let p = e.parentElement; p && p !== document.body; p = p.parentElement) {
      const o = getComputedStyle(p)
      if (/(auto|scroll|hidden|clip)/.test(o.overflowX + o.overflowY)) { const q = p.getBoundingClientRect(); l = Math.max(l, q.left); t = Math.max(t, q.top); rt = Math.min(rt, q.right); b = Math.min(b, q.bottom) }
    }
    return { left: l, top: t, right: rt, bottom: b }
  }
  const ctl = [...document.querySelectorAll<HTMLElement>('button, a[href], input:not([type=checkbox]):not([type=radio]), select, textarea, [role=tab]')]
    .filter((e) => vis(e) && !closedDrawer(e) && !e.closest('#app-nav') && !e.closest('[data-testid=bottom-nav]') && !e.closest('.sr-only') && !e.closest('header.fixed')).slice(0, 400)
  const boxes = ctl.map((e) => ({ e, r: clip(e) }))
  for (let i = 0; i < boxes.length; i++) for (let j = i + 1; j < boxes.length; j++) {
    const a = boxes[i]!, b = boxes[j]!
    if (a.e.contains(b.e) || b.e.contains(a.e)) continue
    if (a.e.closest('.group') === b.e.closest('.group') && /(Show|Hide) password/.test(desc(a.e) + desc(b.e))) continue // the eye sits inside its field by design
    const w = Math.min(a.r.right, b.r.right) - Math.max(a.r.left, b.r.left), h = Math.min(a.r.bottom, b.r.bottom) - Math.max(a.r.top, b.r.top)
    if (w > 4 && h > 4) out.push(`overlap: ${desc(a.e)} x ${desc(b.e)} (${Math.round(w)}x${Math.round(h)})`)
  }

  // top bar: its controls never overlap each other
  const top = [...document.querySelectorAll<HTMLElement>('header.fixed button, header.fixed [title]')].filter(vis).map((e) => ({ n: desc(e), r: e.getBoundingClientRect() })).sort((a, b) => a.r.left - b.r.left)
  for (let i = 1; i < top.length; i++) if (top[i]!.r.left < top[i - 1]!.r.right - 0.5) out.push(`top bar overlap: ${top[i - 1]!.n} / ${top[i]!.n}`)

  // phone bottom bar: the end of the page (footer) must clear it
  const bar = document.querySelector('[data-testid=bottom-nav]')
  if (bar && getComputedStyle(bar).display !== 'none') {
    const f = document.querySelector('footer')
    if (f && f.getBoundingClientRect().bottom > bar.getBoundingClientRect().top + 1) out.push('footer is hidden behind the bottom bar')
  }
  return out
}

/** Scrolls to the end of the page (worst case for the bottom bar) and returns the defects found. */
export async function layoutProblems(page: Page): Promise<string[]> {
  await page.evaluate(() => window.scrollTo(0, document.documentElement.scrollHeight))
  await page.waitForTimeout(150)
  const r = await page.evaluate(CHECK)
  await page.evaluate(() => window.scrollTo(0, 0))
  return [...new Set(r)]
}

/** Defects inside an open dialog: it must fit the viewport and every control must sit inside it without clipping. */
export async function dialogProblems(page: Page): Promise<string[]> {
  return page.evaluate(() => {
    const d = document.querySelector('[role=dialog]')
    if (!d) return ['dialog is not open']
    const out: string[] = []
    const r = d.getBoundingClientRect()
    if (r.left < -0.5 || r.right > innerWidth + 0.5 || r.top < -0.5 || r.bottom > innerHeight + 0.5) out.push('dialog does not fit the viewport')
    const body = d.querySelector<HTMLElement>('.overflow-y-auto')
    if (body && body.scrollWidth > body.clientWidth + 1) out.push('dialog body scrolls horizontally')
    const sc = body?.getBoundingClientRect()
    const nm = (e: Element) => `${e.tagName.toLowerCase()} "${((e.getAttribute('aria-label') ?? e.textContent ?? '') as string).trim().slice(0, 24)}"`
    const els = [...d.querySelectorAll<HTMLElement>('button, a, label, input, select, textarea, legend')].filter((e) => { const b = e.getBoundingClientRect(); return b.width > 0 && b.height > 0 && getComputedStyle(e).visibility !== 'hidden' })
    for (const e of els) {
      const b = e.getBoundingClientRect()
      if (b.right > r.right + 1 || b.left < r.left - 1) out.push(`dialog control sticks out: ${nm(e)}`)
      if (/^(BUTTON|A|LABEL)$/.test(e.tagName) && e.scrollWidth > e.clientWidth + 1 && getComputedStyle(e).display !== 'inline') out.push(`dialog text clipped: ${nm(e)}`)
    }
    const ctl = els.filter((e) => /^(BUTTON|A|INPUT|SELECT|TEXTAREA)$/.test(e.tagName) && !(e as HTMLInputElement).type?.match(/checkbox|radio/)).slice(0, 200)
    const clipR = (e: Element) => { const q = e.getBoundingClientRect(); return sc && body!.contains(e) ? { left: Math.max(q.left, sc.left), right: Math.min(q.right, sc.right), top: Math.max(q.top, sc.top), bottom: Math.min(q.bottom, sc.bottom) } : q }
    for (let i = 0; i < ctl.length; i++) for (let j = i + 1; j < ctl.length; j++) {
      if (ctl[i]!.contains(ctl[j]!) || ctl[j]!.contains(ctl[i]!)) continue
      if (/(Show|Hide) password/.test((ctl[i]!.getAttribute('aria-label') ?? '') + (ctl[j]!.getAttribute('aria-label') ?? ''))) continue
      const a = clipR(ctl[i]!), b = clipR(ctl[j]!)
      const w = Math.min(a.right, b.right) - Math.max(a.left, b.left), h = Math.min(a.bottom, b.bottom) - Math.max(a.top, b.top)
      if (w > 4 && h > 4) out.push(`dialog overlap: ${nm(ctl[i]!)} x ${nm(ctl[j]!)}`)
    }
    return [...new Set(out)]
  })
}
