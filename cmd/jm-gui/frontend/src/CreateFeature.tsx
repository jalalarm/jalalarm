import { useState } from 'react'
import { AgentSelect, program } from './Agents'
import { api, splitArgs } from './api'
import { Picks, RepoPicker, withDraft } from './RepoPicker'
import type { Agent, ContextView, Image } from './types'
import { Btn, Field, FormPage, useNotices } from './ui'

const picked = (p: Picks, mode: 'write' | 'read') => Object.keys(p).filter(s => p[s] === mode)

export function CreateFeature(props: { ws: string; contexts: ContextView[]; agents: Agent[]; images: Image[]; stock: string[]; onCancel: () => void; onDone: (name: string) => void }) {
  const [name, setName] = useState('')
  const [repos, setRepos] = useState<Picks>({})
  const [ports, setPorts] = useState('')
  const [start, setStart] = useState(true)
  const [agent, setAgent] = useState(props.agents[0]?.name ?? '')
  const command = props.agents.find(a => a.name === agent)?.command ?? ''
  const [image, setImage] = useState('')
  // The image decides which agent the sandbox has, so preselect that one.
  const pickImage = (name: string) => {
    setImage(name)
    const has = props.images.find(i => i.name === name)?.agent ?? name
    const fits = props.agents.find(a => program(a.command) === has)
    if (fits) setAgent(fits.name)
  }
  const { run } = useNotices()
  return (
    <FormPage title={`New feature in ${props.ws}`} intro="A sandbox with its own clones of the repos you pick. Creating it takes a minute.">
      <Field label="Name" hint="Also the git branch.">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="feature/login" />
      </Field>
      <RepoPicker contexts={props.contexts} value={repos} onChange={setRepos} />
      <Field label="Ports" hint="Sandbox ports to open on this computer, e.g. 3000 8080.">
        <input value={ports} onChange={e => setPorts(e.target.value)} />
      </Field>
      <Field label="Image" hint="What the sandbox is made from. Add your own under Sandboxes.">
        <select value={image} onChange={e => pickImage(e.target.value)}>
          <option value="">Stock image of the agent below</option>
          {props.images.map(i => <option key={i.name} value={i.name}>{i.name} ({i.agent}, {i.template})</option>)}
          {props.stock.map(a => <option key={a} value={a}>Stock {a}</option>)}
        </select>
      </Field>
      <div className="row">
        <label className="check"><input type="checkbox" checked={start} onChange={e => setStart(e.target.checked)} /> Start a session “main” with</label>
        <AgentSelect agents={props.agents} value={agent} onChange={setAgent} />
        <span className="mono dim">{command}</span>
      </div>
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          const n = name.trim()
          const created = await run(() => api.createFeature({
            ws: props.ws, name: n, repos: picked(repos, 'write'), read_repos: picked(repos, 'read'),
            ports: ports.split(/[,\s]+/).map(Number).filter(Boolean), agent: image ? '' : program(command), image, allow_ssh_agent: false,
          }), `feature ${n} created`)
          if (!created) return
          if (start) await run(() => api.run(n, 'main', splitArgs(command)))
          props.onDone(n)
        }}>Create</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

// AddRepos clones more repos into an existing feature.
export function AddRepos(props: { feature: string; have: string[]; contexts: ContextView[]; onCancel: () => void; onDone: () => void }) {
  const [repos, setRepos] = useState<Picks>({})
  const [draft, setDraft] = useState('')
  const all = withDraft(repos, draft)
  const { run } = useNotices()
  const list = Object.keys(all)
  return (
    <FormPage title={`Add repos to ${props.feature}`} intro="They are cloned into the feature's folder; a running agent sees them at once.">
      <RepoPicker contexts={props.contexts} have={props.have} value={repos} onChange={setRepos} draft={draft} setDraft={setDraft} />
      <div className="form-actions">
        <Btn kind="primary" disabled={!list.length} onClick={async () => {
          const ok = await run(async () => {
            for (const r of list) await api.addRepo(props.feature, r, '', all[r] === 'read')
          }, list.length === 1 ? 'repo added' : `${list.length} repos added`)
          if (ok) props.onDone()
        }}>Add</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
