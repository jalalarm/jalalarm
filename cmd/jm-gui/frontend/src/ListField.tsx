import { useState } from 'react'
import type { ReactNode } from 'react'
import { pickFolders } from './api'
import { Btn, useNotices } from './ui'

// ListState is a list being edited, with the text typed but not added yet.
export interface ListState {
  items: string[]
  draft: string
  setItems: (change: (old: string[]) => string[]) => void
  setDraft: (text: string) => void
  // all is what to save: text left in the box counts too.
  all: () => string[]
}

export function useList(initial: string[] | null): ListState {
  const [items, setItems] = useState(initial ?? [])
  const [draft, setDraft] = useState('')
  const typed = draft.trim()
  return { items, draft, setItems, setDraft, all: () => (typed && !items.includes(typed) ? [...items, typed] : items) }
}

// ListField edits a list: one row per item, and a box to add more. Children
// are settings of the whole list, shown as its last row.
export function ListField(props: { label: string; hint: string; placeholder: string; list: ListState; folders?: boolean; children?: ReactNode }) {
  const { list } = props
  const { run } = useNotices()
  const add = (more: string[]) => list.setItems(old => [...old, ...more.filter((m, i) => m && !old.includes(m) && more.indexOf(m) === i)])
  const addDraft = () => { add([list.draft.trim()]); list.setDraft('') }
  return (
    <div className="field list-field">
      <span className="label">{props.label}</span>
      <span className="hint">{props.hint}</span>
      <div className="list-box">
        {list.items.map(it => (
          <div key={it} className="list-item">
            <span className="mono">{it}</span>
            <button type="button" className="x" title={`Remove ${it}`} onClick={() => list.setItems(old => old.filter(o => o !== it))}>×</button>
          </div>
        ))}
        <div className="list-add">
          <input className="mono" aria-label={`Add to ${props.label}`} placeholder={props.placeholder} value={list.draft} onChange={e => list.setDraft(e.target.value)}
            onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); addDraft() } }} />
          <Btn small disabled={!list.draft.trim()} onClick={addDraft}>Add</Btn>
          {props.folders ? <Btn small title={`Choose folders for ${props.label}`} onClick={() => run(async () => add(await pickFolders(props.label)))}>Choose folders…</Btn> : null}
        </div>
        {props.children}
      </div>
    </div>
  )
}
