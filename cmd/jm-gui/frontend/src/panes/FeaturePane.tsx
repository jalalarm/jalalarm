import { useCallback, useEffect, useState } from 'react'
import { api, age, errText } from '../api'
import type { FeatureView, PushResult, RepoStatus, RepoView, Request } from '../types'
import { Btn, CreateBtn, Dot, Empty, Field, FormPage, confirmAction, useNotices } from '../ui'
import { RequestRow } from '../Approvals'
import { SandboxBtn } from '../SandboxBtn'

export function FeaturePane(props: {
  feature: FeatureView
  requests: Request[]
  openSession: (name: string) => void
  newSession: () => void
  addRepos: () => void
  push: (repos: string[]) => void
  diff: () => void
  onGone: () => void
  refresh: () => void
}) {
  const { feature: ft } = props
  const { run, notify } = useNotices()
  const [status, setStatus] = useState<RepoStatus[] | null>(null)
  const [statusErr, setStatusErr] = useState('')
  const [picked, setPicked] = useState<string[]>([])

  const loadStatus = useCallback(async () => {
    if (ft.state !== 'running') { setStatus(null); setStatusErr(''); return }
    try {
      setStatus(await api.repoStatus(ft.name) ?? [])
      setStatusErr('')
    } catch (e) {
      setStatusErr(String(e))
    }
  }, [ft.name, ft.state])
  useEffect(() => { setStatus(null); setPicked([]); loadStatus() }, [ft.name, ft.state])

  const sessions = ft.sessions ?? []
  const repos = ft.repos ?? []
  const requested = repos.filter(r => r.pr)
  const writable = repos.filter(r => r.mode === 'write').map(r => r.name)
  const after = () => { loadStatus(); props.refresh() }

  // Why a button below the repos can't be used now; empty when it can.
  const chosen = picked.filter(p => writable.includes(p))
  const noRepos = !repos.length ? 'No repos yet' : !writable.length ? 'All repos are read-only' : ''
  const needsRunning = noRepos || (ft.state !== 'running' ? ft.state === 'missing' ? 'The sandbox is gone' : 'The sandbox is stopped; start it first' : '')
  const noFetch = noRepos || (ft.state === 'missing' ? 'The sandbox is gone' : '')
  // A repo without a status yet may have commits.
  const pushable = (chosen.length ? chosen : writable).some(n => {
    const st = status?.find(s => s.name === n)
    return !st || canPush(st)
  })
  const noPush = noRepos || (pushable ? '' : 'No commits to push; Refresh looks again')

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>{ft.name}</h2>
          <div className="sub mono" title={`Sandbox ${ft.sandbox} ${ft.state} · ${ft.agent} · ${age(ft.created)} old`}>
            <Dot state={ft.state === 'running' ? 'run' : ft.state === 'missing' ? 'warn' : 'off'} />{ft.folder}
          </div>
        </div>
        <div className="actions">
          <SandboxBtn feature={ft.name} state={ft.state} sessions={ft.sessions}>sandbox</SandboxBtn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete feature ${ft.name}? Its sandbox, clones and sessions are removed.`, 'Delete')) return
            let ok = await run(() => api.deleteFeature(ft.name, false), 'feature deleted')
            if (!ok && await confirmAction(`${ft.name} has work that is not pushed (see the message). Delete anyway and lose it?`, 'Delete anyway')) {
              ok = await run(() => api.deleteFeature(ft.name, true), 'feature deleted')
            }
            if (ok) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      {props.requests.length ? (
        <section>
          <h3>Waiting for you</h3>
          {props.requests.map(r => <RequestRow key={r.id} r={r} showFeature={false} after={after} />)}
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
        ) : <Empty>No sessions yet.</Empty>}
        <CreateBtn onClick={props.newSession}>New session</CreateBtn>
      </section>

      <section>
        <h3>Repos</h3>
        {repos.length ? (
          <table>
            <thead><tr><th>REPO</th><th>MODE</th><th>BRANCH</th><th>COMMITS</th><th>UNCOMMITTED</th><th>PUSHED</th><th>FOLDER</th><th /></tr></thead>
            <tbody>
              {repos.map(r => {
                const st = status?.find(s => s.name === r.name)
                const write = r.mode === 'write'
                return (
                  <tr key={r.name}>
                    <td className="mono"><div className="check-name">
                      <input type="checkbox" aria-label={`Select ${r.source}`} checked={picked.includes(r.name)}
                        disabled={!write} title={write ? undefined : 'Read-only: not fetched or pushed'}
                        onChange={e => setPicked(p => e.target.checked ? [...p, r.name] : p.filter(x => x !== r.name))} />
                      <span>{r.source}</span>
                    </div></td>
                    <td>{r.mode}</td>
                    <td>{write ? (st?.branch ?? (ft.state === 'running' ? '…' : '')) : ''}</td>
                    <td>{write && st ? st.commits : ''}</td>
                    <td className={st && st.uncommitted ? 'warn-text' : ''}>{write && st ? st.uncommitted : ''}</td>
                    <td>{write && st ? (st.pushed ? 'yes' : 'no') : ''}</td>
                    <td className="mono dim">{r.mode === 'read' ? '_ref/' : ''}{r.name}</td>
                    <td><button className="link danger" onClick={async () => {
                      if (!await confirmAction(`Remove the clone of ${r.source} from ${ft.name}? The source repo is not touched.`, 'Remove')) return
                      const ok = await run(() => api.deleteClone(ft.name, r.name, false), 'repo removed')
                      if (!ok && write && await confirmAction(`${r.source} has unpushed work. Remove anyway and lose it?`, 'Remove anyway')) {
                        await run(() => api.deleteClone(ft.name, r.name, true), 'repo removed')
                      }
                      after()
                    }}>remove</button></td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        ) : <Empty>No repos yet. Add some, or let the agent request them.</Empty>}
        <div className="create actions">
          <Btn kind="primary" onClick={props.addRepos}>Add repos</Btn>
          <Btn onClick={loadStatus} disabled={!!needsRunning} title={needsRunning || 'Read the git status again'}>Refresh</Btn>
          <Btn onClick={props.diff} disabled={!!needsRunning} title={needsRunning || 'All changes, committed or not'}>Diff</Btn>
          <Btn disabled={!!noFetch} title={noFetch || "Bring each repo's latest branches into the sandbox (merge them yourself there)"}
            onClick={() => run(async () => {
              const fetched = await api.fetch(ft.name, chosen)
              if (fetched?.length) notify(`fetched ${fetched.join(', ')}; merge origin/<default branch> in the sandbox`)
            }).then(after)}>Fetch</Btn>
          <Btn disabled={!!noPush} title={noPush || 'Push the commits from this computer'} onClick={() => props.push(chosen)}>
            Push{chosen.length ? ` ${chosen.length}` : ''}
          </Btn>
        </div>
        {statusErr ? <div className="error-text">{statusErr}</div> : null}
        {writable.length > 0 && ft.state !== 'running' ? <div className="dim">{ft.state === 'missing' ? 'The sandbox is gone, so there is no git status.' : 'The sandbox is stopped. Start it to see the git status.'}</div> : null}
        {status?.filter(s => s.error).map(s => <div key={s.name} className="error-text">{s.source}: {s.error}</div>)}
      </section>

      {requested.length ? (
        <section>
          <h3>Merge requests</h3>
          <table className="requests">
            <thead><tr><th>REPO</th><th>LINK</th></tr></thead>
            <tbody>
              {requested.map(r => (
                <tr key={r.name}>
                  <td className="mono">{r.source}</td>
                  <td><a href={r.pr} target="_blank" rel="noreferrer">{r.pr}</a></td>
                </tr>
              ))}
            </tbody>
          </table>
        </section>
      ) : null}

      {ft.ports?.length ? (
        <section>
          <h3>Ports</h3>
          <div>{ft.ports.map(p => <span key={p.sandbox} className="chip">sandbox {p.sandbox} → <a href={`http://localhost:${p.host}`} target="_blank" rel="noreferrer">localhost:{p.host}</a></span>)}</div>
        </section>
      ) : null}
    </div>
  )
}

