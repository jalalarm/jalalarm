import { useEffect, useState } from 'react'
import { OpenExternal, OpenTerminal } from '../../wailsjs/go/main/App'
import { CommandField, firstCommand } from '../Agents'
import { api, age, splitArgs } from '../api'
import { COPY_HINT, Terminal } from '../Terminal'
import { savedTerminal } from '../terminalApp'
import type { Agent, FeatureView, SessionInfo, WindowInfo } from '../types'
import { Btn, Empty, Field, FormPage, confirmAction, useNotices } from '../ui'

const TAB_WAIT_MS = 5000 // longer than one reload of the state

export function SessionPane(props: {
  feature: FeatureView
  session: SessionInfo | undefined
  name: string
  newWindow: () => void
  onGone: () => void
}) {
  const { feature: ft, session, name } = props
  const { run } = useNotices()
  const [attempt, setAttempt] = useState(0)
  const [detached, setDetached] = useState(false)

  // A clicked tab is shown as active at once. That ends when the state says
  // so too, when switching failed, or after a while: the window may have been
  // switched again in the terminal meanwhile.
  const here = `${ft.name}/${name}`
  const [clicked, setClicked] = useState<{ at: string; index: number } | null>(null)
  const active = session?.wins?.find(w => w.active)?.index
  const shown = clicked?.at === here ? clicked.index : active
  useEffect(() => {
    if (!clicked) return
    if (clicked.at !== here || clicked.index === active) { setClicked(null); return }
    const t = setTimeout(() => setClicked(null), TAB_WAIT_MS)
    return () => clearTimeout(t)
  }, [clicked, here, active])
  const selectTab = async (w: WindowInfo) => {
    const mine = { at: here, index: w.index }
    setClicked(mine)
    if (!await run(() => api.selectWindow(ft.name, name, String(w.index)))) setClicked(c => c === mine ? null : c)
  }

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
    if (await run(() => api.closeWindow(ft.name, session.name, w.name, w.index)) && last) props.onGone()
  }

  return (
    <div className="pane session-pane">
      <div className="pane-head">
        <div>
          <h2>{session.name}</h2>
          <div className="sub">
            session · {running ? `${session.running}/${session.windows} running` : 'closed'}
            {session.attached ? ' · attached elsewhere too' : ''}
            {session.created && age(session.created) ? ` · ${age(session.created)} old` : ''}
          </div>
          {running && !detached ? <div className="sub">{COPY_HINT}</div> : null}
        </div>
        <div className="actions">
          {exited > 0 ? (
            <Btn kind="primary" title="Restart exited windows; claude picks up its conversation"
              onClick={() => run(() => api.resume(ft.name, session.name), 'resumed').then(ok => ok && reattach())}>
              {running ? `Resume ${exited} exited` : 'Resume'}
            </Btn>
          ) : null}
          <Btn disabled={!running} title="Attach in a terminal app; choose which in Settings"
            onClick={() => run(() => OpenExternal({ feature: ft.name, session: session.name, window: '' }, savedTerminal()))}>
            Open in Terminal
          </Btn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete session ${session.name}? Its windows are stopped.`, 'Delete')) return
            if (await run(() => api.deleteSession(ft.name, session.name), 'session deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>

      <div className="tabs">
        {wins.map(w => (
          <div key={`${w.index}/${w.name}`} className={'tab' + (w.running && w.index === shown ? ' active' : '') + (w.running ? '' : ' exited')}>
            <button className="tab-name"
              title={(w.argv ?? []).join(' ') + (w.running ? '' : ' (exited)')}
              disabled={!w.running || !running}
              onClick={() => selectTab(w)}>
              {w.running ? <span className="tab-num">{w.index}</span> : null}{w.name}
            </button>
            <button className="tab-x" title={`Close ${w.name}`} onClick={() => closeWindow(w)}>×</button>
          </div>
        ))}
        <Btn small onClick={props.newWindow}>New window</Btn>
      </div>

      {running && !detached ? (
        <Terminal key={`${ft.name}/${session.name}/${attempt}`}
          start={(id, cols, rows) => OpenTerminal(id, { feature: ft.name, session: session.name, window: '' }, cols, rows)} onExit={() => setDetached(true)} />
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
    </div>
  )
}

export function NewWindow(props: { feature: string; sandbox: string; agents: Agent[]; session: string; onCancel: () => void; onDone: () => void }) {
  const [cmd, setCmd] = useState(() => firstCommand(props.agents, props.sandbox))
  const { run } = useNotices()
  return (
    <FormPage title={`New window in ${props.session}`}>
      <CommandField agents={props.agents} value={cmd} onChange={setCmd} />
      <div className="form-actions">
        <Btn kind="primary" disabled={!splitArgs(cmd).length} onClick={async () => {
          if (await run(() => api.run(props.feature, props.session, splitArgs(cmd)))) props.onDone()
        }}>Start</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

export function NewSession(props: { feature: string; sandbox: string; agents: Agent[]; existing: string[]; onCancel: () => void; onDone: (name: string) => void }) {
  let n = 'main'
  for (let i = 2; props.existing.includes(n); i++) n = `main-${i}`
  const [name, setName] = useState(n)
  const [cmd, setCmd] = useState(() => firstCommand(props.agents, props.sandbox))
  const { run } = useNotices()
  return (
    <FormPage title={`New session in ${props.feature}`}>
      <Field label="Session name">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} />
      </Field>
      <CommandField agents={props.agents} value={cmd} onChange={setCmd} />
      <div className="form-actions">
        <Btn kind="primary" disabled={!name || !splitArgs(cmd).length} onClick={async () => {
          if (await run(() => api.run(props.feature, name, splitArgs(cmd)))) props.onDone(name)
        }}>Start</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
