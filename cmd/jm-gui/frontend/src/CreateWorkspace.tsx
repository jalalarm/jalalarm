import { useState } from 'react'
import { api } from './api'
import type { ContextView, WorkspaceView } from './types'
import { Btn, Field, FormPage, useNotices } from './ui'

// ContextChecks ticks the contexts of a workspace.
function ContextChecks(props: { names: string[]; picked: string[]; onChange: (change: (old: string[]) => string[]) => void }) {
  const { names, picked } = props
  return (
    <div className="field">
      <span className="label">Contexts</span>
      <span className="hint">{names.length ? 'Their repos are offered when you create a feature, and agents can request them.' : 'No contexts yet. They are optional; add one later.'}</span>
      {names.map(c => (
        <label key={c} className="check">
          <input type="checkbox" checked={picked.includes(c)} onChange={e => props.onChange(x => e.target.checked ? [...x, c] : x.filter(y => y !== c))} />{c}
        </label>
      ))}
    </div>
  )
}

// EditWorkspace adds and removes the contexts of a workspace.
export function EditWorkspace(props: { ws: WorkspaceView; contexts: ContextView[]; onCancel: () => void; onDone: () => void }) {
  const { ws } = props
  const now = ws.contexts ?? []
  const [picked, setPicked] = useState<string[]>(now)
  const { run } = useNotices()
  return (
    <FormPage title={`Edit ${ws.name}`} intro="Repos that features already have stay when you remove a context.">
      <ContextChecks names={props.contexts.map(c => c.name)} picked={picked} onChange={setPicked} />
      <div className="form-actions">
        <Btn kind="primary" onClick={async () => {
          const ok = await run(async () => {
            for (const c of picked.filter(c => !now.includes(c))) await api.link(ws.name, c)
            for (const c of now.filter(c => !picked.includes(c))) await api.unlink(ws.name, c)
          }, 'workspace saved')
          if (ok) props.onDone()
        }}>Save</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

export function CreateWorkspace(props: { contexts: ContextView[]; onCancel: () => void; onDone: (name: string) => void }) {
  const names = props.contexts.map(c => c.name)
  const [name, setName] = useState('')
  const [picked, setPicked] = useState<string[]>(names.length === 1 ? names : [])
  const { run } = useNotices()
  return (
    <FormPage title="New workspace" intro="A group of features that share contexts.">
      <Field label="Name" hint="Letters, digits and . _ - are allowed.">
        <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="shop" />
      </Field>
      <ContextChecks names={names} picked={picked} onChange={setPicked} />
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim()} onClick={async () => {
          const n = name.trim()
          if (await run(() => api.createWorkspace(n, picked), `workspace ${n} created`)) props.onDone(n)
        }}>Create</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
