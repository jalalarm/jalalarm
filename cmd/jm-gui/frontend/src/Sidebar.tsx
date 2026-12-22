import type { FeatureView, Selection, Snapshot, WorkspaceView } from './types'
import { sameSel } from './nav'
import { Dot } from './ui'

const same = sameSel

// menuItem is the menu entry a page belongs to: forms light up their object.
function menuItem(s: Selection): Selection {
  switch (s.kind) {
    case 'ws-new': return { kind: 'workspaces' }
    case 'ws-edit':
    case 'ws-rules': return { kind: 'ws', name: s.name }
    case 'feature-new': return { kind: 'ws', name: s.ws }
    case 'repo-add': case 'push': case 'diff': case 'session-new': return { kind: 'feature', name: s.feature }
    case 'window-new': return { kind: 'session', feature: s.feature, name: s.session }
    case 'image': case 'image-new': return { kind: 'kit' }
    case 'manager-new': return { kind: 'managers' }
    case 'ctx-new': return { kind: 'contexts' }
    case 'ctx-edit':
    case 'ctx-rules': return { kind: 'ctx', name: s.name }
  }
  return s
}

// Twisty folds and unfolds what is below a menu entry; without anything
// there it only keeps the space.
function Twisty(props: { open: boolean; label: string; toggle: () => void }) {
  return (
    <button className="twisty" title={`${props.open ? 'Fold' : 'Unfold'} ${props.label}`} aria-expanded={props.open} onClick={props.toggle}>
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d={props.open ? 'M3.5 6 8 10.5 12.5 6' : 'M6 3.5 10.5 8 6 12.5'} /></svg>
    </button>
  )
}
const NoTwisty = () => <span className="twisty" />

// Sidebar lists events, the agents that manage jm, workspaces with their
// features and sessions, then contexts; sandboxes and settings stay at the bottom.
export function Sidebar(props: {
  snap: Snapshot | undefined
  open: Record<string, boolean>
  toggle: (key: string) => void
  sel: Selection
  select: (s: Selection) => void
}) {
  const { snap, select } = props
  const sel = menuItem(props.sel)
  const workspaces = snap?.workspaces ?? []
  const contexts = snap?.contexts ?? []
  const managers = snap?.managers ?? []
  const pending = (snap?.requests ?? []).length
  const item = (s: Selection, label: React.ReactNode, cls = '') => (
    <div key={JSON.stringify(s)} className={'item ' + cls + (same(s, sel) ? ' selected' : '')} onClick={() => select(s)}>{label}</div>
  )
  // top is an entry of the top level. One with items can be folded, and then
  // lights up for their pages too, which can't be seen.
  const top = (s: Selection, label: string, o: {
    note?: React.ReactNode // after the label
    add?: { page: Selection; title: string }
    items?: React.ReactNode[]
    kinds?: Selection['kind'][] // pages of the items
  } = {}) => {
    const key = `section/${s.kind}`
    const open = props.open[key] ?? true
    const lit = o.kinds && !open ? s.kind === sel.kind || o.kinds.includes(sel.kind) : same(s, sel) && !o.kinds?.includes(s.kind)
    return (
      <div key={key}>
        <div className={'item tree top' + (lit ? ' selected' : '')}>
          {o.items ? <Twisty open={open} label={label} toggle={() => props.toggle(key)} /> : <NoTwisty />}
          <span className="grow" onClick={() => select(s)}><span className="name">{label}</span>{o.note}</span>
          {o.add ? <button className="add" title={o.add.title} onClick={() => { if (!open) props.toggle(key); select(o.add!.page) }}>+</button> : null}
        </div>
        {!o.items || !open ? null : snap && !o.items.length ? <div className="side-empty">none yet</div> : o.items}
      </div>
    )
  }
  const feature = (f: FeatureView) => {
    const key = `feature/${f.name}`
    const open = props.open[key] ?? true
    const ss = f.sessions ?? []
    return (
      <div key={f.name}>
        <div className={'item tree feature' + (same({ kind: 'feature', name: f.name }, sel) ? ' selected' : '')}>
          {ss.length ? <Twisty open={open} label={f.name} toggle={() => props.toggle(key)} /> : <NoTwisty />}
          <span className="grow" title={f.name} onClick={() => select({ kind: 'feature', name: f.name })}>
            <Dot state={f.state === 'running' ? 'run' : f.state === 'missing' ? 'warn' : 'off'} /><span className="name">{f.name}</span>
            {f.pending ? <span className="badge">{f.pending}</span> : null}
          </span>
        </div>
        {open ? ss.map(s => item(
          { kind: 'session', feature: f.name, name: s.name },
          <><Dot state={s.running === 0 ? 'off' : s.running < s.windows ? 'part' : 'run'} />{s.name}
            <span className="dim small">{s.running ? ` ${s.running}/${s.windows}` : ' closed'}</span></>,
          'session',
        )) : null}
      </div>
    )
  }
  const workspace = (w: WorkspaceView) => {
    const key = `ws/${w.name}`
    const open = props.open[key] ?? true
    const fts = w.features ?? []
    return (
      <div key={w.name}>
        <div className={'item tree ws' + (same({ kind: 'ws', name: w.name }, sel) ? ' selected' : '')}>
          {fts.length ? <Twisty open={open} label={w.name} toggle={() => props.toggle(key)} /> : <NoTwisty />}
          <span className="grow" title={w.name} onClick={() => select({ kind: 'ws', name: w.name })}><span className="name">{w.name}</span></span>
          <button className="add" title={`New feature in ${w.name}`} onClick={() => select({ kind: 'feature-new', ws: w.name })}>+</button>
        </div>
        {open ? fts.map(feature) : null}
      </div>
    )
  }
  return (
    <div className="sidebar">
      <div className="side-scroll">
        {top({ kind: 'approvals' }, 'Events', { note: pending ? <span className="badge">{pending}</span> : null })}
        {top({ kind: 'managers' }, 'Management', {
          add: { page: { kind: 'manager-new' }, title: 'New agent that manages jm' }, kinds: ['manager'],
          items: managers.map(m => item({ kind: 'manager', name: m.name }, <><Dot state={m.running ? 'run' : 'off'} />{m.name}</>, 'sub')),
        })}
        {top({ kind: 'workspaces' }, 'Workspaces', {
          add: { page: { kind: 'ws-new' }, title: 'New workspace' }, kinds: ['ws', 'feature', 'session'], items: workspaces.map(workspace),
        })}
        {top({ kind: 'contexts' }, 'Contexts', {
          add: { page: { kind: 'ctx-new' }, title: 'New context' }, kinds: ['ctx'],
          items: contexts.map(c => item({ kind: 'ctx', name: c.name }, c.name, 'sub')),
        })}
      </div>
      <div className="side-bottom">
        {top({ kind: 'sandboxes' }, 'Sandboxes', { kinds: ['sandboxes', 'kit'], items: [item({ kind: 'sandboxes' }, 'Usage', 'sub'), item({ kind: 'kit' }, 'sbx kit', 'sub')] })}
        {top({ kind: 'settings' }, 'Settings', { note: snap && !snap.mcp.running ? <Dot state="warn" /> : null })}
      </div>
    </div>
  )
}