export function DiffPane(props: { feature: string }) {
  const [text, setText] = useState<string | null>(null)
  const [error, setError] = useState('')
  const load = useCallback(async () => {
    try { setText(await api.diff(props.feature)); setError('') } catch (e) { setError(errText(e)) }
  }, [props.feature])
  useEffect(() => { load() }, [load])
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>Diff</h2><div className="sub">All changes of {props.feature}, committed or not</div></div>
        <div className="actions"><Btn onClick={load}>Refresh</Btn></div>
      </div>
      {error ? <div className="banner error">{error}</div> : text === null ? <Empty>Loading…</Empty> : <DiffView text={text} />}
    </div>
  )
}

function DiffView({ text }: { text: string }) {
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

// canPush: it has commits, or it is not known.
const canPush = (s: RepoStatus) => s.mode === 'write' && (s.commits > 0 || !!s.error)

// PushPane asks how to push the repos that have commits, then shows what
// happened to each.
export function PushPane(props: { feature: string; running: boolean; repos: RepoView[]; onCancel: () => void; after: () => void }) {
  const [pr, setPr] = useState(false)
  const [upstream, setUpstream] = useState(false)
  const [forcePush, setForcePush] = useState(false)
  const [pushed, setPushed] = useState<PushResult[] | null>(null)
  // Commits are counted in the sandbox. Without it all repos are offered; jm
  // skips those without commits itself.
  const [ready, setReady] = useState<string[] | null>(null)
  useEffect(() => {
    const all = props.repos.map(r => r.name)
    if (!props.running) { setReady(all); return }
    api.repoStatus(props.feature).then(st => setReady((st ?? []).filter(canPush).map(s => s.name)), () => setReady(all))
  }, [props.feature, props.running])
  const repos = props.repos.filter(r => ready?.includes(r.name))
  const { notify } = useNotices()
  return (
    <FormPage title={ready ? `Push ${repos.length} ${repos.length === 1 ? 'repo' : 'repos'}` : 'Push'}
      intro={`Commits of branch ${props.feature} are pushed from this computer. Uncommitted changes stay in the sandbox, and repos without commits are skipped.`}>
      <div className="results mono">{!ready ? 'Looking for commits…' : repos.length ? repos.map(r => <div key={r.name}>{r.source}</div>) : 'No commits to push.'}</div>
      <label className="check"><input type="checkbox" checked={pr} onChange={e => setPr(e.target.checked)} /> Open a pull/merge request</label>
      <label className="check"><input type="checkbox" checked={upstream} onChange={e => setUpstream(e.target.checked)} /> Push to local repo and then to repo origin</label>
      <label className="check"><input type="checkbox" checked={forcePush} onChange={e => setForcePush(e.target.checked)} /> Force-push (history was rewritten)</label>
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
      <div className="form-actions">
        <Btn kind="primary" disabled={!repos.length} onClick={async () => {
          setPushed(null)
          try {
            const r = await api.push({ feature: props.feature, repos: repos.map(r => r.name), pr, upstream, force_push: forcePush })
            setPushed(Array.isArray(r) ? r : [])
          } catch (e) {
            notify(errText(e), true)
          }
          props.after()
        }}>{pushed ? 'Push again' : 'Push'}</Btn>
        <Btn onClick={props.onCancel}>{pushed ? 'Back to feature' : 'Cancel'}</Btn>
      </div>
    </FormPage>
  )
}
