import { useState } from 'react'
import { api } from './api'
import { Picks, RepoPicker, withDraft } from './RepoPicker'
import type { ContextView } from './types'
import { Btn, Field, FormPage, useNotices } from './ui'

const picked = (p: Picks, mode: 'write' | 'read') => Object.keys(p).filter(s => p[s] === mode)

export function CreateFeature(props: { ws: string; contexts: ContextView[]; onCancel: () => void; onDone: (name: string) => void }) {
  const [name, setName] = useState('')
  const [repos, setRepos] = useState<Picks>({})
  const [draft, setDraft] = useState('')
  const all = withDraft(repos, draft)
  const [ports, setPorts] = useState('')
  const [start, setStart] = useState(true)
  const { run } = useNotices()
  return (
    <FormPage title={`New feature in ${props.ws}`} intro="A sandbox with its own clones of the repos you pick. Creating it takes a minute.">
      <Field label="Name" hint="Also the git branch.">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="feature/login" />
      </Field>
      <RepoPicker contexts={props.contexts} value={repos} onChange={setRepos} draft={draft} setDraft={setDraft} />
      <Field label="Ports" hint="Sandbox ports to open on this computer, e.g. 3000 8080.">
        <input value={ports} onChange={e => setPorts(e.target.value)} />
      </Field>
      <label className="check"><input type="checkbox" checked={start} onChange={e => setStart(e.target.checked)} /> Start a session “main” with claude</label>
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          const n = name.trim()
          const created = await run(() => api.createFeature({
            ws: props.ws, name: n, repos: picked(all, 'write'), read_repos: picked(all, 'read'),
            ports: ports.split(/[,\s]+/).map(Number).filter(Boolean), agent: 'claude', allow_ssh_agent: false,
          }), `feature ${n} created`)
          if (!created) return
          if (start) await run(() => api.run(n, 'main', ['claude']))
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
