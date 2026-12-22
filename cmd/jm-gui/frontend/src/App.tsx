import { useCallback, useEffect, useRef, useState } from 'react'
import { Hosts } from '../wailsjs/go/main/App'
import { api, errText } from './api'
import { ApprovalsPane } from './Approvals'
import { CreateFeature } from './CreateFeature'
import { CreateWorkspace } from './CreateWorkspace'
import { ContextForm, ContextPane, blankContext } from './panes/ContextPane'
import { FeaturePane } from './panes/FeaturePane'
import { HostDialog, HostPane } from './panes/HostPane'
import { SessionPane } from './panes/SessionPane'
import { WorkspacePane } from './panes/WorkspacePane'
import { HostState, Sidebar } from './Sidebar'
import type { HostView, Request, Selection } from './types'
import { Empty, Modal, NoticeProvider } from './ui'

const POLL_MS = 3000

// savedSelection drops a session remembered by a version without features.
function savedSelection(s: Selection): Selection {
  return s.kind === 'session' && !s.feature ? { kind: 'host', host: s.host } : s
}

export default function App() {
  const [hosts, setHosts] = useState<HostView[]>([{ name: 'local', local: true, connected: true }])
  const [states, setStates] = useState<Record<string, HostState>>({})
  const [open, setOpen] = useState<Record<string, boolean>>(() => {
    try { return JSON.parse(localStorage.getItem('jm.open') ?? '{}') } catch { return {} }
  })
  const [sel, setSel] = useState<Selection>(() => {
    try { return savedSelection(JSON.parse(localStorage.getItem('jm.sel') ?? '')) } catch { return { kind: 'host', host: 'local' } }
  })
  const [dialog, setDialog] = useState<null | { kind: 'host' } | { kind: 'ws' | 'ctx'; host: string } | { kind: 'feature'; host: string; ws: string }>(null)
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
    if (sel.kind === 'ws') {
      const w = (snap.workspaces ?? []).find(x => x.name === sel.name)
      return w ? <WorkspacePane host={sel.host} ws={w} contexts={snap.contexts ?? []} refresh={refresh} onGone={back}
        newFeature={() => setDialog({ kind: 'feature', host: sel.host, ws: w.name })}
        openFeature={n => select({ kind: 'feature', host: sel.host, name: n })} />
        : <Empty>Workspace {sel.name} is gone.</Empty>
    }
    const name = sel.kind === 'feature' ? sel.name : sel.feature
    const f = (snap.workspaces ?? []).flatMap(w => w.features ?? []).find(x => x.name === name)
    if (!f) return <Empty>Feature {name} is gone.</Empty>
    const openWorkspace = () => select({ kind: 'ws', host: sel.host, name: f.workspace })
    if (sel.kind === 'feature') {
      return <FeaturePane host={sel.host} feature={f} refresh={refresh} onGone={openWorkspace} openWorkspace={openWorkspace}
        requests={(snap.requests ?? []).filter(r => r.feature === f.name)}
        openSession={n => select({ kind: 'session', host: sel.host, feature: f.name, name: n })} />
    }
    return <SessionPane host={sel.host} feature={f} name={sel.name} session={(f.sessions ?? []).find(s => s.name === sel.name)}
      onGone={() => select({ kind: 'feature', host: sel.host, name: f.name })} />
  }

  return (
    <NoticeProvider after={refresh}>
      <div className="app">
        <Sidebar hosts={hosts} states={states} open={open} toggle={toggle} sel={sel} select={select}
          pending={allRequests.length}
          onAddHost={() => setDialog({ kind: 'host' })}
          onNewWS={h => setDialog({ kind: 'ws', host: h })}
          onNewFeature={(h, ws) => setDialog({ kind: 'feature', host: h, ws })}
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
      {dialog?.kind === 'feature' ? (
        <CreateFeature host={dialog.host} ws={dialog.ws}
          repos={states[dialog.host]?.snap?.workspaces?.find(w => w.name === dialog.ws)?.repos ?? []} onClose={() => setDialog(null)}
          onDone={n => { const h = dialog.host; setDialog(null); select({ kind: 'feature', host: h, name: n }) }} />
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
