import { api, age } from '../api'
import type { ContextView, WorkspaceView } from '../types'
import { Btn, Dot, Empty, confirmAction, useNotices } from '../ui'

// WorkspacePane shows a workspace: its features and contexts.
export function WorkspacePane(props: {
  ws: WorkspaceView
  contexts: ContextView[]
  newFeature: () => void
  openFeature: (name: string) => void
  onGone: () => void
}) {
  const { ws } = props
  const { run } = useNotices()
  const features = ws.features ?? []
  const linked = ws.contexts ?? []
  const unlinked = props.contexts.map(c => c.name).filter(n => !linked.includes(n))
  const rules = (ws.auto_approve ?? []).map(r => `${r.mode || 'write'}: ${(r.repos ?? []).join(', ')}`)

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>{ws.name}</h2>
          <div className="sub">
            workspace · {features.length} {features.length === 1 ? 'feature' : 'features'}
            {age(ws.created) ? ` · ${age(ws.created)} old` : ''}
          </div>
          {features.length ? <div className="sub">To delete this workspace, delete its features first.</div> : null}
        </div>
        <div className="actions">
          <Btn kind="primary" onClick={props.newFeature}>New feature</Btn>
          <Btn kind="danger" disabled={features.length > 0} onClick={async () => {
            if (!await confirmAction(`Delete workspace ${ws.name}?`, 'Delete')) return
            if (await run(() => api.deleteWorkspace(ws.name), 'workspace deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      <section>
        <h3>Features</h3>
        {features.length ? (
          <table>
            <thead><tr><th>NAME</th><th>SANDBOX</th><th>SESSIONS</th><th>REPOS</th><th>AGE</th></tr></thead>
            <tbody>
              {features.map(f => (
                <tr key={f.name} className="click" onClick={() => props.openFeature(f.name)}>
                  <td><Dot state={f.state === 'running' ? 'run' : f.state === 'missing' ? 'warn' : 'off'} />{f.name}
                    {f.pending ? <span className="badge">{f.pending}</span> : null}</td>
                  <td>{f.state}</td>
                  <td>{(f.sessions ?? []).map(s => s.name).join(', ')}</td>
                  <td>{(f.repos ?? []).length}</td>
                  <td>{age(f.created)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : <Empty>No features yet. A feature is a sandbox with its own clones of the repos you pick.</Empty>}
      </section>

      <section>
        <h3>Contexts</h3>
        <div className="chips">
          {linked.map(c => (
            <span key={c} className="chip">{c}
              <button title={`Unlink ${c}`} onClick={() => run(() => api.unlink(ws.name, c))}>×</button>
            </span>
          ))}
          {unlinked.length ? (
            <select value="" onChange={e => { const c = e.target.value; if (c) run(() => api.link(ws.name, c)) }}>
              <option value="">+ link context</option>
              {unlinked.map(c => <option key={c} value={c}>{c}</option>)}
            </select>
          ) : null}
          {!linked.length && !unlinked.length ? <span className="dim">No contexts yet.</span> : null}
        </div>
        {rules.length ? <div className="dim">Added without asking: {rules.join('; ')}</div> : null}
      </section>
    </div>
  )
}
