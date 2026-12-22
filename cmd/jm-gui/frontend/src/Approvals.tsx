import { useEffect, useState } from 'react'
import { api, age, errText } from './api'
import type { Request } from './types'
import { Btn, Empty, useNotices } from './ui'

// Files names the files of a packages request, the first few in full.
function Files({ files }: { files: string[] | null }) {
  const all = files ?? []
  if (!all.length) return null
  const names = all.slice(0, 5).map(f => f.split('/').pop())
  return <div className="mono dim" title={all.join('\n')}>{names.join(', ')}{all.length > 5 ? ` and ${all.length - 5} more` : ''}</div>
}

// RequestRow is something an agent asked for, with the possible answers.
export function RequestRow(props: { r: Request; showFeature: boolean; after: () => void }) {
  const { r } = props
  const { run } = useNotices()
  const decide = (mode: 'write' | 'read' | 'deny') =>
    run(() => api.decide(r.slug, r.id, mode),
      mode === 'deny' ? `denied ${r.repo}` : r.kind ? `packages from ${r.repo} allowed` : `added ${r.repo} (${mode})`).then(props.after)
  return (
    <div className="request">
      <div className="request-text">
        <div>{r.kind ? <>Download packages from <b>{r.repo}</b>, asked</> : <><b>{r.repo || r.ref}</b> asked as <b>{r.mode}</b></>}{props.showFeature ? <> by <b>{r.feature}</b></> : null}
          <span className="dim"> · {age(r.created)} ago</span></div>
        <Files files={r.files} />
        {r.reason ? <div className="reason">“{r.reason}”</div> : null}
      </div>
      <div className="actions">
        {r.kind ? <Btn small kind="primary" title={`Any package from ${r.repo}, for this feature`} onClick={() => decide('read')}>Allow for this feature</Btn> : <>
          <Btn small kind="primary" onClick={() => decide('write')}>Write</Btn>
          <Btn small onClick={() => decide('read')}>Read-only</Btn>
        </>}
        <Btn small kind="danger" onClick={() => decide('deny')}>Deny</Btn>
      </div>
    </div>
  )
}

const answer = (r: Request) => r.status === 'approved' ? (r.kind === 'packages' ? 'Allowed' : r.kind === 'download' ? 'Downloaded' : r.mode === 'read' ? 'Read-only' : 'Write') : r.status === 'denied' ? 'Denied' : 'Failed'

// RequestLog is every answered request, the last one first. It loads again
// whenever the app's state does.
function RequestLog(props: { state: unknown }) {
  const [log, setLog] = useState<Request[]>()
  const [error, setError] = useState('')
  useEffect(() => {
    let gone = false
    api.requestLog().then(l => { if (!gone) { setLog(l ?? []); setError('') } }, e => { if (!gone) setError(errText(e)) })
    return () => { gone = true }
  }, [props.state])
  return (
    <section className="request-log">
      <h3>History</h3>
      {error ? <div className="error-text">{error}</div> : null}
      {log?.length ? (
        <table>
          <thead><tr><th>REQUEST</th><th>ANSWER</th><th>FEATURE</th><th>WHEN</th></tr></thead>
          <tbody>
            {log.map(r => (
              <tr key={r.slug + r.id}>
                <td>{r.kind ? 'Packages from ' : null}<span className="mono">{r.repo || r.ref}</span>
                  <Files files={r.files} />
                  {r.reason ? <div className="dim">“{r.reason}”</div> : null}
                  {r.error ? <div className="error-text">{r.error}</div> : null}</td>
                <td className={'nowrap answer-' + r.status}>{answer(r)}{r.auto ? <span className="dim"> · by a rule</span> : null}</td>
                <td>{r.feature}</td>
                <td className="nowrap dim" title={new Date(r.decided).toLocaleString()}>{age(r.decided)} ago</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : log ? <span className="dim">No answered requests yet.</span> : null}
    </section>
  )
}

export function ApprovalsPane(props: { requests: Request[]; after: () => void; mcpNote: string }) {
  return (
    <div className="pane scroll">
      <div className="pane-head"><div><h2>Requests</h2>
        <div className="sub">Repos and packages agents asked for. They wait until you answer here or in jm mcp.</div></div></div>
      {props.mcpNote ? <div className="banner">{props.mcpNote}</div> : null}
      {props.requests.length
        ? props.requests.map(r => <RequestRow key={r.slug + r.id} r={r} showFeature after={props.after} />)
        : <Empty>Nothing waiting.</Empty>}
      <RequestLog state={props.requests} />
    </div>
  )
}
