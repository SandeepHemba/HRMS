import { Select } from '@/components/ui/Select'
import { useProjects } from '@/pages/shared/useMasters'

/** "All projects" dropdown for list and report filters; hidden while the company has no project. */
export function ProjectFilter({ value, onChange, className = 'w-full sm:w-52' }: { value: string; onChange: (id: string) => void; className?: string }) {
  const { projects } = useProjects(true)
  if (projects.length === 0) return null
  return <Select label="Project" placeholder="All projects" wrapperClassName={className} value={value} onChange={(e) => onChange(e.target.value)}
    options={projects.map((p) => ({ value: p.id, label: `${p.code} · ${p.name}` }))} />
}
