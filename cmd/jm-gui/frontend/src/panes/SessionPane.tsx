import { useState } from 'react'
import { OpenExternal } from '../../wailsjs/go/main/App'
import { api, age, splitArgs } from '../api'
import { Terminal } from '../Terminal'
import type { FeatureView, SessionInfo, WindowInfo } from '../types'
import { Btn, Empty, Field, Modal, confirmAction, useNotices } from '../ui'

export function SessionPane(props: {
  host: string
  feature: FeatureView
  session: SessionInfo | undefined
  name: string
  onGone: () => void
}) {
  const { host, feature: ft, session, name } = props
  const h = api(host)
  const { run } = useNotices()
  const [attempt, setAttempt] = useState(0)
  const [detached, setDetached] = useState(false)
  const [newWin, setNewWin] = useState(false)

  if (!session) {
    return <Empty>Session {name} is gone from {ft.name}.</Empty>
  }
  const running = session.running > 0
  const exited = session.windows - session.running
  const wins = session.wins ?? []
  const reattach = () => { setDetached(false); setAttempt(a => a + 1) }

  const closeWindow = async (w: WindowInfo) => {
    const last = wins.length === 1
    if (!await confirmAction((w.running ? `Close ${w.name}? Its program is stopped.` : `Close ${w.name}? Resume will no longer restart it.`) +
      (last ? ` It is the last window, so session ${session.name} is removed too.` : ''), 'Close')) return
    if (await run(() => h.closeWindow(ft.name, session.name, w.name, w.index)) && last) props.onGone()
  }

  return (
    <div className="pane session-pane">
      <div className="pane-head">
        <div>
          <h2>{session.name}</h2>
          <div className="sub">
            {ft.name} · {running ? `${session.running}/${session.windows} running` : 'closed'}
            {session.attached ? ' · attached elsewhere too' : ''}
            {session.created && age(session.created) ? ` · ${age(session.created)} old` : ''}
          </div>
        </div>
        <div className="actions">
          {exited > 0 ? (
            <Btn kind="primary" title="Restart exited windows; claude picks up its conversation"
              onClick={() => run(() => h.resume(ft.name, session.name), 'resumed').then(ok => ok && reattach())}>
              {running ? `Resume ${exited} exited` : 'Resume'}
            </Btn>
          ) : null}
          <Btn onClick={() => setNewWin(true)}>New window</Btn>
          <Btn disabled={!running} title="Attach in the system terminal app"
            onClick={() => run(() => OpenExternal({ host, feature: ft.name, session: session.name, window: '' }))}>
            Open in Terminal
          </Btn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete session ${session.name}? Its windows are stopped.`, 'Delete')) return
            if (await run(() => h.deleteSession(ft.name, session.name), 'session deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      {wins.length > 0 ? (
        <div className="tabs">
          {wins.map(w => (
            <div key={`${w.index}/${w.name}`} className={'tab' + (w.active ? ' active' : '') + (w.running ? '' : ' exited')}>
              <button className="tab-name"
                title={(w.argv ?? []).join(' ') + (w.running ? '' : ' (exited)')}
                disabled={!w.running || !running}
                onClick={() => run(() => h.selectWindow(ft.name, session.name, String(w.index)))}>
                {w.running ? <span className="tab-num">{w.index}</span> : null}{w.name}
              </button>
              <button className="tab-x" title={`Close ${w.name}`} onClick={() => closeWindow(w)}>×</button>
            </div>
          ))}
        </div>
      ) : null}

      {running && !detached ? (
        <Terminal key={`${host}/${ft.name}/${session.name}/${attempt}`} host={host} feature={ft.name}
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
      {newWin ? <NewWindow host={host} feature={ft.name} session={session.name}
        onClose={() => setNewWin(false)} onDone={() => { setNewWin(false); reattach() }} /> : null}
    </div>
  )
}

export function NewWindow(props: { host: string; feature: string; session: string; onClose: () => void; onDone: () => void }) {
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
          if (await run(() => api(props.host).run(props.feature, props.session, splitArgs(cmd)))) props.onDone()
        }}>Start</Btn>
      </div>
    </Modal>
  )
}

export function NewSession(props: { host: string; feature: string; existing: string[]; onClose: () => void; onDone: (name: string) => void }) {
  let n = 'main'
  for (let i = 2; props.existing.includes(n); i++) n = `main-${i}`
  const [name, setName] = useState(n)
  const [cmd, setCmd] = useState('claude')
  const { run } = useNotices()
  return (
    <Modal title={`New session in ${props.feature}`} onClose={props.onClose}>
      <Field label="Session name">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} />
      </Field>
      <Field label="Command" hint="claude starts with your claude token if one is set; codex, bash or anything in the sandbox works">
        <input value={cmd} onChange={e => setCmd(e.target.value)} />
      </Field>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!name || !splitArgs(cmd).length} onClick={async () => {
          if (await run(() => api(props.host).run(props.feature, name, splitArgs(cmd)))) props.onDone(name)
        }}>Start</Btn>
      </div>
    </Modal>
  )
}
