import { useState } from 'react'
import { OpenExternal } from '../../wailsjs/go/main/App'
import { api, age, splitArgs } from '../api'
import { Terminal } from '../Terminal'
import type { SessionInfo, WorkspaceView } from '../types'
import { Btn, Empty, Field, Modal, confirmAction, useNotices } from '../ui'

export function SessionPane(props: {
  host: string
  ws: WorkspaceView
  session: SessionInfo | undefined
  name: string
  onGone: () => void
}) {
  const { host, ws, session, name } = props
  const h = api(host)
  const { run } = useNotices()
  const [attempt, setAttempt] = useState(0)
  const [detached, setDetached] = useState(false)
  const [newWin, setNewWin] = useState(false)

  if (!session) {
    return <Empty>Session {name} is gone from {ws.name}.</Empty>
  }
  const running = session.running > 0
  const exited = session.windows - session.running
  const wins = session.wins ?? []
  const reattach = () => { setDetached(false); setAttempt(a => a + 1) }

  return (
    <div className="pane session-pane">
      <div className="pane-head">
        <div>
          <h2>{session.name}</h2>
          <div className="sub">
            {ws.name} · {running ? `${session.running}/${session.windows} running` : 'closed'}
            {session.attached ? ' · attached elsewhere too' : ''}
            {session.created && age(session.created) ? ` · ${age(session.created)} old` : ''}
          </div>
        </div>
        <div className="actions">
          {exited > 0 ? (
            <Btn kind="primary" title="Restart exited windows; claude picks up its conversation"
              onClick={() => run(() => h.resume(ws.name, session.name), 'resumed').then(ok => ok && reattach())}>
              {running ? `Resume ${exited} exited` : 'Resume'}
            </Btn>
          ) : null}
          <Btn onClick={() => setNewWin(true)}>New window</Btn>
          <Btn disabled={!running} title="Attach in the system terminal app"
            onClick={() => run(() => OpenExternal({ host, ws: ws.name, session: session.name, window: '' }))}>
            Open in Terminal
          </Btn>
          <Btn kind="danger" onClick={async () => {
            if (!confirmAction(`Delete session ${session.name}? Its windows are stopped.`)) return
            if (await run(() => h.deleteSession(ws.name, session.name), 'session deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      {wins.length > 0 ? (
        <div className="tabs">
          {wins.map(w => (
            <button key={w.index}
              className={'tab' + (w.active ? ' active' : '') + (w.running ? '' : ' exited')}
              title={(w.argv ?? []).join(' ') + (w.running ? '' : ' (exited)')}
              disabled={!w.running || !running}
              onClick={() => run(() => h.selectWindow(ws.name, session.name, String(w.index)))}>
              <span className="tab-num">{w.index}</span>{w.name}{w.running ? '' : ' ✕'}
            </button>
          ))}
        </div>
      ) : null}

      {running && !detached ? (
        <Terminal key={`${host}/${ws.name}/${session.name}/${attempt}`} host={host} ws={ws.name}
          session={session.name} attempt={attempt} onExit={() => setDetached(true)} />
      ) : running ? (
        <Empty>
          Detached. <Btn kind="primary" onClick={reattach}>Attach</Btn>
        </Empty>
      ) : (
        <Empty>
          This session is closed: its programs exited. Resume restarts them
          (claude continues its conversation), or delete the session.
        </Empty>
      )}
      {newWin ? <NewWindow host={host} ws={ws.name} session={session.name}
        onClose={() => setNewWin(false)} onDone={() => { setNewWin(false); reattach() }} /> : null}
    </div>
  )
}

export function NewWindow(props: { host: string; ws: string; session: string; onClose: () => void; onDone: () => void }) {
  const [cmd, setCmd] = useState('claude')
  const { run } = useNotices()
  return (
    <Modal title={`New window in ${props.session}`} onClose={props.onClose}>
      <Field label="Command" hint="Runs in the sandbox, e.g. claude, codex, bash, claude --model opus">
        <input autoFocus value={cmd} onChange={e => setCmd(e.target.value)} />
      </Field>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!splitArgs(cmd).length} onClick={async () => {
          if (await run(() => api(props.host).run(props.ws, props.session, splitArgs(cmd)))) props.onDone()
        }}>Start</Btn>
      </div>
    </Modal>
  )
}

export function NewSession(props: { host: string; ws: string; existing: string[]; onClose: () => void; onDone: (name: string) => void }) {
  let n = 'main'
  for (let i = 2; props.existing.includes(n); i++) n = `main-${i}`
  const [name, setName] = useState(n)
  const [cmd, setCmd] = useState('claude')
  const { run } = useNotices()
  return (
    <Modal title={`New session in ${props.ws}`} onClose={props.onClose}>
      <Field label="Session name">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} />
      </Field>
      <Field label="Command" hint="claude starts with your claude token if one is set; codex, bash or anything in the sandbox works">
        <input value={cmd} onChange={e => setCmd(e.target.value)} />
      </Field>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!name || !splitArgs(cmd).length} onClick={async () => {
          if (await run(() => api(props.host).run(props.ws, name, splitArgs(cmd)))) props.onDone(name)
        }}>Start</Btn>
      </div>
    </Modal>
  )
}
