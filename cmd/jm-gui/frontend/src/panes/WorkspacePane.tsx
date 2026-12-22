import { useState } from 'react'
import { api, age } from '../api'
import { RepoInput, repoList } from '../RepoInput'
import type { ContextView, WorkspaceView } from '../types'
import { Btn, Dot, Empty, Modal, confirmAction, useNotices } from '../ui'

// WorkspacePane shows a workspace: its repos, features and contexts.
export function WorkspacePane(props: {
  host: string
  ws: WorkspaceView
  contexts: ContextView[]
  newFeature: () => void
  openFeature: (name: string) => void
  onGone: () => void
  refresh: () => void
}) {
  const { host, ws } = props
  const h = api(host)
  const { run } = useNotices()
  const [adding, setAdding] = useState(false)
  const repos = ws.repos ?? []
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
            workspace · {repos.length} {repos.length === 1 ? 'repo' : 'repos'} · {features.length} {features.length === 1 ? 'feature' : 'features'}
            {age(ws.created) ? ` · ${age(ws.created)} old` : ''}
          </div>
        </div>
        <div className="actions">
          <Btn kind="primary" onClick={props.newFeature}>New feature</Btn>
          <Btn onClick={() => setAdding(true)}>Add repos</Btn>
          <Btn kind="danger" disabled={features.length > 0} title={features.length ? 'Delete its features first' : ''} onClick={async () => {
            if (!await confirmAction(`Delete workspace ${ws.name}? Your repos are not touched.`, 'Delete')) return
            if (await run(() => h.deleteWorkspace(ws.name), 'workspace deleted')) props.onGone()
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
                  <td>{(f.repos ?? []).length}{f.missing?.length ? <span className="warn-text"> ({f.missing.length} to sync)</span> : null}</td>
                  <td>{age(f.created)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : <Empty>No features. New feature clones the repos below on a branch of their own.</Empty>}
      </section>

      <section>
        <h3>Repos</h3>
        {repos.length ? (
          <table>
            <thead><tr><th>REPO</th><th>MODE</th><th>FOLDER</th><th /></tr></thead>
            <tbody>
              {repos.map(r => (
                <tr key={r.source}>
                  <td className="mono">{r.source}</td>
                  <td>{r.mode}</td>
                  <td className="mono dim">{r.name}</td>
                  <td><button className="link danger" onClick={async () => {
                    if (!await confirmAction(`Remove ${r.source} from ${ws.name}? Features that cloned it keep their clone.`, 'Remove')) return
                    run(() => h.deleteRepo(ws.name, r.source), 'repo removed')
                  }}>remove</button></td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : <Empty>No repos yet. Add some; each feature clones them.</Empty>}
      </section>

      <section>
        <h3>Contexts</h3>
        <div className="chips">
          {linked.map(c => (
            <span key={c} className="chip">{c}
              <button title={`Unlink ${c}`} onClick={() => run(() => h.unlink(ws.name, c))}>×</button>
            </span>
          ))}
          {unlinked.length ? (
            <select value="" onChange={e => { const c = e.target.value; if (c) run(() => h.link(ws.name, c)) }}>
              <option value="">+ link context</option>
              {unlinked.map(c => <option key={c} value={c}>{c}</option>)}
            </select>
          ) : null}
          {!linked.length && !unlinked.length ? <span className="dim">No contexts on this host.</span> : null}
        </div>
        {rules.length ? <div className="dim">Added without asking: {rules.join('; ')}</div> : null}
      </section>
      {adding ? <AddRepos host={host} ws={ws.name} hasFeatures={features.length > 0} onClose={() => { setAdding(false); props.refresh() }} /> : null}
    </div>
  )
}

function AddRepos(props: { host: string; ws: string; hasFeatures: boolean; onClose: () => void }) {
  const [repos, setRepos] = useState('')
  const [ro, setRo] = useState(false)
  const { run } = useNotices()
  const list = repoList(repos)
  return (
    <Modal title={`Add repos to ${props.ws}`} onClose={props.onClose}>
      <RepoInput host={props.host} label="Repos" value={repos} onChange={setRepos} autoFocus />
      <label className="check"><input type="checkbox" checked={ro} onChange={e => setRo(e.target.checked)} /> Read-only reference (under _ref/, no branch)</label>
      {props.hasFeatures ? <p className="dim">New features clone them. Existing features get them with Sync.</p> : null}
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!list.length} onClick={async () => {
          const ok = await run(async () => {
            for (const r of list) await api(props.host).addRepo(props.ws, r, '', ro)
          }, list.length === 1 ? 'repo added' : `${list.length} repos added`)
          if (ok) props.onClose()
        }}>Add</Btn>
      </div>
    </Modal>
  )
}
