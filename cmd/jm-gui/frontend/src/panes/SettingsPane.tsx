import { useState } from 'react'
import { api } from '../api'
import { AgentsSection } from '../Agents'
import { savedTheme, setTheme, THEMES } from '../theme'
import type { Snapshot } from '../types'
import { Btn, Dot, useNotices } from '../ui'

// SettingsPane is what all workspaces share: the app's colors, the agent tool
// server, the Claude token and the activity log.
export function SettingsPane(props: { snap: Snapshot }) {
  const { snap } = props
  const { run } = useNotices()
  const [token, setToken] = useState('')
  const [theme, choose] = useState(savedTheme)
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
          ? 'A claude setup-token is stored; claude in sandboxes starts signed in with it.'
          : 'No claude token: claude asks you to sign in inside each sandbox. Create one with claude setup-token and paste it here.'}</p>
        <div className="row">
          <input type="password" placeholder="sk-ant-oat01-…" value={token} onChange={e => setToken(e.target.value)} />
          <Btn small kind="primary" disabled={!token.trim()} onClick={() => run(() => api.setClaudeToken(token), 'token saved').then(() => setToken(''))}>Save token</Btn>
          {snap.claude_token ? <Btn small kind="danger" onClick={() => run(() => api.removeClaudeToken(), 'token removed')}>Remove</Btn> : null}
        </div>
      </section>
      <section>
        <h3>Activity</h3>
        <pre className="log">{(snap.log ?? []).slice().reverse().join('\n') || 'Nothing yet.'}</pre>
      </section>
    </div>
  )
}
