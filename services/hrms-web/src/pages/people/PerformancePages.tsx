import { DatePicker } from '@/components/ui/DatePicker'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import type { ColumnDef } from '@tanstack/react-table'
import { Pencil, Play, Square } from 'lucide-react'
import { useState } from 'react'
import { DataTable } from '@/components/data/DataTable'
import { StatCard } from '@/components/data/StatCard'
import { PageHeader } from '@/components/layout/PageHeader'
import { StatusBadge } from '@/components/ui/Badge'
import { Button, IconButton } from '@/components/ui/Button'
import { Card } from '@/components/ui/Card'
import { ConfirmDialog } from '@/components/ui/ConfirmDialog'
import { Drawer } from '@/components/ui/Drawer'
import { EmptyState } from '@/components/ui/EmptyState'
import { Input, Textarea } from '@/components/ui/Input'
import { Modal, ModalActions } from '@/components/ui/Modal'
import { Select } from '@/components/ui/Select'
import { useToast } from '@/components/ui/Toast'
import { peopleApi, type Cycle, type Goal, type Review } from '@/lib/api/people'
import { fmtDate } from '@/lib/format'
import { KV, Progress, RATINGS, ViewButton } from './shared'

const empty = { name: '', period_start: '', period_end: '', self_review_deadline: '', manager_review_deadline: '' }

