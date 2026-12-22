import { useCallback, useEffect, useRef, useState } from 'react'
import { Hosts } from '../wailsjs/go/main/App'
import { api, errText } from './api'
import { ApprovalsPane } from './Approvals'
import { CreateWorkspace } from './CreateWorkspace'
import { ContextForm, ContextPane, blankContext } from './panes/ContextPane'
import { HostDialog, HostPane } from './panes/HostPane'
import { SessionPane } from './panes/SessionPane'
import { WorkspacePane } from './panes/WorkspacePane'
import { HostState, Sidebar } from './Sidebar'
import type { HostView, Request, Selection } from './types'
import { Empty, Modal, NoticeProvider } from './ui'

const POLL_MS = 3000

export default function App() {
  const [hosts, setHosts] = useState<HostView[]>([{ name: 'local', local: true, connected: true }])
  const [states, setStates] = useState<Record<string, HostState>>({})
  const [open, setOpen] = useState<Record<string, boolean>>(() => {
    try { return JSON.parse(localStorage.getItem('jm.open') ?? '{}') } catch { return {} }
  })
  const [sel, setSel] = useState<Selection>(() => {
    try { return JSON.parse(localStorage.getItem('jm.sel') ?? '') } catch { return { kind: 'host', host: 'local' } }
  })
  const [dialog, setDialog] = useState<null | { kind: 'host' } | { kind: 'ws' | 'ctx'; host: string }>(null)
  const inflight = useRef<Record<string, boolean>>({})
  const openRef = useRef(open)
  openRef.current = open

  useEffect(() => { localStorage.setItem('jm.open', JSON.stringify(open)) }, [open])
  useEffect(() => { localStorage.setItem('jm.sel', JSON.stringify(sel)) }, [sel])

  const loadHost = useCallback(async (name: string) => {
    if (inflight.current[name]) return
    inflight.current[name] = true
    setStates(s => ({ ...s, [name]: { ...s[name], loading: true, error: s[name]?.error ?? '' } }))
    try {
      const snap = await api(name).snapshot()
      setStates(s => ({ ...s, [name]: { snap, error: '', loading: false } }))
    } catch (e) {
      setStates(s => ({ ...s, [name]: { ...s[name], error: errText(e), loading: false } }))
    } finally {
      inflight.current[name] = false
    }
  }, [])

  // refresh reloads the host list and every host that is open in the sidebar
  // (or selected); remote hosts are only contacted when shown.
  const selRef = useRef(sel)
  selRef.current = sel
  const refresh = useCallback(async () => {
    let hs: HostView[] = []
    try { hs = await Hosts() } catch { return }
    setHosts(hs)
    const s = selRef.current
    const shown = new Set(hs.filter(h => openRef.current[h.name] ?? h.local).map(h => h.name))
    if (s.kind !== 'approvals' && s.kind !== 'none') shown.add(s.host)
    if (s.kind === 'approvals') hs.forEach(h => { if (h.local || h.connected) shown.add(h.name) })
    shown.forEach(n => { if (hs.some(h => h.name === n)) loadHost(n) })
  }, [loadHost])

  useEffect(() => {
    refresh()
    const t = setInterval(refresh, POLL_MS)
    return () => clearInterval(t)
  }, [refresh])

  const toggle = (key: string) => {
    setOpen(o => {
      const host = hosts.find(h => h.name === key)
      const cur = o[key] ?? (host ? host.local : true)
      return { ...o, [key]: !cur }
    })
    setTimeout(refresh, 0)
  }
  const select = (s: Selection) => { setSel(s); setTimeout(refresh, 0) }

  const allRequests: { host: string; r: Request }[] = []
  for (const h of hosts) for (const r of states[h.name]?.snap?.requests ?? []) allRequests.push({ host: h.name, r })
  const localMCP = states['local']?.snap?.mcp
  const mcpNote = localMCP && !localMCP.running ? 'The agent tool server is not running on this machine: agents cannot ask for repos. Start it under This machine.' : ''

  useEffect(() => {
    document.title = allRequests.length ? `jm (${allRequests.length})` : 'jm'
  }, [allRequests.length])

  const pane = () => {
    if (sel.kind === 'approvals') return <ApprovalsPane all={allRequests} after={refresh} mcpNote={mcpNote} />
    if (sel.kind === 'none') return <Empty>Pick something on the left.</Empty>
    const host = hosts.find(h => h.name === sel.host)
    const st = states[sel.host]
    if (!host) return <Empty>Host {sel.host} is gone.</Empty>
    if (sel.kind === 'host') return <HostPane host={host} snap={st?.snap} error={st?.error ?? ''} refresh={refresh} onGone={() => select({ kind: 'host', host: 'local' })} />
    const snap = st?.snap
    if (!snap) return <Empty>{st?.error ? st.error : 'Loading…'}</Empty>
    const back = () => select({ kind: 'host', host: sel.host })
    if (sel.kind === 'ctx') {
      const c = (snap.contexts ?? []).find(x => x.name === sel.name)
      return c ? <ContextPane host={sel.host} ctx={c} workspaces={snap.workspaces ?? []} refresh={refresh} onGone={back} />
        : <Empty>Context {sel.name} is gone.</Empty>
    }
    const w = (snap.workspaces ?? []).find(x => x.name === (sel.kind === 'ws' ? sel.name : sel.ws))
    if (!w) return <Empty>Workspace {sel.kind === 'ws' ? sel.name : sel.ws} is gone.</Empty>
    if (sel.kind === 'ws') {
      return <WorkspacePane host={sel.host} ws={w} contexts={snap.contexts ?? []} refresh={refresh} onGone={back}
        requests={(snap.requests ?? []).filter(r => r.ws === w.name)}
        openSession={n => select({ kind: 'session', host: sel.host, ws: w.name, name: n })} />
    }
    return <SessionPane host={sel.host} ws={w} name={sel.name} session={(w.sessions ?? []).find(s => s.name === sel.name)}
      onGone={() => select({ kind: 'ws', host: sel.host, name: w.name })} />
  }

  return (
    <NoticeProvider after={refresh}>
      <div className="app">
        <Sidebar hosts={hosts} states={states} open={open} toggle={toggle} sel={sel} select={select}
          pending={allRequests.length}
          onAddHost={() => setDialog({ kind: 'host' })}
          onNewWS={h => setDialog({ kind: 'ws', host: h })}
          onNewCtx={h => setDialog({ kind: 'ctx', host: h })} />
        <main className="main">{pane()}</main>
      </div>
      {dialog?.kind === 'host' ? (
        <HostDialog onClose={() => setDialog(null)} onDone={n => {
          setDialog(null)
          setOpen(o => ({ ...o, [n]: true }))
          select({ kind: 'host', host: n })
        }} />
      ) : null}
      {dialog?.kind === 'ws' && states[dialog.host]?.snap ? (
        <CreateWorkspace host={dialog.host} snap={states[dialog.host]!.snap!} onClose={() => setDialog(null)}
          onDone={n => { const h = dialog.host; setDialog(null); select({ kind: 'ws', host: h, name: n }) }} />
      ) : null}
      {dialog?.kind === 'ctx' ? (
        <Modal title="New context" wide onClose={() => setDialog(null)}>
          <ContextForm initial={blankContext()} create host={dialog.host} onCancel={() => setDialog(null)}
            onSaved={n => { const h = dialog.host; setDialog(null); select({ kind: 'ctx', host: h, name: n }) }} />
        </Modal>
      ) : null}
    </NoticeProvider>
  )
}
