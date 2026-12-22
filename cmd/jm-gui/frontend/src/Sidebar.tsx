import type { FeatureView, HostView, Selection, Snapshot } from './types'
import { Dot } from './ui'

export interface HostState { snap?: Snapshot; error: string; loading: boolean }

function same(a: Selection, b: Selection) {
  return JSON.stringify(a) === JSON.stringify(b)
}

export function Sidebar(props: {
  hosts: HostView[]
  states: Record<string, HostState>
  open: Record<string, boolean>
  toggle: (key: string) => void
  sel: Selection
  select: (s: Selection) => void
  pending: number
  onAddHost: () => void
  onNewWS: (host: string) => void
  onNewFeature: (host: string, ws: string) => void
  onNewCtx: (host: string) => void
}) {
  const { sel, select } = props
  const item = (s: Selection, label: React.ReactNode, cls = '') => (
    <div key={JSON.stringify(s)} className={'item ' + cls + (same(s, sel) ? ' selected' : '')} onClick={() => select(s)}>{label}</div>
  )
  const feature = (host: string, f: FeatureView) => {
    const key = `${host}/feature/${f.name}`
    const open = props.open[key] ?? true
    const ss = f.sessions ?? []
    return (
      <div key={f.name}>
        <div className={'item ws feature' + (same({ kind: 'feature', host, name: f.name }, sel) ? ' selected' : '')}>
          <button className="twisty" onClick={() => props.toggle(key)}>{ss.length ? (open ? '▾' : '▸') : ''}</button>
          <span className="grow" onClick={() => select({ kind: 'feature', host, name: f.name })}>
            <Dot state={f.state === 'running' ? 'run' : f.state === 'missing' ? 'warn' : 'off'} />{f.name}
            {f.pending ? <span className="badge">{f.pending}</span> : null}
          </span>
        </div>
        {open ? ss.map(s => item(
          { kind: 'session', host, feature: f.name, name: s.name },
          <><Dot state={s.running === 0 ? 'off' : s.running < s.windows ? 'part' : 'run'} />{s.name}
            <span className="dim small">{s.running ? ` ${s.running}/${s.windows}` : ' closed'}</span></>,
          'session',
        )) : null}
      </div>
    )
  }
  return (
    <div className="sidebar">
      <div className="side-top">
        {item({ kind: 'approvals' }, <>Requests{props.pending ? <span className="badge">{props.pending}</span> : null}</>, 'top')}
      </div>
      <div className="side-scroll">
        {props.hosts.map(h => {
          const st = props.states[h.name]
          const open = props.open[h.name] ?? h.local
          const snap = st?.snap
          return (
            <div key={h.name} className="host">
              <div className={'host-row' + (same({ kind: 'host', host: h.name }, sel) ? ' selected' : '')}>
                <button className="twisty" onClick={() => props.toggle(h.name)}>{open ? '▾' : '▸'}</button>
                <span className="host-name" onClick={() => select({ kind: 'host', host: h.name })}>
                  <Dot state={st?.error ? 'warn' : h.local || h.connected ? 'run' : 'off'} />
                  {h.local ? 'This machine' : h.name}
                  {snap?.requests?.length ? <span className="badge">{snap.requests.length}</span> : null}
                </span>
                {st?.loading && !snap ? <span className="spin" /> : null}
              </div>
              {open ? (
                <div className="host-body">
                  {st?.error && !snap ? <div className="side-error" onClick={() => select({ kind: 'host', host: h.name })}>{st.error}</div> : null}
                  {snap ? (
                    <>
                      <div className="group">
                        <span>Workspaces</span>
                        <button title="New workspace" onClick={() => props.onNewWS(h.name)}>+</button>
                      </div>
                      {(snap.workspaces ?? []).map(w => {
                        const key = `${h.name}/ws/${w.name}`
                        const wopen = props.open[key] ?? true
                        const fts = w.features ?? []
                        return (
                          <div key={w.name}>
                            <div className={'item ws' + (same({ kind: 'ws', host: h.name, name: w.name }, sel) ? ' selected' : '')}>
                              <button className="twisty" onClick={() => props.toggle(key)}>{fts.length ? (wopen ? '▾' : '▸') : ''}</button>
                              <span className="grow" onClick={() => select({ kind: 'ws', host: h.name, name: w.name })}>{w.name}</span>
                              <button className="add" title={`New feature in ${w.name}`} onClick={() => props.onNewFeature(h.name, w.name)}>+</button>
                            </div>
                            {wopen ? fts.map(f => feature(h.name, f)) : null}
                          </div>
                        )
                      })}
                      {!(snap.workspaces ?? []).length ? <div className="side-empty">none yet</div> : null}
                      <div className="group">
                        <span>Contexts</span>
                        <button title="New context" onClick={() => props.onNewCtx(h.name)}>+</button>
                      </div>
                      {(snap.contexts ?? []).map(c => item({ kind: 'ctx', host: h.name, name: c.name }, c.name, 'ctx'))}
                      {!(snap.contexts ?? []).length ? <div className="side-empty">none yet</div> : null}
                    </>
                  ) : null}
                </div>
              ) : null}
            </div>
          )
        })}
      </div>
      <div className="side-bottom">
        <button className="btn plain small" onClick={props.onAddHost}>+ Remote host</button>
      </div>
    </div>
  )
}
