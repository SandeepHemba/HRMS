import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { LogIn, LogOut, MapPin } from 'lucide-react'
import { useEffect, useState } from 'react'
import { Badge } from '@/components/ui/Badge'
import { Button } from '@/components/ui/Button'
import { Card, CardBody, CardHeader } from '@/components/ui/Card'
import { Skeleton } from '@/components/ui/Skeleton'
import { useToast } from '@/components/ui/Toast'
import { attendanceApi, employeeApi, orgApi } from '@/lib/api/endpoints'
import type { Location } from '@/lib/api/types'
import { fmtDuration, fmtTime } from '@/lib/format'

function getPosition(): Promise<{ lat: number; lng: number }> {
  return new Promise((res, rej) => {
    if (!navigator.geolocation) return rej(new Error('Location is not available in this browser'))
    navigator.geolocation.getCurrentPosition((p) => res({ lat: p.coords.latitude, lng: p.coords.longitude }), () => rej(new Error('Allow location access to check in at this site')), { enableHighAccuracy: true, timeout: 10_000 })
  })
}

/** Check in / out with a live elapsed timer; asks for GPS only when the employee's location requires it. */
export function CheckInCard() {
  const qc = useQueryClient()
  const toast = useToast()
  const today = useQuery({ queryKey: ['attendance', 'today'], queryFn: attendanceApi.today, refetchInterval: 120_000 })
  const me = useQuery({ queryKey: ['employees', 'me'], queryFn: employeeApi.me })
  const locs = useQuery({ queryKey: ['org', 'locations'], queryFn: () => orgApi.list<Location>('locations') })
  const needGps = !!locs.data?.items.find((l) => l.id === me.data?.location_id)?.capture_gps
  // The latest still-open session wins, so a second check-in shows its own start time rather than the first session's.
  const open = today.data?.open_session ?? [...(today.data?.sessions ?? [])].filter((s) => !s.check_out_at).sort((a, b) => b.check_in_at.localeCompare(a.check_in_at))[0]
  const [now, setNow] = useState(() => Date.now())
  useEffect(() => { if (!open) return; const t = setInterval(() => setNow(Date.now()), 1000); return () => clearInterval(t) }, [open])

  const act = useMutation({
    mutationFn: async (kind: 'in' | 'out') => {
      const pos = needGps ? await getPosition() : undefined
      return kind === 'in' ? attendanceApi.checkIn(pos) : attendanceApi.checkOut(pos)
    },
    onSuccess: (_, k) => { toast.success(k === 'in' ? 'Checked in' : 'Checked out'); void qc.refetchQueries({ queryKey: ['attendance'] }) },
    onError: toast.error,
  })

  const elapsed = open ? now - new Date(open.check_in_at).getTime() : 0
  const remaining = open ? new Date(open.deadline_at).getTime() - now : 0
  return (
    <Card>
      <CardHeader title="Attendance" action={today.data && <Badge tone={open ? 'success' : 'neutral'} dot>{open ? 'Checked in' : 'Not checked in'}</Badge>} />
      <CardBody>
        {today.isLoading ? <Skeleton className="h-20" /> : (
          <div className="flex flex-wrap items-center justify-between gap-4">
            <div>
              {open ? (
                <>
                  <p className="font-mono text-h4 tabular-nums text-primary" aria-live="off">{fmtDuration(elapsed)}</p>
                  <p className="text-small text-ink-muted">Since {fmtTime(open.check_in_at)}{open.late_min > 0 && <> · <span className="text-warning">{open.late_min} min late</span></>}</p>
                  {remaining < 3_600_000 && <div className="mt-2"><Badge tone="warning">{remaining > 0 ? `Auto-closes in ${fmtDuration(remaining)}` : 'Past the 24-hour limit — will be marked absent'}</Badge></div>}
                </>
              ) : (
                <p className="text-body text-ink-muted">{today.data?.sessions.length ? `${today.data.sessions.length} session(s) today. Start another when you're back.` : 'You have not checked in today.'}</p>
              )}
              {needGps && <p className="mt-2 flex items-center gap-1 text-caption text-ink-muted"><MapPin className="size-3.5" />Location is recorded at this site</p>}
            </div>
            {open
              ? <Button variant="danger" size="md" className="w-full sm:w-auto" icon={<LogOut className="size-4" />} loading={act.isPending} onClick={() => act.mutate('out')}>Check out</Button>
              : <Button className="w-full sm:w-auto" icon={<LogIn className="size-4" />} loading={act.isPending} onClick={() => act.mutate('in')}>Check in</Button>}
          </div>)}
      </CardBody>
    </Card>
  )
}