/** Admin: create cycles, open and close them, and watch appraisal progress across the company. */
export function PerformanceCyclesPage() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'cycles'], queryFn: peopleApi.cycles })
  const [edit, setEdit] = useState<{ id?: string } | null>(null)
  const [f, setF] = useState(empty)
  const [confirm, setConfirm] = useState<{ c: Cycle; action: 'activate' | 'close' } | null>(null)
  const [sel, setSel] = useState<string | null>(null)
  const ov = useQuery({ queryKey: ['people', 'overview', sel], queryFn: () => peopleApi.overview(sel!), enabled: !!sel })
  const done = () => { void qc.invalidateQueries({ queryKey: ['people'] }) }
  const save = useMutation({ mutationFn: () => peopleApi.saveCycle(edit?.id, f), onSuccess: () => { toast.success('Cycle saved'); setEdit(null); done() }, onError: toast.error })
  const act = useMutation({ mutationFn: (v: { id: string; a: 'activate' | 'close' }) => peopleApi.cycleAction(v.id, v.a),
    onSuccess: (_, v) => { toast.success(v.a === 'activate' ? 'Cycle opened: reviews created for every working employee' : 'Cycle closed'); setConfirm(null); done() }, onError: toast.error })
  const items = q.data?.items ?? []
  const open = (c?: Cycle) => { setF(c ? { name: c.name, period_start: c.period_start, period_end: c.period_end, self_review_deadline: c.self_review_deadline, manager_review_deadline: c.manager_review_deadline } : empty); setEdit({ id: c?.id }) }
  const cols: ColumnDef<Cycle, any>[] = [
    { accessorKey: 'name', header: 'Cycle', meta: { filter: 'text' } },
    { id: 'period', header: 'Period', accessorFn: (c) => `${fmtDate(c.period_start)} – ${fmtDate(c.period_end)}` },
    { accessorKey: 'self_review_deadline', header: 'Self review by', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'manager_review_deadline', header: 'Manager review by', cell: (c) => fmtDate(c.getValue<string>()) },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { id: 'progress', header: 'Completed', accessorFn: (c) => `${c.completed} / ${c.reviews}` },
  ]
  const o = ov.data
  const ocols: ColumnDef<Review, any>[] = [
    { accessorKey: 'emp_code', header: 'Emp ID' }, { accessorKey: 'employee_name', header: 'Employee' },
    { accessorKey: 'status', header: 'Status', cell: (c) => <StatusBadge status={c.getValue<string>()} /> },
    { accessorKey: 'self_rating', header: 'Self', cell: (c) => c.getValue<number | null>() ?? '—' },
    { accessorKey: 'final_rating', header: 'Final', cell: (c) => c.getValue<number | null>() ?? '—' },
  ]
  return (<>
    <PageHeader title="Performance Cycles" subtitle="Open a cycle to start goal setting and appraisals for everyone who is working." />
    <DataTable<Cycle> columns={cols} data={items} loading={q.isLoading} getRowId={(r) => r.id} emptyTitle="No review cycles yet" onAdd={() => open()} addLabel="Add"
      rowActions={(r) => (<>
        <ViewButton name={r.name} onClick={() => setSel(r.id)} />
        {r.status !== 'CLOSED' && <IconButton label={`Edit ${r.name}`} onClick={() => open(r)}><Pencil className="size-4" /></IconButton>}
        {r.status === 'DRAFT' && <IconButton label={`Open ${r.name}`} onClick={() => setConfirm({ c: r, action: 'activate' })}><Play className="size-4" /></IconButton>}
        {r.status === 'ACTIVE' && <IconButton label={`Close ${r.name}`} onClick={() => setConfirm({ c: r, action: 'close' })}><Square className="size-4" /></IconButton>}
      </>)} />
    <Modal open={!!edit} onClose={() => setEdit(null)} title={edit?.id ? 'Edit review cycle' : 'New review cycle'}
      footer={<ModalActions onCancel={() => setEdit(null)} loading={save.isPending} disabled={!f.name.trim() || !f.period_start || !f.period_end || !f.self_review_deadline || !f.manager_review_deadline} onSubmit={() => save.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label="Name" value={f.name} wrapperClassName="sm:col-span-2" onChange={(e) => setF({ ...f, name: e.target.value })} data-autofocus />
        <DatePicker label="Period start" value={f.period_start} onChange={(e) => setF({ ...f, period_start: e.target.value })} />
        <DatePicker label="Period end" value={f.period_end} onChange={(e) => setF({ ...f, period_end: e.target.value })} />
        <DatePicker label="Self review deadline" value={f.self_review_deadline} onChange={(e) => setF({ ...f, self_review_deadline: e.target.value })} />
        <DatePicker label="Manager review deadline" value={f.manager_review_deadline} onChange={(e) => setF({ ...f, manager_review_deadline: e.target.value })} />
      </div>
    </Modal>
    <ConfirmDialog open={!!confirm} onCancel={() => setConfirm(null)} loading={act.isPending} confirmLabel={confirm?.action === 'activate' ? 'Open cycle' : 'Close cycle'}
      title={confirm?.action === 'activate' ? 'Open this cycle?' : 'Close this cycle?'}
      message={confirm?.action === 'activate' ? 'A review is created for every working employee and supervisors can start assigning goals.' : 'Goals and reviews can no longer be changed once the cycle is closed.'}
      onConfirm={() => confirm && act.mutate({ id: confirm.c.id, a: confirm.action })} />
    <Drawer open={!!sel} onClose={() => setSel(null)} title={o?.cycle.name ?? 'Cycle'} subtitle={o ? `${o.cycle.completed} of ${o.cycle.reviews} appraisals complete` : undefined} width="w-[min(100vw,720px)]">
      {o && <DataTable<Review> columns={ocols} data={o.items} getRowId={(r) => r.id} emptyTitle="No reviews yet — open the cycle to create them" pageSizes={[10, 25]} />}
    </Drawer>
  </>)
}

function GoalRows({ goals, onProgress }: { goals: Goal[]; onProgress?: (g: Goal) => void }) {
  if (!goals.length) return <p className="text-small text-ink-muted">No goals assigned yet.</p>
  return (
    <ul className="divide-y divide-line-soft rounded border border-line-soft">
      {goals.map((g) => (
        <li key={g.id} className="flex flex-wrap items-center justify-between gap-3 p-3">
          <div className="min-w-0 flex-1">
            <p className="text-small font-medium">{g.title} <span className="font-normal text-ink-muted">· weight {g.weightage_pct}%</span></p>
            {g.target_metric && <p className="text-caption text-ink-muted">Target: {g.target_metric}</p>}
            {g.description && <p className="mt-1 text-caption">{g.description}</p>}
          </div>
          <Progress pct={g.progress_pct} label={g.title} />
          <StatusBadge status={g.status} />
          {onProgress && g.status !== 'CANCELLED' && <Button size="sm" variant="outlined" onClick={() => onProgress(g)}>Update</Button>}
        </li>))}
    </ul>
  )
}

function ProgressDialog({ goal, onClose, run }: { goal: Goal | null; onClose: () => void; run: (id: string, pct: number) => Promise<unknown> }) {
  const [v, setV] = useState<string | null>(null)
  const [busy, setBusy] = useState(false)
  const cur = v ?? String(goal?.progress_pct ?? 0)
  const n = Number(cur)
  return (
    <Modal open={!!goal} onClose={() => { setV(null); onClose() }} title={goal?.title ?? ''} size="sm"
      footer={<ModalActions onCancel={() => { setV(null); onClose() }} submitLabel="Save" loading={busy} disabled={!Number.isInteger(n) || n < 0 || n > 100}
        onSubmit={async () => { setBusy(true); try { await run(goal!.id, n); setV(null); onClose() } finally { setBusy(false) } }} />}>
      <Input label="Progress (%)" type="number" min={0} max={100} value={cur} onChange={(e) => setV(e.target.value)} hint="100 marks the goal completed" data-autofocus />
    </Modal>
  )
}

/** Employee (and supervisor as an employee): goals, progress, self-appraisal and the finished review. */
export function MyPerformancePage() {
  const qc = useQueryClient(); const toast = useToast()
  const q = useQuery({ queryKey: ['people', 'mine'], queryFn: peopleApi.myPerformance })
  const [goal, setGoal] = useState<Goal | null>(null)
  const [self, setSelf] = useState<Review | null>(null)
  const [f, setF] = useState({ rating: '', comments: '' })
  const refresh = () => qc.invalidateQueries({ queryKey: ['people'] })
  const submit = useMutation({ mutationFn: () => peopleApi.selfReview(self!.cycle_id, { self_rating: Number(f.rating), self_comments: f.comments }),
    onSuccess: () => { toast.success('Self-appraisal submitted'); setSelf(null); void refresh() }, onError: toast.error })
  const items = q.data?.items ?? []
  return (<>
    <PageHeader title="My Goals & Appraisal" subtitle="Track your goals, submit your self-appraisal and read your manager's feedback." />
    {q.isLoading ? null : items.length === 0 ? <EmptyState title="No review cycle yet" description="Your appraisal appears here once HR opens a cycle." /> : (
      <div className="space-y-6">
        {items.map((r) => (
          <Card key={r.id} className="space-y-4 p-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div><h2 className="text-h6">{r.cycle_name}</h2><p className="text-small text-ink-muted">Weighted goal score: {r.goal_score_pct ?? '—'}{r.goal_score_pct != null ? '%' : ''}</p></div>
              <StatusBadge status={r.status} />
            </div>
            <GoalRows goals={r.goals ?? []} onProgress={r.status !== 'COMPLETED' ? setGoal : undefined} />
            <dl className="grid gap-3 sm:grid-cols-2">
              <KV k="Self rating">{r.self_rating ?? 'Not submitted'}</KV>
              <KV k="Final rating">{r.final_rating ?? 'Pending manager review'}</KV>
              {r.self_comments && <KV k="Your comments">{r.self_comments}</KV>}
              {r.status === 'COMPLETED' && r.manager_comments && <KV k="Manager feedback">{r.manager_comments}</KV>}
            </dl>
            {r.status === 'PENDING_SELF' && <Button onClick={() => { setF({ rating: '', comments: '' }); setSelf(r) }}>Submit self-appraisal</Button>}
          </Card>))}
      </div>)}
    <ProgressDialog goal={goal} onClose={() => setGoal(null)} run={async (id, pct) => { try { await peopleApi.myGoalProgress(id, pct); toast.success('Progress updated'); await refresh() } catch (e) { toast.error(e); throw e } }} />
    <Modal open={!!self} onClose={() => setSelf(null)} title={`Self-appraisal – ${self?.cycle_name ?? ''}`}
      footer={<ModalActions onCancel={() => setSelf(null)} submitLabel="Submit" loading={submit.isPending} disabled={!f.rating} onSubmit={() => submit.mutate()} />}>
      <div className="space-y-4">
        <Select label="Your rating" value={f.rating} onChange={(e) => setF({ ...f, rating: e.target.value })} options={RATINGS} />
        <Textarea label="Comments" rows={5} value={f.comments} onChange={(e) => setF({ ...f, comments: e.target.value })} hint="You cannot change this after submitting" />
      </div>
    </Modal>
  </>)
}

/** Supervisor: assign goals, update progress and score direct reports. */
export function TeamPerformancePage() {
  const qc = useQueryClient(); const toast = useToast()
  const cycles = useQuery({ queryKey: ['people', 'cycles', 'team'], queryFn: peopleApi.myPerformance })
  const mine = cycles.data?.items ?? []
  // Supervisors cannot list cycles directly; offer the cycles they themselves are part of.
  const [cycle, setCycle] = useState('')
  const cid = cycle || mine.find((r) => r.status !== 'COMPLETED')?.cycle_id || mine[0]?.cycle_id || ''
  const team = useQuery({ queryKey: ['people', 'team', cid], queryFn: () => peopleApi.team(cid), enabled: !!cid })
  const [goalFor, setGoalFor] = useState<Review | null>(null)
  const [g, setG] = useState({ title: '', description: '', target_metric: '', weightage_pct: '' })
  const [scoring, setScoring] = useState<Review | null>(null)
  const [s, setS] = useState({ rating: '', comments: '' })
  const [prog, setProg] = useState<Goal | null>(null)
  const refresh = () => qc.invalidateQueries({ queryKey: ['people'] })
  const assign = useMutation({ mutationFn: () => peopleApi.assignGoal({ cycle_id: cid, employee_id: goalFor!.employee_id, title: g.title, description: g.description, target_metric: g.target_metric, weightage_pct: Number(g.weightage_pct) }),
    onSuccess: () => { toast.success('Goal assigned'); setGoalFor(null); void refresh() }, onError: toast.error })
  const score = useMutation({ mutationFn: () => peopleApi.score(scoring!.id, { manager_rating: Number(s.rating), manager_comments: s.comments }),
    onSuccess: () => { toast.success('Review scored'); setScoring(null); void refresh() }, onError: toast.error })
  const rows = team.data?.items ?? []
  const pending = rows.filter((r) => r.status === 'PENDING_MANAGER').length
  return (<>
    <PageHeader title="Team Performance" subtitle="Set goals for your direct reports and score their appraisals." />
    <div className="grid gap-x-4 gap-y-8 pb-6 pt-6 sm:grid-cols-3">
      <StatCard label="Team members" value={rows.length} loading={team.isLoading} />
      <StatCard label="Awaiting your score" value={pending} tone="warning" loading={team.isLoading} />
      <StatCard label="Completed" value={rows.filter((r) => r.status === 'COMPLETED').length} tone="success" loading={team.isLoading} />
    </div>
    {mine.length > 1 && <div className="mb-4 max-w-xs"><Select label="Cycle" placeholder={null} value={cid} onChange={(e) => setCycle(e.target.value)} options={mine.map((r) => ({ value: r.cycle_id, label: r.cycle_name }))} /></div>}
    {!cid ? <EmptyState title="No review cycle is open" description="Goals and scoring become available once HR opens a cycle." /> : rows.length === 0 && !team.isLoading ? <EmptyState title="No direct reports in this cycle" /> : (
      <div className="space-y-4">
        {rows.map((r) => (
          <Card key={r.id} className="space-y-3 p-4">
            <div className="flex flex-wrap items-center justify-between gap-3">
              <div><h2 className="text-body font-medium">{r.employee_name} <span className="text-small font-normal text-ink-muted">{r.emp_code}</span></h2>
                <p className="text-caption text-ink-muted">Goal score {r.goal_score_pct ?? '—'}{r.goal_score_pct != null ? '%' : ''} · self rating {r.self_rating ?? '—'}{r.status === 'COMPLETED' ? ` · final ${r.final_rating}` : ''}</p></div>
              <div className="flex flex-wrap items-center gap-2">
                <StatusBadge status={r.status} />
                <Button size="sm" variant="outlined" onClick={() => { setG({ title: '', description: '', target_metric: '', weightage_pct: '' }); setGoalFor(r) }}>Assign goal</Button>
                {r.status === 'PENDING_MANAGER' && <Button size="sm" onClick={() => { setS({ rating: '', comments: '' }); setScoring(r) }}>Score</Button>}
              </div>
            </div>
            <GoalRows goals={r.goals ?? []} onProgress={setProg} />
            {r.self_comments && <p className="rounded bg-surface-alt p-3 text-small"><span className="text-ink-muted">Self-appraisal: </span>{r.self_comments}</p>}
          </Card>))}
      </div>)}
    <Modal open={!!goalFor} onClose={() => setGoalFor(null)} title={`Assign a goal to ${goalFor?.employee_name ?? ''}`}
      footer={<ModalActions onCancel={() => setGoalFor(null)} submitLabel="Assign" loading={assign.isPending} disabled={!g.title.trim() || !(Number(g.weightage_pct) >= 1 && Number(g.weightage_pct) <= 100)} onSubmit={() => assign.mutate()} />}>
      <div className="grid gap-4 sm:grid-cols-2">
        <Input label="Title" value={g.title} wrapperClassName="sm:col-span-2" onChange={(e) => setG({ ...g, title: e.target.value })} data-autofocus />
        <Input label="Target metric" value={g.target_metric} onChange={(e) => setG({ ...g, target_metric: e.target.value })} hint="e.g. rework below 2%" />
        <Input label="Weightage (%)" type="number" min={1} max={100} value={g.weightage_pct} onChange={(e) => setG({ ...g, weightage_pct: e.target.value })} hint="All goals of one person total up to 100" />
        <Textarea label="Description" rows={3} value={g.description} wrapperClassName="sm:col-span-2" onChange={(e) => setG({ ...g, description: e.target.value })} />
      </div>
    </Modal>
    <Modal open={!!scoring} onClose={() => setScoring(null)} title={`Score ${scoring?.employee_name ?? ''}`}
      footer={<ModalActions onCancel={() => setScoring(null)} submitLabel="Complete review" loading={score.isPending} disabled={!s.rating} onSubmit={() => score.mutate()} />}>
      <div className="space-y-4">
        {scoring && <p className="text-small text-ink-muted">Self rating {scoring.self_rating}{scoring.self_comments ? ` — “${scoring.self_comments}”` : ''}</p>}
        <Select label="Your rating" value={s.rating} onChange={(e) => setS({ ...s, rating: e.target.value })} options={RATINGS} />
        <Textarea label="Feedback" rows={4} value={s.comments} onChange={(e) => setS({ ...s, comments: e.target.value })} hint="Your rating becomes the final rating and cannot be changed" />
      </div>
    </Modal>
    <ProgressDialog goal={prog} onClose={() => setProg(null)} run={async (id, pct) => { try { await peopleApi.updateTeamGoal(id, { progress_pct: pct }); toast.success('Progress updated'); await refresh() } catch (e) { toast.error(e); throw e } }} />
  </>)
}
