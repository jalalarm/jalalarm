import { useRef, useState } from 'react'
import { api, splitArgs } from './api'
import type { Agent } from './types'
import { Btn, Field, useNotices } from './ui'

// program is what a command runs: claude for "claude --model opus".
export const program = (command: string) => (splitArgs(command)[0] ?? '').split('/').pop() ?? ''

// AgentSelect picks one of the agents set in Settings.
export function AgentSelect(props: { agents: Agent[]; value: string; onChange: (name: string) => void; other?: boolean; disabled?: boolean }) {
  return (
    <select aria-label="Agent" disabled={props.disabled} value={props.value} onChange={e => props.onChange(e.target.value)}>
      {props.agents.map(a => <option key={a.name} value={a.name}>{a.name}</option>)}
      {props.other ? <option value="">Other command</option> : null}
    </select>
  )
}

// firstCommand is what to offer in a feature: the agent its sandbox has.
export const firstCommand = (agents: Agent[], sandbox: string) =>
  (agents.find(a => program(a.command) === sandbox) ?? agents[0])?.command ?? ''

// CommandField is what to start: an agent, whose command can be changed for
// this time, or any other command.
export function CommandField(props: { agents: Agent[]; value: string; onChange: (command: string) => void }) {
  const picked = props.agents.find(a => a.command === props.value)
  return (
    <>
      <Field label="Agent" hint="Agents and their commands are set in Settings.">
        <AgentSelect agents={props.agents} other value={picked?.name ?? ''}
          onChange={n => props.onChange(props.agents.find(a => a.name === n)?.command ?? '')} />
      </Field>
      <Field label="Command" hint="Exactly this runs in the sandbox. Change it for this time, or type any other command, e.g. bash.">
        <input className="mono" value={props.value} onChange={e => props.onChange(e.target.value)} />
      </Field>
    </>
  )
}

// AgentsSection edits the agents in Settings.
export function AgentsSection(props: { agents: Agent[] }) {
  const { run } = useNotices()
  const next = useRef(0)
  const rows = (list: Agent[]) => list.map(a => ({ ...a, key: next.current++ }))
  const [list, setList] = useState(() => rows(props.agents))
  const plain = list.map(({ name, command }) => ({ name, command }))
  const change = (key: number, part: Partial<Agent>) => setList(old => old.map(a => a.key === key ? { ...a, ...part } : a))
  return (
    <section>
      <h3>Agents</h3>
      <p className="dim">What you can start in a sandbox, and how. The first one is preselected. Claude does not ask before it acts with --dangerously-skip-permissions; the sandbox limits what it can reach.</p>
      <div className="list-box agents">
        {list.map(a => (
          <div key={a.key} className="list-item">
            <input className="agent-name" aria-label="Agent name" placeholder="Claude" value={a.name} onChange={e => change(a.key, { name: e.target.value })} />
            <input className="mono" aria-label={`Command of ${a.name}`} placeholder="claude --model opus" value={a.command} onChange={e => change(a.key, { command: e.target.value })} />
            <button type="button" className="x" title={`Remove agent ${a.name}`} onClick={() => setList(old => old.filter(o => o.key !== a.key))}>×</button>
          </div>
        ))}
        <div className="list-add"><Btn small onClick={() => setList(old => [...old, { name: '', command: '', key: next.current++ }])}>+ Add agent</Btn></div>
      </div>
      <div className="row">
        <Btn small kind="primary" disabled={JSON.stringify(plain) === JSON.stringify(props.agents)}
          onClick={() => run(async () => setList(rows(await api.saveAgents(plain))), 'agents saved')}>Save agents</Btn>
      </div>
    </section>
  )
}
