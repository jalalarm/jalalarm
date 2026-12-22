import { useState } from 'react'
import { api } from './api'
import { RepoInput, repoList } from './RepoInput'
import type { Snapshot } from './types'
import { Btn, Field, Modal, useNotices } from './ui'

export function CreateWorkspace(props: { host: string; snap: Snapshot; onClose: () => void; onDone: (name: string) => void }) {
  const ctxNames = (props.snap.contexts ?? []).map(c => c.name)
  const [name, setName] = useState('')
  const [ctxs, setCtxs] = useState<string[]>(ctxNames.length === 1 ? ctxNames : [])
  const [repos, setRepos] = useState('')
  const [rules, setRules] = useState('')
  const [memory, setMemory] = useState('')
  const [cpus, setCpus] = useState('')
  const { run } = useNotices()
  return (
    <Modal title="New workspace" onClose={props.onClose}>
      <p className="dim">A set of repos. Every feature you create in it gets its own sandbox and its own clone of each repo.</p>
      <Field label="Name" hint="Letters, digits, . _ -">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="shop" />
      </Field>
      <RepoInput host={props.host} label="Repos" value={repos} onChange={setRepos} />
      <Field label="Contexts" hint="Where agents can request more repos from">
        <div className="chips">
          {ctxNames.map(c => (
            <label key={c} className="check inline">
              <input type="checkbox" checked={ctxs.includes(c)} onChange={e => setCtxs(x => e.target.checked ? [...x, c] : x.filter(y => y !== c))} />{c}
            </label>
          ))}
          {!ctxNames.length ? <span className="dim">No contexts yet; they are optional.</span> : null}
        </div>
      </Field>
      <div className="grid3">
        <Field label="Auto-approve" hint="Repo globs agents may add">
          <input value={rules} onChange={e => setRules(e.target.value)} placeholder="lib-*" />
        </Field>
        <Field label="Memory" hint="Per feature"><input value={memory} onChange={e => setMemory(e.target.value)} placeholder="4g" /></Field>
        <Field label="CPUs" hint="Per feature"><input value={cpus} onChange={e => setCpus(e.target.value)} placeholder="4" /></Field>
      </div>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          const n = name.trim()
          const ok = await run(() => api(props.host).createWorkspace({
            name: n, contexts: ctxs, repos: repoList(repos), auto_approve: rules.split(/[,\s]+/).filter(Boolean),
            memory: memory.trim(), cpus: parseInt(cpus) || 0,
          }), `workspace ${n} created`)
          if (ok) props.onDone(n)
        }}>Create</Btn>
      </div>
    </Modal>
  )
}
