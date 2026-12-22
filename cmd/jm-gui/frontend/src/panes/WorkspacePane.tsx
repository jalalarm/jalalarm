import { api, age } from '../api'
import type { WorkspaceView } from '../types'
import { RULES } from '../Rules'
import { Btn, CreateBtn, Dot, Empty, confirmAction, useNotices } from '../ui'

// WorkspacePane shows a workspace: its features and contexts.
export function WorkspacePane(props: {
  ws: WorkspaceView
  edit: () => void
  editRules: () => void
  newFeature: () => void
  openFeature: (name: string) => void
  onGone: () => void
}) {
  const { ws } = props
  const { run } = useNotices()
  const features = ws.features ?? []
  const linked = ws.contexts ?? []

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>{ws.name}</h2>
          <div className="sub">
            workspace · {features.length} {features.length === 1 ? 'feature' : 'features'}
            {age(ws.created) ? ` · ${age(ws.created)} old` : ''}
          </div>
        </div>
        <div className="actions">
          <Btn onClick={props.edit}>Edit</Btn>
          <Btn kind="danger" disabled={features.length > 0} title={features.length ? 'Delete its features first' : ''} onClick={async () => {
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
        <CreateBtn onClick={props.newFeature}>New feature</CreateBtn>
      </section>

      <section>
        <h3>Contexts</h3>
        {linked.length ? <div>{linked.join(', ')}</div> : <span className="dim">None. Edit the workspace to add some.</span>}
      </section>

      <section>
        <h3>Request rules</h3>
        <table className="rules">
          <tbody>
            {RULES.map(r => (
              <tr key={r.key}>
                <td className="nowrap">{r.title}</td>
                <td>{ws.rules[r.key].length ? <span className="mono">{ws.rules[r.key].join(', ')}</span> : <span className="dim">None</span>}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="create"><Btn onClick={props.editRules}>Edit rules</Btn></div>
      </section>
    </div>
  )
}
