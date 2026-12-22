import { api, age } from './api'
import type { Request } from './types'
import { Btn, Empty, useNotices } from './ui'

// RequestRow is one repo an agent asked for, with the three answers.
export function RequestRow(props: { r: Request; showFeature: boolean; after: () => void }) {
  const { r } = props
  const { run } = useNotices()
  const decide = (mode: 'write' | 'read' | 'deny') =>
    run(() => api.decide(r.slug, r.id, mode),
      mode === 'deny' ? `denied ${r.repo}` : `added ${r.repo} (${mode})`).then(props.after)
  return (
    <div className="request">
      <div className="request-text">
        <div><b>{r.repo || r.ref}</b>
          {' '}asked as <b>{r.mode}</b>{props.showFeature ? <> by <b>{r.feature}</b></> : null}
          <span className="dim"> · {age(r.created)} ago</span></div>
        {r.reason ? <div className="reason">“{r.reason}”</div> : null}
      </div>
      <div className="actions">
        <Btn small kind="primary" onClick={() => decide('write')}>Write</Btn>
        <Btn small onClick={() => decide('read')}>Read-only</Btn>
        <Btn small kind="danger" onClick={() => decide('deny')}>Deny</Btn>
      </div>
    </div>
  )
}

export function ApprovalsPane(props: { requests: Request[]; after: () => void; mcpNote: string }) {
  return (
    <div className="pane scroll">
      <div className="pane-head"><div><h2>Requests</h2>
        <div className="sub">Repos agents asked for. They wait until you answer here or in jm mcp.</div></div></div>
      {props.mcpNote ? <div className="banner">{props.mcpNote}</div> : null}
      {props.requests.length
        ? props.requests.map(r => <RequestRow key={r.slug + r.id} r={r} showFeature after={props.after} />)
        : <Empty>Nothing waiting.</Empty>}
    </div>
  )
}
