import { api, age } from './api'
import type { Request } from './types'
import { Btn, Empty, useNotices } from './ui'

// RequestRow is one repo an agent asked for, with the three answers.
export function RequestRow(props: { host: string; r: Request; showWS: boolean; after: () => void }) {
  const { host, r } = props
  const { run } = useNotices()
  const decide = (mode: 'write' | 'read' | 'deny') =>
    run(() => api(host).decide(r.slug, r.id, mode), mode === 'deny' ? `denied ${r.ref}` : `added ${r.ref} (${mode})`).then(props.after)
  return (
    <div className="request">
      <div className="request-text">
        <div><b>{r.ref}</b>{r.repo && r.repo !== r.ref ? <span className="dim"> ({r.repo})</span> : null}
          {' '}asked as <b>{r.mode}</b>{props.showWS ? <> by <b>{r.ws}</b>{host !== 'local' ? <span className="dim"> on {host}</span> : null}</> : null}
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

export function ApprovalsPane(props: { all: { host: string; r: Request }[]; after: () => void; mcpNote: string }) {
  return (
    <div className="pane scroll">
      <div className="pane-head"><div><h2>Requests</h2>
        <div className="sub">Repos agents asked for. They wait until you answer here, in jm mcp, or with an auto-approve rule.</div></div></div>
      {props.mcpNote ? <div className="banner">{props.mcpNote}</div> : null}
      {props.all.length
        ? props.all.map(({ host, r }) => <RequestRow key={host + r.slug + r.id} host={host} r={r} showWS after={props.after} />)
        : <Empty>Nothing waiting.</Empty>}
    </div>
  )
}
