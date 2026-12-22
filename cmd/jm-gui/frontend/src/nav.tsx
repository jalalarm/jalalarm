import type { Selection } from './types'

export const sameSel = (a: Selection, b: Selection) => JSON.stringify(a) === JSON.stringify(b)

const KINDS: Selection['kind'][] = ['workspaces', 'ws', 'ws-new', 'ws-edit', 'ws-rules', 'feature', 'feature-new', 'repo-add', 'push', 'diff',
  'session', 'session-new', 'window-new', 'contexts', 'ctx', 'ctx-new', 'ctx-edit', 'ctx-rules', 'approvals', 'sandboxes', 'kit', 'image', 'image-new', 'managers', 'manager', 'manager-new', 'settings',
  'projects', 'project-new', 'project', 'project-edit', 'lane-new', 'lane-edit', 'task-new', 'task', 'task-edit', 'task-start']

// savedSelection reads the page shown last. One saved by a version with
// hosts has another shape and is dropped.
export function savedSelection(): Selection {
  try {
    const s = JSON.parse(localStorage.getItem('jm.sel') ?? '')
    if (KINDS.includes(s?.kind) && !('host' in s)) return s
  } catch { /* none saved */ }
  return { kind: 'workspaces' }
}

export interface Crumb { label: string; to: Selection }

// crumbsOf is the path to a page; its last entry is the page itself.
// workspaceOf names the workspace of a feature.
export function crumbsOf(s: Selection, workspaceOf: (feature: string) => string | undefined): Crumb[] {
  const all: Crumb = { label: 'Workspaces', to: { kind: 'workspaces' } }
  const contexts: Crumb = { label: 'Contexts', to: { kind: 'contexts' } }
  const managers: Crumb = { label: 'Management', to: { kind: 'managers' } }
  const sandboxes: Crumb = { label: 'Sandboxes', to: { kind: 'sandboxes' } }
  const kit: Crumb[] = [sandboxes, { label: 'sbx kit', to: { kind: 'kit' } }]
  const ws = (name: string): Crumb[] => [all, { label: name, to: { kind: 'ws', name } }]
  const feature = (name: string): Crumb[] => {
    const w = workspaceOf(name)
    return [...(w ? ws(w) : [all]), { label: name, to: { kind: 'feature', name } }]
  }
  const session = (f: string, name: string): Crumb[] => [...feature(f), { label: name, to: { kind: 'session', feature: f, name } }]
  const ctx = (name: string): Crumb[] => [contexts, { label: name, to: { kind: 'ctx', name } }]
  const projects: Crumb = { label: 'Projects', to: { kind: 'projects' } }
  const project = (name: string): Crumb[] => [projects, { label: name, to: { kind: 'project', name } }]
  const task = (p: string, id: number): Crumb[] => [...project(p), { label: `Task ${id}`, to: { kind: 'task', project: p, id } }]
  const here = (label: string): Crumb => ({ label, to: s })
  switch (s.kind) {
    case 'workspaces': return [all]
    case 'ws-new': return [all, here('New workspace')]
    case 'ws': return ws(s.name)
    case 'ws-edit': return [...ws(s.name), here('Edit')]
    case 'ws-rules': return [...ws(s.name), here('Request rules')]
    case 'feature-new': return [...ws(s.ws), here('New feature')]
    case 'feature': return feature(s.name)
    case 'repo-add': return [...feature(s.feature), here('Add repos')]
    case 'push': return [...feature(s.feature), here('Push')]
    case 'diff': return [...feature(s.feature), here('Diff')]
    case 'session-new': return [...feature(s.feature), here('New session')]
    case 'session': return session(s.feature, s.name)
    case 'window-new': return [...session(s.feature, s.session), here('New window')]
    case 'projects': return [projects]
    case 'project-new': return [projects, here('New project')]
    case 'project': return project(s.name)
    case 'project-edit': return [...project(s.name), here('Edit')]
    case 'lane-new': return [...project(s.name), here('New swimlane')]
    case 'lane-edit': return [...project(s.project), here('Edit swimlane')]
    case 'task-new': return [...project(s.project), here('New task')]
    case 'task': return task(s.project, s.id)
    case 'task-edit': return [...task(s.project, s.id), here('Edit')]
    case 'task-start': return [...task(s.project, s.id), here('Start agent')]
    case 'contexts': return [contexts]
    case 'ctx-new': return [contexts, here('New context')]
    case 'ctx': return ctx(s.name)
    case 'ctx-edit': return [...ctx(s.name), here('Edit')]
    case 'ctx-rules': return [...ctx(s.name), here('Request rules')]
    case 'managers': return [managers]
    case 'manager-new': return [managers, here('New agent')]
    case 'manager': return [managers, here(s.name)]
    case 'approvals': return [here('Events')]
    case 'sandboxes': return [sandboxes, here('Usage')]
    case 'kit': return kit
    case 'image-new': return [...kit, here('New image')]
    case 'image': return [...kit, here(s.name)]
    case 'settings': return [here('Settings')]
  }
}

export function Breadcrumbs(props: { crumbs: Crumb[]; select: (s: Selection) => void }) {
  const last = props.crumbs.length - 1
  return (
    <nav className="crumbs" aria-label="Breadcrumb">
      {props.crumbs.map((c, i) => (
        <span key={i} className="crumb">
          {i ? <span className="crumb-sep">/</span> : null}
          {i === last ? <span aria-current="page">{c.label}</span>
            : <button className="crumb-link" onClick={() => props.select(c.to)}>{c.label}</button>}
        </span>
      ))}
    </nav>
  )
}
