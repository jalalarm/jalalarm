import { useEffect, useRef, useState } from 'react'
import { api, errText } from './api'
import { serverName } from './Servers'
import type { CatalogRepo, ContextView, ServerStatus } from './types'

// useRepoSearch asks jm for the repos some contexts offer: the first ones
// right away, then those matching the query once typing pauses. The servers
// do the searching, so it works with any number of repos.
// from limits where to look: '' (everywhere), local, remote or one server.
// archived shows only the archived repos, which are left out otherwise.
export function useRepoSearch(contexts: string[], query: string, from: string, archived: boolean) {
  const [found, setFound] = useState<CatalogRepo[]>([])
  const [failed, setFailed] = useState<ServerStatus[]>([])
  const [more, setMore] = useState(false)
  const [error, setError] = useState('')
  const [loading, setLoading] = useState(true)
  const [round, setRound] = useState(0)
  const names = contexts.join('\n')
  const q = query.trim()
  const started = useRef(false)

  useEffect(() => {
    let gone = false // a newer search is on its way
    setLoading(true)
    const t = setTimeout(async () => {
      try {
        const all = await Promise.all(names.split('\n').filter(Boolean).map(n => api.contextRepos(n, q, from, archived)))
        if (gone) return
        const once = <T,>(list: T[], key: (t: T) => string) => [...new Map(list.map(x => [key(x), x])).values()]
        setFound(once(all.flatMap(r => r.repos ?? []), r => r.source))
        setFailed(once(all.flatMap(r => r.failed ?? []), s => s.host))
        setMore(all.some(r => r.more))
        setError('')
      } catch (e) {
        if (!gone) setError(errText(e))
      }
      if (!gone) setLoading(false)
    }, started.current ? 300 : 0)
    started.current = true
    return () => { gone = true; clearTimeout(t) }
  }, [names, q, from, archived, round])

  // While a search runs, narrow down what is already there.
  const isFrom = (source: string) => {
    const local = source.startsWith('/')
    return !from || (from === 'local' ? local : from === 'remote' ? !local : source.startsWith(from + '/'))
  }
  const repos = loading ? found.filter(r => !!r.archived === archived && isFrom(r.source) && r.source.toLowerCase().includes(q.toLowerCase())) : found
  return { repos, failed, setFailed, more, error, loading, reload: () => setRound(n => n + 1) }
}

// repoOrigins are the choices of from for some contexts: value and label.
export function repoOrigins(contexts: ContextView[]): [string, string][] {
  const servers = [...new Set(contexts.flatMap(c => c.settings.servers ?? []).map(serverName))]
  return [['', 'All repos'], ['local', 'Local'], ['remote', 'Remote'], ...servers.map((s): [string, string] => [s, s])]
}
