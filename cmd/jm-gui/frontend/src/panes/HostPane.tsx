import { useState } from 'react'
import { Reconnect, RemoveHost, SaveHost } from '../../wailsjs/go/main/App'
import { api } from '../api'
import type { HostView, Snapshot } from '../types'
import { Btn, Dot, Field, Modal, confirmAction, useNotices } from '../ui'

export function HostPane(props: { host: HostView; snap: Snapshot | undefined; error: string; refresh: () => void; onGone: () => void }) {
  const { host, snap } = props
  const h = api(host.name)
  const { run } = useNotices()
  const [token, setToken] = useState('')
  const [edit, setEdit] = useState(false)
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>{host.local ? 'This machine' : host.name}</h2>
          <div className="sub">
            {host.local ? 'local' : <>ssh {host.ssh}{host.jm ? ` · jm ${host.jm}` : ''}</>}
            {snap ? ` · jm ${snap.version} · ${snap.os}` : ''}
          </div>
          <div className="sub mono">{snap?.home ?? host.home}</div>
        </div>
        {!host.local ? (
          <div className="actions">
            <Btn onClick={async () => { await Reconnect(host.name); props.refresh() }}>Reconnect</Btn>
            <Btn onClick={() => setEdit(true)}>Edit</Btn>
            <Btn kind="danger" onClick={async () => {
              if (!await confirmAction(`Remove host ${host.name} from this app? Nothing changes on the server.`, 'Remove')) return
              if (await run(() => RemoveHost(host.name), 'host removed')) props.onGone()
            }}>Remove</Btn>
          </div>
        ) : null}
      </div>
      {props.error ? <div className="banner error">{props.error}</div> : null}
      {snap ? (
        <>
          <section>
            <h3>Agent tools and approvals</h3>
            <p className="dim">Agents in sandboxes reach jm through this server to ask for repos. Requests wait for an answer here.</p>
            <div className="row">
              <Dot state={snap.mcp.running ? 'run' : 'off'} />
              {snap.mcp.running ? <>Served by {snap.mcp.owner}{snap.mcp.port ? ` on port ${snap.mcp.port}` : ''}</> : 'Not running: agents cannot ask for repos.'}
              {snap.mcp.owner === 'this app'
                ? <Btn small onClick={() => run(() => h.stopMCP())}>Stop</Btn>
                : !snap.mcp.running ? <Btn small kind="primary" onClick={() => run(() => h.startMCP(0))}>Start</Btn> : null}
            </div>
            {!host.local && snap.mcp.owner === 'this app' ? <p className="dim">It runs in this app's connection: it stops when the app closes. For a permanent one run jm mcp on the server.</p> : null}
            {snap.mcp.error ? <div className="error-text">{snap.mcp.error}</div> : null}
          </section>
          <section>
            <h3>Claude</h3>
            <p className="dim">{snap.claude_token
              ? 'A claude setup-token is stored; claude in sandboxes starts signed in with it.'
              : 'No claude token: claude asks you to sign in inside each sandbox. Create one with claude setup-token and paste it here.'}</p>
            <div className="row">
              <input type="password" placeholder="sk-ant-oat01-…" value={token} onChange={e => setToken(e.target.value)} />
              <Btn small kind="primary" disabled={!token.trim()} onClick={() => run(() => h.setClaudeToken(token), 'token saved').then(() => setToken(''))}>Save token</Btn>
              {snap.claude_token ? <Btn small kind="danger" onClick={() => run(() => h.removeClaudeToken(), 'token removed')}>Remove</Btn> : null}
            </div>
          </section>
          <section>
            <h3>Activity</h3>
            <pre className="log">{(snap.log ?? []).slice().reverse().join('\n') || 'Nothing yet.'}</pre>
          </section>
        </>
      ) : null}
      {edit ? <HostDialog initial={host} onClose={() => setEdit(false)} onDone={() => { setEdit(false); props.refresh() }} /> : null}
    </div>
  )
}

export function HostDialog(props: { initial?: HostView; onClose: () => void; onDone: (name: string) => void }) {
  const i = props.initial
  const [name, setName] = useState(i?.name ?? '')
  const [ssh, setSsh] = useState(i?.ssh ?? '')
  const [jmPath, setJm] = useState(i?.jm ?? '')
  const [home, setHome] = useState(i?.home ?? '')
  const { run } = useNotices()
  return (
    <Modal title={i ? `Edit ${i.name}` : 'Add a remote host'} onClose={props.onClose}>
      <p className="dim">A server with jm and sbx installed. ssh must log in without prompts (key in your ssh-agent, host key accepted once).</p>
      {!i ? <Field label="Name"><input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="box" /></Field> : null}
      <Field label="SSH destination" hint="user@server, or an alias from ~/.ssh/config">
        <input value={ssh} onChange={e => setSsh(e.target.value)} placeholder="me@box.example.com" />
      </Field>
      <Field label="jm on the server (optional)" hint="Default: jm on the login shell's PATH">
        <input value={jmPath} onChange={e => setJm(e.target.value)} placeholder="~/go/bin/jm" />
      </Field>
      <Field label="jm home on the server (optional)" hint="Default: the server's ~/.jalalarm">
        <input value={home} onChange={e => setHome(e.target.value)} />
      </Field>
      <div className="modal-actions">
        <Btn onClick={props.onClose}>Cancel</Btn>
        <Btn kind="primary" disabled={!name.trim() || !ssh.trim()} onClick={async () => {
          const n = name.trim()
          if (await run(() => SaveHost({ name: n, ssh: ssh.trim(), jm: jmPath.trim(), home: home.trim() }), i ? 'host saved' : 'host added')) props.onDone(n)
        }}>{i ? 'Save' : 'Add'}</Btn>
      </div>
    </Modal>
  )
}
