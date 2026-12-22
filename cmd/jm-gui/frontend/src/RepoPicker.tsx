import { useState } from 'react'
import { api } from './api'
import { LoginLine, RepoSearchBar } from './Servers'
import type { ContextView } from './types'
import { repoOrigins, useRepoSearch } from './useRepoSearch'

// Picks is what the user ticked: full repo path -> how to clone it.
export type Picks = Record<string, 'write' | 'read'>

// RepoPicker is a table of the repos the contexts offer, each with a write
// and a read checkbox.
export function RepoPicker(props: {
  contexts: ContextView[]
  have?: string[] // repos the feature already has: not listed
  value: Picks
  onChange: (change: (old: Picks) => Picks) => void
}) {
  const { value } = props
  const [filter, setFilter] = useState('')
  const [from, setFrom] = useState('')
  const { repos, failed, setFailed, more, error, loading, reload } = useRepoSearch(props.contexts.map(c => c.name), filter, from)

  const about = new Map(repos.map(r => [r.source, r]))
  const have = new Set(props.have ?? [])
  // What is ticked stays in view, whatever the search finds.
  const kept = Object.keys(value).filter(s => !about.has(s))
  const rows = [...kept, ...about.keys()].filter(s => !have.has(s))

  const set = (source: string, mode: 'write' | 'read', on: boolean) => props.onChange(old => {
    const next = { ...old }
    if (on) next[source] = mode
    else delete next[source]
    return next
  })
  return (
    <div className="field">
      <span className="label">Repos</span>
      <span className="hint">Write: cloned on the feature's branch, to work on and push. Read: a read-only copy for reference.</span>
      <RepoSearchBar origins={repoOrigins(props.contexts)} query={filter} setQuery={setFilter} from={from} setFrom={setFrom} />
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
            {!rows.length ? <tr><td colSpan={4} className="dim">{loading ? 'Loading…' : filter.trim() || from ? 'No repos match.' : 'No repos offered. They come from the contexts of the workspace.'}</td></tr> : null}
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
    </div>
  )
}
