import { useEffect, useState } from 'react'
import { TerminalApps } from '../../wailsjs/go/main/App'
import { api } from '../api'
import { AgentsSection } from '../Agents'
import { savedTerminal, setTerminal } from '../terminalApp'
import { savedTheme, setTheme, THEMES } from '../theme'
import type { Snapshot } from '../types'
import { Btn, confirmAction, Dot, useNotices } from '../ui'

// SettingsPane is what all workspaces share: the app's colors and
// terminal app, the agents, the agent tool server and the Claude token.
export function SettingsPane(props: { snap: Snapshot }) {
  const { snap } = props
  const { run } = useNotices()
  const [token, setToken] = useState('')
  const [theme, choose] = useState(savedTheme)
  const [terminals, setTerminals] = useState<{ id: string; name: string }[]>()
  const [terminal, chooseTerminal] = useState(savedTerminal)
  useEffect(() => { TerminalApps().then(t => setTerminals(t ?? []), () => setTerminals([])) }, [])
  // The one that opens: the chosen one, or the default if it is gone.
  const opens = terminals?.find(t => t.id === terminal) ?? terminals?.[0]
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>Settings</h2>
          <div className="sub">jm {snap.version} · {snap.os} · <span className="mono">{snap.home}</span></div>
        </div>
      </div>
      <section>
        <h3>Appearance</h3>
        <div className="row" role="radiogroup" aria-label="Appearance">
          {THEMES.map(t => (
            <label key={t.value} className="check inline">
              <input type="radio" name="theme" value={t.value} checked={theme === t.value}
                onChange={() => { setTheme(t.value); choose(t.value) }} />
              {t.label}
            </label>
          ))}
        </div>
      </section>
      <section>
        <h3>Terminal</h3>
        <p className="dim">The app that Open in Terminal on a session's page uses.</p>
        <div className="row" role="radiogroup" aria-label="Terminal">
          {terminals?.map(t => (
            <label key={t.id} className="check inline">
              <input type="radio" name="terminal" value={t.id} checked={t === opens}
                onChange={() => { setTerminal(t.id); chooseTerminal(t.id) }} />
              {t.name}
            </label>
          ))}
          {terminals && !terminals.length ? <span className="dim">No terminal app found.</span> : null}
        </div>
      </section>
      <AgentsSection agents={snap.agents} />
      <section>
        <h3>Agent tools and approvals</h3>
        <p className="dim">Agents in sandboxes reach jm through this server to ask for repos. Their requests wait under Requests.</p>
        <div className="row">
          <Dot state={snap.mcp.running ? 'run' : 'off'} />
          {snap.mcp.running ? <>Served by {snap.mcp.owner}{snap.mcp.port ? ` on port ${snap.mcp.port}` : ''}</> : 'Not running: agents cannot ask for repos.'}
          {snap.mcp.owner === 'this app'
            ? <Btn small onClick={() => run(() => api.stopMCP())}>Stop</Btn>
            : !snap.mcp.running ? <Btn small kind="primary" onClick={() => run(() => api.startMCP(0))}>Start</Btn> : null}
        </div>
        {snap.mcp.error ? <div className="error-text">{snap.mcp.error}</div> : null}
      </section>
      <section>
        <h3>Claude</h3>
        <p className="dim">{snap.claude_token
          ? 'Claude starts signed in inside every sandbox. To use another token, delete this one first.'
          : <>Without a token, Claude asks you to sign in inside each sandbox. Run <code>claude setup-token</code> in a terminal and paste the result here.</>}</p>
        {snap.claude_token ? (
          <div className="row">
            <Dot state="run" /> Token is set
            <Btn small kind="danger" onClick={async () => {
              if (await confirmAction('Delete the Claude token? Claude will ask you to sign in inside each sandbox until you add a new one.', 'Delete')) {
                run(() => api.removeClaudeToken(), 'token deleted')
              }
            }}>Delete</Btn>
          </div>
        ) : (
          <div className="row">
            <Dot state="off" /> No token
            <input type="password" aria-label="Claude token" placeholder="sk-ant-oat01-…" value={token} onChange={e => setToken(e.target.value)} />
            <Btn small kind="primary" disabled={!token.trim()} onClick={async () => {
              if (await run(() => api.setClaudeToken(token), 'token saved')) setToken('')
            }}>Save token</Btn>
          </div>
        )}
      </section>
    </div>
  )
}
