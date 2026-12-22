import { useState } from 'react'
import { api } from './api'
import type { RepoView } from './types'
import { Btn, Field, Modal, useNotices } from './ui'

export function CreateFeature(props: { host: string; ws: string; repos: RepoView[]; onClose: () => void; onDone: (name: string) => void }) {
  const [name, setName] = useState('')
  const [ports, setPorts] = useState('')
  const [memory, setMemory] = useState('')
  const [cpus, setCpus] = useState('')
  const [agent, setAgent] = useState('claude')
  const [startCmd, setStartCmd] = useState(true)
  const { run } = useNotices()
  return (
    <Modal title={`New feature in ${props.ws}`} onClose={props.onClose}>
      <p className="dim">A sandbox plus a clone of each repo of the workspace, on a branch named after the feature. Creating it takes a minute.</p>
      <Field label="Name" hint="Also the git branch">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="feature/login" />
      </Field>
      <div className="field">
        <span className="label">Repos to clone</span>
        {props.repos.length ? props.repos.map(r => <div key={r.source} className="mono">{r.source}{r.mode === 'read' ? ' (read-only)' : ''}</div>)
          : <span className="dim">None yet: add repos to the workspace first, or sync them in later.</span>}
      </div>
      <div className="grid3">
        <Field label="Agent">
          <select value={agent} onChange={e => setAgent(e.target.value)}>
            <option value="claude">claude</option><option value="codex">codex</option><option value="shell">shell</option>
          </select>
        </Field>
        <Field label="Memory"><input value={memory} onChange={e => setMemory(e.target.value)} placeholder="workspace default" /></Field>
        <Field label="CPUs"><input value={cpus} onChange={e => setCpus(e.target.value)} placeholder="workspace default" /></Field>
      </div>
      <Field label="Ports" hint="Sandbox ports to reach from the host, e.g. 3000 8080">
        <input value={ports} onChange={e => setPorts(e.target.value)} />
      </Field>
      <label className="check"><input type="checkbox" checked={startCmd} onChange={e => setStartCmd(e.target.checked)} /> Start a session “main” with the agent</label>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          const h = api(props.host)
          const n = name.trim()
          const created = await run(() => h.createFeature({
            ws: props.ws, name: n, ports: ports.split(/[,\s]+/).map(Number).filter(Boolean),
            memory: memory.trim(), cpus: parseInt(cpus) || 0, agent, allow_ssh_agent: false,
          }), `feature ${n} created`)
          if (!created) return
          if (startCmd) await run(() => h.run(n, 'main', [agent === 'shell' ? 'bash' : agent]))
          props.onDone(n)
        }}>Create</Btn>
      </div>
    </Modal>
  )
}
