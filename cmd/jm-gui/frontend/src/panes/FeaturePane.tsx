import { useCallback, useEffect, useState } from 'react'
import { api, age } from '../api'
import type { FeatureView, PushResult, RepoStatus, RepoView, Request } from '../types'
import { Btn, Dot, Empty, Field, Modal, confirmAction, useNotices } from '../ui'
import { NewSession } from './SessionPane'
import { RequestRow } from '../Approvals'

export function FeaturePane(props: {
  host: string
  feature: FeatureView
  requests: Request[]
  openSession: (name: string) => void
  openWorkspace: () => void
  onGone: () => void
  refresh: () => void
}) {
  const { host, feature: ft } = props
  const h = api(host)
  const { run, notify } = useNotices()
  const [status, setStatus] = useState<RepoStatus[] | null>(null)
  const [statusErr, setStatusErr] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [diff, setDiff] = useState<string | null>(null)
  const [pushed, setPushed] = useState<PushResult[] | null>(null)
  const [dialog, setDialog] = useState<'' | 'session' | 'push'>('')

  const loadStatus = useCallback(async () => {
    if (ft.state !== 'running') { setStatus(null); setStatusErr(''); return }
    try {
      setStatus(await h.repoStatus(ft.name) ?? [])
      setStatusErr('')
    } catch (e) {
      setStatusErr(String(e))
    }
  }, [host, ft.name, ft.state])
  useEffect(() => { setStatus(null); setPicked([]); setDiff(null); setPushed(null); loadStatus() }, [host, ft.name, ft.state])

  const sessions = ft.sessions ?? []
  const repos = ft.repos ?? []
  const missing = ft.missing ?? []
  const writable = repos.filter(r => r.mode === 'write').map(r => r.name)
  const after = () => { loadStatus(); props.refresh() }

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>{ft.name}</h2>
          <div className="sub">
            <Dot state={ft.state === 'running' ? 'run' : ft.state === 'missing' ? 'warn' : 'off'} />
            <button className="link" onClick={props.openWorkspace}>{ft.workspace}</button> ·
            sandbox {ft.sandbox} {ft.state} · {ft.agent} · {age(ft.created)} old
          </div>
          <div className="sub mono">{ft.folder}</div>
        </div>
        <div className="actions">
          <Btn kind="primary" onClick={() => setDialog('session')}>New session</Btn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete feature ${ft.name}? Its sandbox, clones and sessions are removed.`, 'Delete')) return
            let ok = await run(() => h.deleteFeature(ft.name, false), 'feature deleted')
            if (!ok && await confirmAction(`${ft.name} has work that is not pushed (see the message). Delete anyway and lose it?`, 'Delete anyway')) {
              ok = await run(() => h.deleteFeature(ft.name, true), 'feature deleted')
            }
            if (ok) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      {props.requests.length ? (
        <section>
          <h3>Waiting for you</h3>
          {props.requests.map(r => <RequestRow key={r.id} host={host} r={r} showFeature={false} after={after} />)}
        </section>
      ) : null}

      <section>
        <h3>Sessions</h3>
        {sessions.length ? (
          <table>
            <thead><tr><th>NAME</th><th>WINDOWS</th><th>STATUS</th><th>AGE</th></tr></thead>
            <tbody>
              {sessions.map(s => (
                <tr key={s.name} className="click" onClick={() => props.openSession(s.name)}>
                  <td><Dot state={s.running === 0 ? 'off' : s.running < s.windows ? 'part' : 'run'} />{s.name}</td>
                  <td>{(s.wins ?? []).map(w => w.name).join(', ')}</td>
                  <td>{s.running > 0 ? `${s.running}/${s.windows} running` : 'closed'}{s.attached ? ', attached' : ''}</td>
                  <td>{age(s.created)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : <Empty>No sessions. Start one with New session.</Empty>}
      </section>

      <section>
        <div className="section-head">
          <h3>Repos</h3>
          <div className="actions">
            <Btn small onClick={loadStatus} disabled={ft.state !== 'running'}>Refresh</Btn>
            <Btn small onClick={async () => {
              try { setDiff(await h.diff(ft.name)) } catch (e) { notify(String(e), true) }
            }} disabled={ft.state !== 'running'}>Diff</Btn>
            <Btn small disabled={!writable.length && !missing.length} title="Clone new workspace repos, and bring each repo's latest branches into the sandbox (merge them yourself there)"
              onClick={() => run(async () => {
                const res = await h.sync(ft.name, picked.filter(p => writable.includes(p)))
                if (res.cloned?.length) notify(`cloned ${res.cloned.join(', ')}`)
                if (res.synced?.length) notify(`synced ${res.synced.join(', ')}; merge origin/<default branch> in the sandbox`)
              }).then(after)}>Sync</Btn>
            <Btn small kind="primary" disabled={!writable.length} onClick={() => setDialog('push')}>
              Push{picked.length ? ` ${picked.length}` : ''}
            </Btn>
          </div>
        </div>
        {repos.length ? (
          <table>
            <thead><tr><th /><th>REPO</th><th>MODE</th><th>BRANCH</th><th>COMMITS</th><th>UNCOMMITTED</th><th>PUSHED</th><th>FOLDER</th><th /></tr></thead>
            <tbody>
              {repos.map(r => {
                const st = status?.find(s => s.name === r.name)
                const write = r.mode === 'write'
                return (
                  <tr key={r.name}>
                    <td>{write ? <input type="checkbox" checked={picked.includes(r.name)}
                      onChange={e => setPicked(p => e.target.checked ? [...p, r.name] : p.filter(x => x !== r.name))} /> : null}</td>
                    <td className="mono">{r.source}{r.pr ? <a className="pr" href={r.pr} target="_blank" rel="noreferrer"> PR</a> : null}</td>
                    <td>{r.mode}</td>
                    <td>{write ? (st?.branch ?? '…') : ''}</td>
                    <td>{write && st ? st.commits : ''}</td>
                    <td className={st && st.uncommitted ? 'warn-text' : ''}>{write && st ? st.uncommitted : ''}</td>
                    <td>{write && st ? (st.pushed ? 'yes' : 'no') : ''}</td>
                    <td className="mono dim">{r.mode === 'read' ? '_ref/' : ''}{r.name}</td>
                    <td><button className="link danger" onClick={async () => {
                      if (!await confirmAction(`Remove the clone of ${r.source} from ${ft.name}? It stays in the workspace.`, 'Remove')) return
                      const ok = await run(() => h.deleteClone(ft.name, r.name, false), 'repo removed')
                      if (!ok && write && await confirmAction(`${r.source} has unpushed work. Remove anyway and lose it?`, 'Remove anyway')) {
                        await run(() => h.deleteClone(ft.name, r.name, true), 'repo removed')
                      }
                      after()
                    }}>remove</button></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        ) : <Empty>No repos yet. Add one to the workspace and sync, or let the agent request one.</Empty>}
        {missing.length ? (
          <div className="dim">Added to the workspace since, not cloned here (Sync clones them): {missing.map(m => <span key={m} className="mono"> {m}</span>)}</div>
        ) : null}
        {statusErr ? <div className="error-text">{statusErr}</div> : null}
        {ft.state !== 'running' ? <div className="dim">Git status needs the sandbox running (start a session).</div> : null}
        {status?.filter(s => s.error).map(s => <div key={s.name} className="error-text">{s.source}: {s.error}</div>)}
        {pushed ? (
          <div className="results">
            {pushed.map(p => (
              <div key={p.repo} className={p.error ? 'error-text' : ''}>
                {p.source}: {p.error ? p.error : `${p.commit.slice(0, 9)} → ${p.target}`}
                {p.pr ? <> · <a href={p.pr} target="_blank" rel="noreferrer">{p.pr}</a></> : null}
                {p.note ? ` · ${p.note}` : ''}
              </div>
            ))}
          </div>
        ) : null}
      </section>

      {ft.ports?.length ? (
        <section>
          <h3>Ports</h3>
          <div>{ft.ports.map(p => <span key={p.sandbox} className="chip">sandbox {p.sandbox} → <a href={`http://localhost:${p.host}`} target="_blank" rel="noreferrer">localhost:{p.host}</a></span>)}</div>
        </section>
      ) : null}

      {diff !== null ? (
        <Modal title={`Diff of ${ft.name}`} wide onClose={() => setDiff(null)}>
          <DiffView text={diff} />
        </Modal>
      ) : null}
      {dialog === 'session' ? (
        <NewSession host={host} feature={ft.name} existing={sessions.map(s => s.name)} onClose={() => setDialog('')}
          onDone={n => { setDialog(''); props.refresh(); props.openSession(n) }} />
      ) : null}
      {dialog === 'push' ? (
        <PushDialog host={host} feature={ft.name} repos={repos.filter(r => writable.includes(r.name) && (!picked.length || picked.includes(r.name)))}
          onClose={() => setDialog('')} onDone={r => { setDialog(''); setPushed(r); after() }} />
      ) : null}
    </div>
  )
}

