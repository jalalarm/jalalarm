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

// Sidebar lists the agents that manage jm, workspaces with their features and
// sessions, then contexts; requests, sandboxes and settings stay at the bottom.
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
  // section is a heading over its items. Folded, it lights up for the page of
  // an item too, which can't be seen then.
  const section = (s: Selection, label: string, add: Selection, addTitle: string, kinds: Selection['kind'][], items: React.ReactNode, empty: boolean) => {
    const key = `section/${s.kind}`
    const open = props.open[key] ?? true
    const lit = same(s, sel) || !open && kinds.includes(sel.kind)
    return (
      <div key={key}>
        <div className="group">
          <button className="twisty" title={`${open ? 'Fold' : 'Unfold'} ${label}`} aria-expanded={open} onClick={() => props.toggle(key)}>{open ? '▾' : '▸'}</button>
          <span className={'heading' + (lit ? ' selected' : '')} onClick={() => select(s)}>{label}</span>
          <button title={addTitle} onClick={() => { if (!open) props.toggle(key); select(add) }}>+</button>
        </div>
        {!open ? null : snap && empty ? <div className="side-empty">none yet</div> : items}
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
          <button className="twisty" onClick={() => props.toggle(key)}>{ss.length ? (open ? '▾' : '▸') : ''}</button>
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
          <button className="twisty" onClick={() => props.toggle(key)}>{fts.length ? (open ? '▾' : '▸') : ''}</button>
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
        {section({ kind: 'managers' }, 'Management', { kind: 'manager-new' }, 'New agent that manages jm', ['manager'],
          managers.map(m => item({ kind: 'manager', name: m.name }, <><Dot state={m.running ? 'run' : 'off'} />{m.name}</>, 'ctx')), !managers.length)}
        {section({ kind: 'workspaces' }, 'Workspaces', { kind: 'ws-new' }, 'New workspace', ['ws', 'feature', 'session'],
          workspaces.map(workspace), !workspaces.length)}
        {section({ kind: 'contexts' }, 'Contexts', { kind: 'ctx-new' }, 'New context', ['ctx'],
          contexts.map(c => item({ kind: 'ctx', name: c.name }, c.name, 'ctx')), !contexts.length)}
      </div>
      <div className="side-bottom">
        {item({ kind: 'approvals' }, <>Requests{pending ? <span className="badge">{pending}</span> : null}</>)}
        <div className="item" onClick={() => select({ kind: 'sandboxes' })}>Sandboxes</div>
        {item({ kind: 'sandboxes' }, 'Usage', 'sub')}
        {item({ kind: 'kit' }, 'sbx kit', 'sub')}
        {item({ kind: 'settings' }, <>Settings{snap && !snap.mcp.running ? <Dot state="warn" /> : null}</>)}
      </div>
    </div>
  )
}
