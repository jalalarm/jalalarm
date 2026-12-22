import { age } from '../api'
import { serverName } from '../Servers'
import type { ContextView, WorkspaceView } from '../types'
import { Btn, Empty } from '../ui'

// WorkspacesPane is the start page: all workspaces.
export function WorkspacesPane(props: { workspaces: WorkspaceView[]; open: (name: string) => void; create: () => void }) {
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>Workspaces</h2><div className="sub">A workspace groups features that share contexts. Each feature is a sandbox with its own clones of repos.</div></div>
        <div className="actions"><Btn kind="primary" onClick={props.create}>New workspace</Btn></div>
      </div>
      {props.workspaces.length ? (
        <table>
          <thead><tr><th>NAME</th><th>FEATURES</th><th>CONTEXTS</th><th>AGE</th></tr></thead>
          <tbody>
            {props.workspaces.map(w => (
              <tr key={w.name} className="click" onClick={() => props.open(w.name)}>
                <td><b>{w.name}</b></td>
                <td>{(w.features ?? []).length}</td>
                <td>{(w.contexts ?? []).join(', ')}</td>
                <td>{age(w.created)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <Empty>No workspaces yet. Create one, then add features to it.</Empty>}
    </div>
  )
}

export function ContextsPane(props: { contexts: ContextView[]; open: (name: string) => void; create: () => void }) {
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>Contexts</h2><div className="sub">Where agents can request more repos from, and docs for them.</div></div>
        <div className="actions"><Btn kind="primary" onClick={props.create}>New context</Btn></div>
      </div>
      {props.contexts.length ? (
        <table>
          <thead><tr><th>NAME</th><th>SERVERS</th><th>WORKSPACES</th></tr></thead>
          <tbody>
            {props.contexts.map(c => (
              <tr key={c.name} className="click" onClick={() => props.open(c.name)}>
                <td><b>{c.name}</b></td>
                <td className="mono">{(c.settings.servers ?? []).map(serverName).join(', ')}</td>
                <td>{(c.workspaces ?? []).join(', ')}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <Empty>No contexts yet. They are optional.</Empty>}
    </div>
  )
}
