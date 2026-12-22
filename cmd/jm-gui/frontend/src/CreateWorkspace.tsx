import { useState } from 'react'
import { api, lines, pickFolder } from './api'
import type { Snapshot } from './types'
import { Btn, Field, Modal, useNotices } from './ui'

export function CreateWorkspace(props: { host: string; snap: Snapshot; onClose: () => void; onDone: (name: string) => void }) {
  const ctxNames = (props.snap.contexts ?? []).map(c => c.name)
  const [name, setName] = useState('')
  const [ctxs, setCtxs] = useState<string[]>(ctxNames.length === 1 ? ctxNames : [])
  const [repos, setRepos] = useState('')
  const [ports, setPorts] = useState('')
  const [rules, setRules] = useState('')
  const [memory, setMemory] = useState('')
  const [cpus, setCpus] = useState('')
  const [agent, setAgent] = useState('claude')
  const [startCmd, setStartCmd] = useState(true)
  const { run } = useNotices()
  return (
    <Modal title="New workspace" onClose={props.onClose}>
      <p className="dim">A sandbox plus a branch named after the workspace in each of its repos. Creating it takes a minute (repos are cloned, the sandbox starts).</p>
      <Field label="Name" hint="Also the git branch, e.g. feature/login">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="feature/login" />
      </Field>
      <Field label="Contexts" hint="Where its repos come from; agents can request repos these offer">
        <div className="chips">
          {ctxNames.map(c => (
            <label key={c} className="check inline">
              <input type="checkbox" checked={ctxs.includes(c)} onChange={e => setCtxs(x => e.target.checked ? [...x, c] : x.filter(y => y !== c))} />{c}
            </label>
          ))}
          {!ctxNames.length ? <span className="dim">No contexts yet: repos can still be added by URL or path.</span> : null}
        </div>
      </Field>
      <Field label="Repos" hint="One per line or comma-separated: names the contexts offer, URLs, or paths">
        <textarea rows={3} value={repos} onChange={e => setRepos(e.target.value)} placeholder="api, web" />
        {props.host === 'local' ? (
          <div>
            <Btn small onClick={() => run(async () => {
              const dir = await pickFolder('Choose a repo folder')
              if (dir) setRepos(r => lines(r).includes(dir) ? r : [...lines(r), dir].join('\n'))
            })}>Choose folder…</Btn>
          </div>
        ) : null}
      </Field>
      <div className="grid3">
        <Field label="Agent">
          <select value={agent} onChange={e => setAgent(e.target.value)}>
            <option value="claude">claude</option><option value="codex">codex</option><option value="shell">shell</option>
          </select>
        </Field>
        <Field label="Memory"><input value={memory} onChange={e => setMemory(e.target.value)} placeholder="default" /></Field>
        <Field label="CPUs"><input value={cpus} onChange={e => setCpus(e.target.value)} placeholder="default" /></Field>
      </div>
      <div className="grid2">
        <Field label="Ports" hint="Sandbox ports to reach from the host, e.g. 3000 8080">
          <input value={ports} onChange={e => setPorts(e.target.value)} />
        </Field>
        <Field label="Auto-approve" hint="Repo globs agents may add without asking (write)">
          <input value={rules} onChange={e => setRules(e.target.value)} placeholder="lib-*" />
        </Field>
      </div>
      <label className="check"><input type="checkbox" checked={startCmd} onChange={e => setStartCmd(e.target.checked)} /> Start a session “main” with the agent</label>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          const h = api(props.host)
          const n = name.trim()
          const split = (s: string) => lines(s.replace(/,/g, '\n')).flatMap(x => x.split(/\s+/)).filter(Boolean)
          const ok = await run(async () => {
            await h.createWorkspace({
              name: n, contexts: ctxs, repos: lines(repos.replace(/,/g, '\n')), // not on spaces: folder names may have them
              ports: split(ports).map(Number).filter(Boolean),
              auto_approve: split(rules), memory: memory.trim(), cpus: parseInt(cpus) || 0, agent, allow_ssh_agent: false,
            })
            if (startCmd) await h.run(n, 'main', [agent === 'shell' ? 'bash' : agent])
          }, `workspace ${n} created`)
          if (ok) props.onDone(n)
        }}>Create</Btn>
      </div>
    </Modal>
  )
}
