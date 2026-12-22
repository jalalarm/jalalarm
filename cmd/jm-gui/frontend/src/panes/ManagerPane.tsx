import { useState } from 'react'
import { OpenManager, StopManager } from '../../wailsjs/go/main/App'
import { age, api, errText } from '../api'
import { COPY_HINT, Terminal } from '../Terminal'
import type { ManagerView } from '../types'
import { Btn, CreateBtn, Dot, Empty, Field, FormPage, confirmAction, useAlert, useNotices } from '../ui'

// AGENTS can manage jm; ManagerAgents in pkg/jm has the same.
const AGENTS = [['claude', 'Claude'], ['codex', 'Codex']]

const agentName = (agent: string) => AGENTS.find(([id]) => id === agent)?.[1] ?? agent

// justCreated is started at once when its page opens. Others wait for a
// click, so that opening the app starts nothing on this computer.
let justCreated = ''

export function ManagersPane(props: { managers: ManagerView[]; open: (name: string) => void; create: () => void }) {
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>Management</h2>
          <div className="sub">Agents that set up jm for you. Tell one to create a project, and it makes the context, workspace, features and sessions.</div>
        </div>
      </div>
      {props.managers.length ? (
        <table>
          <thead><tr><th>NAME</th><th>AGENT</th><th>STATUS</th><th>AGE</th></tr></thead>
          <tbody>
            {props.managers.map(m => (
              <tr key={m.name} className="click" onClick={() => props.open(m.name)}>
                <td><Dot state={m.running ? 'run' : 'off'} />{m.name}</td>
                <td>{agentName(m.agent)}</td>
                <td>{m.running ? 'running' : 'stopped'}</td>
                <td>{age(m.created)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <Empty>No agents yet.</Empty>}
      <CreateBtn onClick={props.create}>New agent</CreateBtn>
    </div>
  )
}

export function NewManager(props: { existing: string[]; onCancel: () => void; onDone: (name: string) => void }) {
  let n = 'main'
  for (let i = 2; props.existing.includes(n); i++) n = `main-${i}`
  const [name, setName] = useState(n)
  const [agent, setAgent] = useState(AGENTS[0][0])
  const { run } = useNotices()
  return (
    <FormPage title="New agent" intro="It manages jm for you with the jm command.">
      <Field label="Name"><input autoFocus value={name} onChange={e => setName(e.target.value)} /></Field>
      <Field label="Agent" hint="It must be installed and logged in on this computer.">
        <select aria-label="Agent" value={agent} onChange={e => setAgent(e.target.value)}>
          {AGENTS.map(([id, label]) => <option key={id} value={id}>{label}</option>)}
        </select>
      </Field>
      <div className="banner">
        This agent runs on your computer as you, without a sandbox. It asks before it changes anything; what you approve runs with your rights.
      </div>
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          if (!await run(() => api.createManager(name.trim(), agent))) return
          justCreated = name.trim()
          props.onDone(name.trim())
        }}>Start</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

// ManagerPane shows the terminal of an agent. The agent goes on when the page
// is left, and ends with the app.
export function ManagerPane(props: { manager: ManagerView; refresh: () => void; onGone: () => void }) {
  const { manager: m } = props
  const { run, notify } = useNotices()
  const [on, setOn] = useState(() => {
    const start = m.running || justCreated === m.name
    justCreated = ''
    return start
  })
  const [warning, setWarning] = useState('')
  useAlert(warning)
  const start = async (id: string, cols: number, rows: number) => {
    try {
      setWarning(await OpenManager(id, m.name, cols, rows))
    } catch (e) {
      notify(errText(e), true)
      setOn(false)
    }
    props.refresh()
  }
  const stop = () => StopManager(m.name).then(() => { setOn(false); props.refresh() })

  return (
    <div className="pane session-pane">
      <div className="pane-head">
        <div>
          <h2>{m.name}</h2>
          <div className="sub">{agentName(m.agent)} · {on ? 'running' : 'stopped'} · on this computer as you, without a sandbox</div>
          {on ? <div className="sub">{COPY_HINT}</div> : null}
        </div>
        <div className="actions">
          {on ? <Btn title="Ends the agent; its conversation can be continued" onClick={stop}>Stop</Btn> : null}
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete agent ${m.name}? It is stopped, and its folder with notes is removed. What it set up in jm stays.`, 'Delete')) return
            await stop()
            if (await run(() => api.deleteManager(m.name), 'agent deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>
      {on ? <Terminal start={start} onExit={() => { setOn(false); props.refresh() }} /> : (
        <Empty>
          This agent is stopped. <Btn kind="primary" onClick={() => setOn(true)}>Start</Btn>
        </Empty>
      )}
    </div>
  )
}
