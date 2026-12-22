import { useState } from 'react'
import { api } from './api'
import type { ContextView } from './types'
import { Btn, Field, FormPage, useNotices } from './ui'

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
      <div className="field">
        <span className="label">Context</span>
        <span className="hint">{names.length ? 'Its repos are offered when you create a feature, and agents can request them.' : 'No contexts yet. They are optional; link one later.'}</span>
        {names.map(c => (
          <label key={c} className="check">
            <input type="checkbox" checked={picked.includes(c)} onChange={e => setPicked(x => e.target.checked ? [...x, c] : x.filter(y => y !== c))} />{c}
          </label>
        ))}
      </div>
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
