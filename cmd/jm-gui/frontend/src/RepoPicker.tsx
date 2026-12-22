import { useState } from 'react'
import { api, pickFolders } from './api'
import { LoginLine, RepoSearchBar } from './Servers'
import type { ContextView } from './types'
import { Btn, useNotices } from './ui'
import { repoOrigins, useRepoSearch } from './useRepoSearch'

// Picks is what the user ticked: full repo path -> how to clone it.
export type Picks = Record<string, 'write' | 'read'>

// withDraft counts a path left in the box as ticked for writing.
export const withDraft = (p: Picks, draft: string): Picks => draft.trim() && !p[draft.trim()] ? { ...p, [draft.trim()]: 'write' } : p

// RepoPicker is a table of the repos the contexts offer, each with a write
// and a read checkbox. Other repos are added to it by full path.
export function RepoPicker(props: {
  contexts: ContextView[]
  have?: string[] // repos the feature already has: not listed
  value: Picks
  draft: string // a path typed but not added yet
  setDraft: (text: string) => void
  onChange: (change: (old: Picks) => Picks) => void
}) {
  const { value, draft: path, setDraft: setPath } = props
  const { run } = useNotices()
  const [added, setAdded] = useState<string[]>([])
  const [filter, setFilter] = useState('')
  const [from, setFrom] = useState('')
  const [archived, setArchived] = useState(false)
  const { repos, failed, setFailed, more, error, loading, reload } = useRepoSearch(props.contexts.map(c => c.name), filter, from, archived)

  const about = new Map(repos.map(r => [r.source, r]))
  const have = new Set(props.have ?? [])
  // What is ticked or was added stays in view, whatever the search finds.
  const kept = [...new Set([...added, ...Object.keys(value)])].filter(s => !about.has(s))
  const rows = [...kept, ...about.keys()].filter(s => !have.has(s))

  const set = (source: string, mode: 'write' | 'read', on: boolean) => props.onChange(old => {
    const next = { ...old }
    if (on) next[source] = mode
    else delete next[source]
    return next
  })
  const add = (source: string) => {
    if (!source) return
    if (!added.includes(source)) setAdded(a => [...a, source])
    set(source, 'write', true)
  }

  return (
    <div className="field">
      <span className="label">Repos</span>
      <span className="hint">Write: cloned on the feature's branch, to work on and push. Read: a read-only copy for reference.</span>
      <RepoSearchBar origins={repoOrigins(props.contexts)} query={filter} setQuery={setFilter} from={from} setFrom={setFrom} archived={archived} setArchived={setArchived} />
      <div className="repo-table">
        <table>
          <thead><tr><th className="tick">WRITE</th><th className="tick">READ</th><th>REPO</th><th /></tr></thead>
          <tbody>
            {rows.map(s => {
              const r = about.get(s)
              const note = (r?.description ?? '').startsWith('local: ') ? '' : r?.description
              return (
                <tr key={s}>
                  <td className="tick"><input type="checkbox" aria-label={`Write ${s}`} disabled={r?.archived} title={r?.archived ? 'Archived repos can\'t be pushed to' : undefined} checked={value[s] === 'write'} onChange={e => set(s, 'write', e.target.checked)} /></td>
                  <td className="tick"><input type="checkbox" aria-label={`Read ${s}`} checked={value[s] === 'read'} onChange={e => set(s, 'read', e.target.checked)} /></td>
                  <td className="mono">{s}{r?.archived ? <span className="dim"> (archived)</span> : null}</td>
                  <td className="dim">{note}</td>
                </tr>
              )
            })}
            {!rows.length ? <tr><td colSpan={4} className="dim">{loading ? 'Loading…' : archived ? 'No archived repos match.' : filter.trim() || from ? 'No repos match.' : 'No repos offered. Add one by path below.'}</td></tr> : null}
          </tbody>
        </table>
      </div>
      <span className="hint">{loading ? 'Searching…' : more ? 'There are more repos; type to search all of them.' : ''}&nbsp;</span>
      {error ? <div className="error-text">{error}</div> : null}
      {failed.map(st => (
        <div key={st.host} className="server failed">
          <div className="server-row"><span className="mono">{st.host}</span><span className="dim">its repos are not listed</span></div>
          <LoginLine status={st} recheck={async () => {
            const now = await api.serverLogin(st.host, st.type, true).catch(() => st)
            if (now.state === 'ok') reload()
            else setFailed(old => old.map(o => o.host === st.host ? now : o))
          }} />
        </div>
      ))}
      <div className="row">
        <input className="repo-path mono" placeholder="Another repo: /Users/me/code/api, gl.company.com/team/api or a git URL" value={path} onChange={e => setPath(e.target.value)}
          onKeyDown={e => { if (e.key === 'Enter') { e.preventDefault(); add(path.trim()); setPath('') } }} />
        <Btn small disabled={!path.trim()} onClick={() => { add(path.trim()); setPath('') }}>Add to list</Btn>
        <Btn small onClick={() => run(async () => (await pickFolders('Choose repo folders')).forEach(add))}>Choose folders…</Btn>
      </div>
    </div>
  )
}
