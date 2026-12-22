import { useCallback, useEffect, useState } from 'react'
import { api, age } from '../api'
import type { ContextView, PushResult, RepoStatus, Request, WorkspaceView } from '../types'
import { Btn, Dot, Empty, Field, Modal, confirmAction, useNotices } from '../ui'
import { NewSession } from './SessionPane'
import { RequestRow } from '../Approvals'

export function WorkspacePane(props: {
  host: string
  ws: WorkspaceView
  contexts: ContextView[]
  requests: Request[]
  openSession: (name: string) => void
  onGone: () => void
  refresh: () => void
}) {
  const { host, ws } = props
  const h = api(host)
  const { run, notify } = useNotices()
  const [status, setStatus] = useState<RepoStatus[] | null>(null)
  const [statusErr, setStatusErr] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [diff, setDiff] = useState<string | null>(null)
  const [pushed, setPushed] = useState<PushResult[] | null>(null)
  const [dialog, setDialog] = useState<'' | 'session' | 'repo' | 'push'>('')

  const loadStatus = useCallback(async () => {
    if (ws.state !== 'running') { setStatus(null); setStatusErr(''); return }
    try {
      setStatus(await h.repoStatus(ws.name) ?? [])
      setStatusErr('')
    } catch (e) {
      setStatusErr(String(e))
    }
  }, [host, ws.name, ws.state])
  useEffect(() => { setStatus(null); setPicked([]); setDiff(null); setPushed(null); loadStatus() }, [host, ws.name, ws.state])

  const sessions = ws.sessions ?? []
  const linked = ws.contexts ?? []
  const unlinked = props.contexts.map(c => c.name).filter(n => !linked.includes(n))
  const repos = ws.repos ?? []
  const writable = repos.filter(r => r.mode === 'write').map(r => r.name)
  const after = () => { loadStatus(); props.refresh() }

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>{ws.name}</h2>
          <div className="sub">
            <Dot state={ws.state === 'running' ? 'run' : ws.state === 'missing' ? 'warn' : 'off'} />
            sandbox {ws.sandbox} {ws.state} · {ws.agent} · {age(ws.created)} old
          </div>
          <div className="sub mono">{ws.folder}</div>
        </div>
        <div className="actions">
          <Btn kind="primary" onClick={() => setDialog('session')}>New session</Btn>
          <Btn onClick={() => setDialog('repo')}>Add repo</Btn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete workspace ${ws.name}? Its sandbox, clones and sessions are removed.`, 'Delete')) return
            let ok = await run(() => h.deleteWorkspace(ws.name, false), 'workspace deleted')
            if (!ok && await confirmAction(`${ws.name} has work that is not pushed (see the message). Delete anyway and lose it?`, 'Delete anyway')) {
              ok = await run(() => h.deleteWorkspace(ws.name, true), 'workspace deleted')
            }
            if (ok) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      {props.requests.length ? (
        <section>
          <h3>Waiting for you</h3>
          {props.requests.map(r => <RequestRow key={r.id} host={host} r={r} showWS={false} after={after} />)}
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
            <Btn small onClick={loadStatus} disabled={ws.state !== 'running'}>Refresh</Btn>
            <Btn small onClick={async () => {
              try { setDiff(await h.diff(ws.name)) } catch (e) { notify(String(e), true) }
            }} disabled={ws.state !== 'running'}>Diff</Btn>
            <Btn small disabled={!writable.length} title="Bring each repo's default branch into the sandbox (merge it yourself there)"
              onClick={() => run(async () => {
                const names = await h.sync(ws.name, picked.filter(p => writable.includes(p)))
                notify(`synced ${(names ?? []).join(', ') || 'nothing'}; merge origin/<default branch> in the sandbox`)
              }).then(after)}>Sync</Btn>
            <Btn small kind="primary" disabled={!writable.length} onClick={() => setDialog('push')}>
              Push{picked.length ? ` ${picked.length}` : ''}
            </Btn>
          </div>
        </div>
        {repos.length ? (
          <table>
            <thead><tr><th /><th>NAME</th><th>MODE</th><th>BRANCH</th><th>COMMITS</th><th>UNCOMMITTED</th><th>PUSHED</th><th>SOURCE</th><th /></tr></thead>
            <tbody>
              {repos.map(r => {
                const st = status?.find(s => s.name === r.name)
                const write = r.mode === 'write'
                return (
                  <tr key={r.name}>
                    <td>{write ? <input type="checkbox" checked={picked.includes(r.name)}
                      onChange={e => setPicked(p => e.target.checked ? [...p, r.name] : p.filter(x => x !== r.name))} /> : null}</td>
                    <td>{r.name}{r.pr ? <a className="pr" href={r.pr} target="_blank" rel="noreferrer"> PR</a> : null}</td>
                    <td>{r.mode}</td>
                    <td>{write ? (st?.branch ?? '…') : ''}</td>
                    <td>{write && st ? st.commits : ''}</td>
                    <td className={st && st.uncommitted ? 'warn-text' : ''}>{write && st ? st.uncommitted : ''}</td>
                    <td>{write && st ? (st.pushed ? 'yes' : 'no') : ''}</td>
                    <td className="mono dim">{r.source}</td>
                    <td><button className="link danger" onClick={async () => {
                      if (!await confirmAction(`Remove ${r.name} from ${ws.name}?`, 'Remove')) return
                      const ok = await run(() => h.deleteRepo(ws.name, r.name, false), 'repo removed')
                      if (!ok && write && await confirmAction(`${r.name} has unpushed work. Remove anyway and lose it?`, 'Remove anyway')) {
                        await run(() => h.deleteRepo(ws.name, r.name, true), 'repo removed')
                      }
                      after()
                    }}>remove</button></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        ) : <Empty>No repos yet. Add one, or let the agent request one.</Empty>}
        {statusErr ? <div className="error-text">{statusErr}</div> : null}
        {ws.state !== 'running' ? <div className="dim">Git status needs the sandbox running (start a session).</div> : null}
        {status?.filter(s => s.error).map(s => <div key={s.name} className="error-text">{s.name}: {s.error}</div>)}
        {pushed ? (
          <div className="results">
            {pushed.map(p => (
              <div key={p.repo} className={p.error ? 'error-text' : ''}>
                {p.repo}: {p.error ? p.error : `${p.commit.slice(0, 9)} → ${p.target}`}
                {p.pr ? <> · <a href={p.pr} target="_blank" rel="noreferrer">{p.pr}</a></> : null}
                {p.note ? ` · ${p.note}` : ''}
              </div>
            ))}
          </div>
        ) : null}
      </section>

      <section>
        <h3>Contexts</h3>
        <div className="chips">
          {linked.map(c => (
            <span key={c} className="chip">{c}
              <button title={`Unlink ${c}`} onClick={() => run(() => h.unlink(ws.name, c)).then(after)}>×</button>
            </span>
          ))}
          {unlinked.length ? (
            <select value="" onChange={e => { const c = e.target.value; if (c) run(() => h.link(ws.name, c)).then(after) }}>
              <option value="">+ link context</option>
              {unlinked.map(c => <option key={c} value={c}>{c}</option>)}
            </select>
          ) : null}
          {!linked.length && !unlinked.length ? <span className="dim">No contexts on this host.</span> : null}
        </div>
      </section>

      {ws.ports?.length ? (
        <section>
          <h3>Ports</h3>
          <div>{ws.ports.map(p => <span key={p.sandbox} className="chip">sandbox {p.sandbox} → <a href={`http://localhost:${p.host}`} target="_blank" rel="noreferrer">localhost:{p.host}</a></span>)}</div>
        </section>
      ) : null}

      {diff !== null ? (
        <Modal title={`Diff of ${ws.name}`} wide onClose={() => setDiff(null)}>
          <DiffView text={diff} />
        </Modal>
      ) : null}
      {dialog === 'session' ? (
        <NewSession host={host} ws={ws.name} existing={sessions.map(s => s.name)} onClose={() => setDialog('')}
          onDone={n => { setDialog(''); props.refresh(); props.openSession(n) }} />
      ) : null}
      {dialog === 'repo' ? <AddRepo host={host} ws={ws.name} onClose={() => setDialog('')} onDone={() => { setDialog(''); after() }} /> : null}
      {dialog === 'push' ? (
        <PushDialog host={host} ws={ws.name} repos={picked.length ? picked.filter(p => writable.includes(p)) : writable}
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

function AddRepo(props: { host: string; ws: string; onClose: () => void; onDone: () => void }) {
  const [ref, setRef] = useState('')
  const [as, setAs] = useState('')
  const [ro, setRo] = useState(false)
  const { run } = useNotices()
  return (
    <Modal title={`Add a repo to ${props.ws}`} onClose={props.onClose}>
      <Field label="Repo" hint="A name a linked context offers (api, acme/api), a git URL, or a local path">
        <input autoFocus value={ref} onChange={e => setRef(e.target.value)} placeholder="api" />
      </Field>
      <Field label="Folder name (optional)">
        <input value={as} onChange={e => setAs(e.target.value)} />
      </Field>
      <label className="check"><input type="checkbox" checked={ro} onChange={e => setRo(e.target.checked)} /> Read-only reference (under _ref/, no branch)</label>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!ref.trim()} onClick={async () => {
          if (await run(() => api(props.host).addRepo(props.ws, ref.trim(), as.trim(), ro), 'repo added')) props.onDone()
        }}>Add</Btn>
      </div>
    </Modal>
  )
}

function PushDialog(props: { host: string; ws: string; repos: string[]; onClose: () => void; onDone: (r: PushResult[]) => void }) {
  const [pr, setPr] = useState(false)
  const [upstream, setUpstream] = useState(false)
  const [force, setForce] = useState(false)
  const [forcePush, setForcePush] = useState(false)
  const { notify } = useNotices()
  return (
    <Modal title={`Push ${props.repos.join(', ')}`} onClose={props.onClose}>
      <p className="dim">Commits of branch {props.ws} are pushed from the host; the agent's clone is never trusted with credentials.</p>
      <label className="check"><input type="checkbox" checked={pr} onChange={e => setPr(e.target.checked)} /> Open a pull/merge request</label>
      <label className="check"><input type="checkbox" checked={upstream} onChange={e => setUpstream(e.target.checked)} /> Push straight to the source repo (local repos)</label>
      <label className="check"><input type="checkbox" checked={force} onChange={e => setForce(e.target.checked)} /> Push even with uncommitted changes</label>
      <label className="check"><input type="checkbox" checked={forcePush} onChange={e => setForcePush(e.target.checked)} /> Force-push (history was rewritten)</label>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" onClick={async () => {
          let res: PushResult[] = []
          try {
            const r = await api(props.host).push({ ws: props.ws, repos: props.repos, pr, upstream, force, force_push: forcePush })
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
