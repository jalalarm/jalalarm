import { useEffect, useState } from 'react'
import { api, errText, pickFolders } from './api'
import { LoginLine } from './Servers'
import type { CatalogRepo, ContextView, ServerStatus } from './types'
import { Btn, useNotices } from './ui'

// Picks is what the user ticked: full repo path -> how to clone it.
export type Picks = Record<string, 'write' | 'read'>

// withDraft counts a path left in the box as ticked for writing.
export const withDraft = (p: Picks, draft: string): Picks => draft.trim() && !p[draft.trim()] ? { ...p, [draft.trim()]: 'write' } : p

const MAX_ROWS = 200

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
  const [offered, setOffered] = useState<CatalogRepo[]>([])
  const [failed, setFailed] = useState<ServerStatus[]>([])
  const [error, setError] = useState('')
  const [round, setRound] = useState(0) // to load the lists again
  const [loading, setLoading] = useState(true)
  const [added, setAdded] = useState<string[]>([])
  const [filter, setFilter] = useState('')
  const names = props.contexts.map(c => c.name).join('\n')

  useEffect(() => {
    let gone = false
    setLoading(true)
    Promise.all(names.split('\n').filter(Boolean).map(n =>
      api.contextRepos(n, false),
    )).then(all => {
      if (gone) return
      setOffered(all.flatMap(r => r.repos ?? []))
      const bad = all.flatMap(r => r.failed ?? [])
      setFailed(bad.filter((f, i) => bad.findIndex(b => b.host === f.host) === i))
      setError('')
    }).catch(e => { if (!gone) setError(errText(e)) })
      .finally(() => { if (!gone) setLoading(false) })
    return () => { gone = true }
  }, [names, round])

  const about = new Map(offered.map(r => [r.source, r]))
  const have = new Set(props.have ?? [])
  const all = [...new Set([...added, ...offered.map(r => r.source)])].filter(s => !have.has(s))
  const match = all.filter(s => value[s] || s.toLowerCase().includes(filter.trim().toLowerCase()))
  const rows = match.slice(0, MAX_ROWS)

  const set = (source: string, mode: 'write' | 'read', on: boolean) => props.onChange(old => {
    const next = { ...old }
    if (on) next[source] = mode
    else delete next[source]
    return next
  })
  const add = (source: string) => {
    if (!source) return
    if (!all.includes(source)) setAdded(a => [...a, source])
    set(source, 'write', true)
  }

  return (
    <div className="field">
      <span className="label">Repos</span>
      {all.length > 8 ? <input className="repo-filter" placeholder="Filter" value={filter} onChange={e => setFilter(e.target.value)} /> : null}
      <div className="repo-table">
        <table>
          <thead><tr><th className="tick">WRITE</th><th className="tick">READ</th><th>REPO</th><th /></tr></thead>
          <tbody>
            {rows.map(s => {
              const r = about.get(s)
              const note = (r?.description ?? '').startsWith('local: ') ? '' : r?.description
              return (
                <tr key={s}>
                  <td className="tick"><input type="checkbox" aria-label={`Write ${s}`} checked={value[s] === 'write'} onChange={e => set(s, 'write', e.target.checked)} /></td>
                  <td className="tick"><input type="checkbox" aria-label={`Read ${s}`} checked={value[s] === 'read'} onChange={e => set(s, 'read', e.target.checked)} /></td>
                  <td className="mono">{s}</td>
                  <td className="dim">{note}</td>
                </tr>
              )
            })}
            {!rows.length ? <tr><td colSpan={4} className="dim">{loading ? 'Loading…' : all.length ? 'No repos match.' : 'No repos offered. Add one by path below.'}</td></tr> : null}
          </tbody>
        </table>
      </div>
      {match.length > rows.length ? <span className="hint">{match.length - rows.length} more; use the filter</span> : null}
      {error ? <div className="error-text">{error}</div> : null}
      {failed.map(st => (
        <div key={st.host} className="server failed">
          <div className="server-row"><span className="mono">{st.host}</span><span className="dim">its repos are not listed</span></div>
          <LoginLine status={st} recheck={async () => {
            const now = await api.serverLogin(st.host, st.type, true).catch(() => st)
            if (now.state === 'ok') setRound(n => n + 1)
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
      <span className="hint">Write: cloned on the feature's branch, to work on and push. Read: a read-only copy for reference.</span>
    </div>
  )
}