export function DiffView({ text }: { text: string }) {
  if (!text.trim()) return <Empty>No changes.</Empty>
  return (
    <pre className="diff">
      {text.split('\n').map((l, i) => {
        const c = l.startsWith('+++') || l.startsWith('---') || l.startsWith('diff ') || l.startsWith('index ')
          ? 'meta' : l.startsWith('@@') ? 'hunk' : l.startsWith('+') ? 'add' : l.startsWith('-') ? 'del' : ''
        return <div key={i} className={c}>{l || ' '}</div>
      })}
    </pre>
  )
}

function PushDialog(props: { host: string; feature: string; repos: RepoView[]; onClose: () => void; onDone: (r: PushResult[]) => void }) {
  const [pr, setPr] = useState(false)
  const [upstream, setUpstream] = useState(false)
  const [force, setForce] = useState(false)
  const [forcePush, setForcePush] = useState(false)
  const { notify } = useNotices()
  return (
    <Modal title={`Push ${props.repos.length} ${props.repos.length === 1 ? 'repo' : 'repos'}`} onClose={props.onClose}>
      <div className="mono">{props.repos.map(r => <div key={r.name}>{r.source}</div>)}</div>
      <p className="dim">Commits of branch {props.feature} are pushed from the host; the agent's clone is never trusted with credentials.</p>
      <label className="check"><input type="checkbox" checked={pr} onChange={e => setPr(e.target.checked)} /> Open a pull/merge request</label>
      <label className="check"><input type="checkbox" checked={upstream} onChange={e => setUpstream(e.target.checked)} /> Push straight to the source repo (local repos)</label>
      <label className="check"><input type="checkbox" checked={force} onChange={e => setForce(e.target.checked)} /> Push even with uncommitted changes</label>
      <label className="check"><input type="checkbox" checked={forcePush} onChange={e => setForcePush(e.target.checked)} /> Force-push (history was rewritten)</label>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" onClick={async () => {
          let res: PushResult[] = []
          try {
            const r = await api(props.host).push({ feature: props.feature, repos: props.repos.map(r => r.name), pr, upstream, force, force_push: forcePush })
            res = Array.isArray(r) ? r : []
          } catch (e) {
            notify(String(e), true)
          }
          props.onDone(res)
        }}>Push</Btn>
      </div>
    </Modal>
  )
}
