import { useEffect, useState } from 'react'
import { api, errText } from './api'

// GroupInput is the group of a server: typed, or picked from the groups the
// user is in, which the server lists and searches once the box is entered.
export function GroupInput(props: { host: string; type: string; user: string; value: string; onChange: (group: string) => void }) {
  const { host, type, value } = props
  const [open, setOpen] = useState(false)
  const [query, setQuery] = useState('') // '' after entering: all groups
  const [groups, setGroups] = useState<string[]>([])
  const [more, setMore] = useState(false)
  const [note, setNote] = useState('')
  const [loading, setLoading] = useState(false)
  const [at, setAt] = useState(-1) // the option chosen with the arrow keys
  const ready = !!props.user // logged in

  useEffect(() => {
    if (!open || !ready) return
    let gone = false
    setLoading(true)
    const t = setTimeout(async () => {
      try {
        const res = await api.serverGroups(host, type, query)
        if (gone) return
        setGroups(res.groups ?? []); setMore(res.more); setNote('')
      } catch (e) {
        if (gone) return
        setGroups([]); setMore(false); setNote(errText(e))
      }
      setLoading(false)
    }, query ? 300 : 0)
    return () => { gone = true; clearTimeout(t) }
  }, [open, ready, host, type, query])

  // The user's own repos are a group too.
  const options = [...new Set([...groups, ...(ready ? [props.user] : [])])].filter(g => g.toLowerCase().includes(query.trim().toLowerCase()))
  const pick = (g: string) => { props.onChange(g); setOpen(false) }
  const enter = () => { setQuery(''); setAt(-1); setOpen(true) }
  return (
    <div className="group-input">
      <input className="mono" aria-label="Group" placeholder="group (optional)" value={value} autoComplete="off" spellCheck={false}
        onFocus={enter} onClick={() => { if (!open) enter() }} onBlur={() => setOpen(false)}
        onChange={e => { props.onChange(e.target.value); setQuery(e.target.value); setAt(-1); setOpen(true) }}
        onKeyDown={e => {
          if (e.key === 'Escape') setOpen(false)
          if (!open || !options.length) return
          if (e.key === 'ArrowDown') { e.preventDefault(); setAt(i => Math.min(i + 1, options.length - 1)) }
          if (e.key === 'ArrowUp') { e.preventDefault(); setAt(i => Math.max(i - 1, 0)) }
          if (e.key === 'Enter' && options[at]) { e.preventDefault(); pick(options[at]) }
        }} />
      {open && ready ? (
        <div className="group-list" role="listbox" onMouseDown={e => e.preventDefault() /* keeps the box focused */}>
          {options.map((g, i) => (
            <div key={g} role="option" aria-selected={i === at} className={'mono' + (i === at ? ' at' : '')} onClick={() => pick(g)}
              ref={el => { if (i === at) el?.scrollIntoView?.({ block: 'nearest' }) }}>{g}</div>
          ))}
          {loading || note || more || !options.length ? <div className="hint">{loading ? 'Loading groups…' : note || (more ? 'There are more groups; type to search all of them.' : 'No groups match.')}</div> : null}
        </div>
      ) : null}
    </div>
  )
}
