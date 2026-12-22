import { useCallback, useEffect, useRef, useState } from 'react'
import { OpenServerTerminal } from '../wailsjs/go/main/App'
import { api, errText } from './api'
import { GroupInput } from './GroupInput'
import { Terminal } from './Terminal'
import type { Server, ServerStatus } from './types'
import { Btn } from './ui'

export const serverName = (s: Server) => s.group ? `${s.host}/${s.group}` : s.host

// useLogin asks jm whether this computer is logged in to a server.
export function useLogin(host: string, type: string) {
  const [status, setStatus] = useState<ServerStatus>()
  const last = useRef(0)
  const check = useCallback(async (refresh: boolean): Promise<ServerStatus | undefined> => {
    const n = ++last.current
    if (!host.trim()) { setStatus(undefined); return }
    let st: ServerStatus
    try {
      st = await api.serverLogin(host, type, refresh)
    } catch (e) {
      st = { host, type, tool: '', state: 'error', user: '', detail: errText(e), command: '' }
    }
    if (n === last.current) setStatus(st) // else a newer check is on its way
    return st
  }, [host, type])
  useEffect(() => {
    setStatus(undefined)
    const t = setTimeout(() => check(false), 400) // not on every key
    return () => { clearTimeout(t); last.current++ }
  }, [check])
  return { status, check }
}

// LoginLine shows a server's login, with a button to fix it: the tool then
// asks its questions in a terminal below the line.
export function LoginLine(props: { status: ServerStatus | undefined; recheck: () => Promise<unknown> }) {
  const { status: st, recheck } = props
  const [action, setAction] = useState<'login' | 'install'>()
  const [ended, setEnded] = useState(false)
  const run = (a: 'login' | 'install') => { setEnded(false); setAction(a) }
  if (!st) return <div className="login-line dim">Checking the login…</div>
  const label = { ok: '✓', login: '✗', missing: '✗', error: '!', unknown: '?' }[st.state]
  const text = {
    ok: `logged in as ${st.user}`,
    login: 'not logged in',
    missing: `${st.tool} is not installed`,
    error: st.detail,
    unknown: 'choose GitLab or GitHub',
  }[st.state]
  return (
    <>
      <div className="login-line">
        <span className={'login-' + st.state}>{label} {text}</span>
        {st.state === 'login' && !action ? <Btn small title={st.command} onClick={() => run('login')}>Log in</Btn> : null}
        {st.state === 'missing' && !action ? <Btn small title={st.command} onClick={() => run('install')}>Install {st.tool}</Btn> : null}
        {st.state !== 'unknown' ? <Btn small onClick={recheck}>Check again</Btn> : null}
        {action ? <Btn small onClick={() => setAction(undefined)}>{ended ? 'Close' : 'Cancel'}</Btn> : null}
      </div>
      {action ? (
        <div className="login-term">
          <Terminal key={action} start={(id, cols, rows) => OpenServerTerminal(id, st.host, st.type, action, cols, rows)}
            onExit={async code => {
              setEnded(true)
              await recheck()
              if (code === 0) setAction(undefined)
            }} />
        </div>
      ) : null}
    </>
  )
}

// ServerLine is a server that is set, with its login.
export function ServerLine({ server, onLogin }: { server: Server; onLogin: () => void }) {
  const { status, check } = useLogin(server.host, server.type)
  const before = useRef('')
  useEffect(() => {
    if (status?.state === 'ok' && before.current && before.current !== 'ok') onLogin()
    before.current = status?.state ?? ''
  }, [status?.state])
  return (
    <div className="server">
      <div className="server-row"><span className="mono">{serverName(server)}</span><span className="dim">{server.type === 'github' ? 'GitHub' : 'GitLab'}</span></div>
      <LoginLine status={status} recheck={() => check(true)} />
    </div>
  )
}

function ServerRow(props: { value: Server; onChange: (s: Server) => void; onRemove: () => void }) {
  const { value } = props
  const { status, check } = useLogin(value.host, value.type)
  const found = status?.state !== 'error' || status.tool ? status?.type : ''
  // A tool that is logged in there, or a public address, settles the type.
  useEffect(() => { if (found && found !== value.type) props.onChange({ ...value, type: found }) }, [found])
  return (
    <div className="server">
      <div className="server-row">
        <input className="mono server-host" aria-label="Server" placeholder="gl.company.com" value={value.host} onChange={e => props.onChange({ ...value, host: e.target.value })} />
        <GroupInput host={value.host} type={value.type} user={status?.state === 'ok' ? status.user : ''} value={value.group} onChange={group => props.onChange({ ...value, group })} />
        <select aria-label="Type" value={value.type} onChange={e => props.onChange({ ...value, type: e.target.value })}>
          <option value="">type…</option><option value="gitlab">GitLab</option><option value="github">GitHub</option>
        </select>
        <button type="button" className="x" title={`Remove server ${value.host}`} onClick={props.onRemove}>×</button>
      </div>
      {value.host.trim() ? <LoginLine status={status} recheck={() => check(true)} /> : null}
    </div>
  )
}

// ServersField edits the servers of a context.
export function ServersField(props: { value: Server[]; onChange: (change: (old: Server[]) => Server[]) => void }) {
  // Rows keep their terminal while others come and go.
  const [keys, setKeys] = useState(() => props.value.map((_, i) => i))
  const next = useRef(props.value.length)
  return (
    <div className="field list-field">
      <span className="label">Servers</span>
      <span className="hint">Your company's GitLab or GitHub. Without a group, every repo you are a member of is offered. jm uses the login of glab or gh and stores none itself.</span>
      <div className="list-box">
        {props.value.map((s, i) => (
          <ServerRow key={keys[i]} value={s} onChange={n => props.onChange(old => old.map((o, j) => j === i ? n : o))}
            onRemove={() => { setKeys(k => k.filter((_, j) => j !== i)); props.onChange(old => old.filter((_, j) => j !== i)) }} />
        ))}
        <div className="list-add"><Btn small onClick={() => {
          const key = next.current++
          setKeys(k => [...k, key])
          props.onChange(old => [...old, { host: '', type: '', group: '' }])
        }}>+ Add server</Btn></div>
      </div>
    </div>
  )
}

// RepoSearchBar is the search box of a repo list, with a choice of where to look
// and a button for archived repos. Only servers have those.
export function RepoSearchBar(props: {
  origins: [string, string][]
  query: string
  setQuery: (q: string) => void
  from: string
  setFrom: (f: string) => void
  archived: boolean
  setArchived: (on: boolean) => void
}) {
  const { archived } = props
  return (
    <div className="search-bar">
      <input aria-label="Search repos" placeholder="Search repos" value={props.query} onChange={e => props.setQuery(e.target.value)} />
      <select aria-label="Show repos from" value={props.from} onChange={e => props.setFrom(e.target.value)}>
        {props.origins.map(([value, label]) => <option key={value} value={value}>{label}</option>)}
      </select>
      <button type="button" className={`btn ${archived ? 'primary' : 'plain'}`} aria-pressed={archived} title={archived ? 'Show the other repos again' : 'Show only archived repos'}
        onClick={() => props.setArchived(!archived)}>Archived</button>
    </div>
  )
}
