import { useCallback, useEffect, useRef, useState } from 'react'
import { api, errText } from './api'
import { ApprovalsPane } from './Approvals'
import { RulesForm } from './Rules'
import { AddRepos, CreateFeature } from './CreateFeature'
import { CreateWorkspace, EditWorkspace } from './CreateWorkspace'
import { Breadcrumbs, crumbsOf, sameSel, savedSelection } from './nav'
import { ContextForm, ContextPane, blankContext } from './panes/ContextPane'
import { DiffPane, FeaturePane, PushPane } from './panes/FeaturePane'
import { ContextsPane, WorkspacesPane } from './panes/ListPanes'
import { ImageForm, KitPane } from './panes/ImagePane'
import { ManagerPane, ManagersPane, NewManager } from './panes/ManagerPane'
import { LaneForm, ProjectForm, ProjectPane, ProjectsPane, StartTask, TaskForm, TaskPane } from './panes/ProjectPanes'
import { NewSession, NewWindow, SessionPane } from './panes/SessionPane'
import { SandboxesPane } from './panes/SandboxesPane'
import { SettingsPane } from './panes/SettingsPane'
import { WorkspacePane } from './panes/WorkspacePane'
import { Sidebar } from './Sidebar'
import type { Selection, Snapshot } from './types'
import { Empty, NoticeList, NoticeProvider, useNotices } from './ui'

const POLL_MS = 3000

export default function App() {
  const [snap, setSnap] = useState<Snapshot>()
  const [error, setError] = useState('')
  const [open, setOpen] = useState<Record<string, boolean>>(() => {
    try { return JSON.parse(localStorage.getItem('jm.open') ?? '{}') } catch { return {} }
  })
  const [sel, select] = useState<Selection>(savedSelection)

  useEffect(() => { localStorage.setItem('jm.open', JSON.stringify(open)) }, [open])
  useEffect(() => { localStorage.setItem('jm.sel', JSON.stringify(sel)) }, [sel])

  // refresh loads the state, one load at a time.
  const loading = useRef<Promise<void> | null>(null)
  const refresh = useCallback((): Promise<void> => {
    loading.current ??= (async () => {
      try {
        setSnap(await api.snapshot())
        setError('')
      } catch (e) {
        setError(errText(e))
      }
    })().finally(() => { loading.current = null })
    return loading.current
  }, [])
  useEffect(() => {
    refresh()
    const t = setInterval(refresh, POLL_MS)
    return () => clearInterval(t)
  }, [refresh])

  // leave goes from this page to the next once the new state is loaded, unless
  // the user went elsewhere meanwhile (creating a feature takes a minute).
  const leave = async (next: Selection) => {
    await loading.current
    await refresh()
    select(cur => sameSel(cur, sel) ? next : cur)
  }

  const workspaces = snap?.workspaces ?? []
  const contexts = snap?.contexts ?? []
  const requests = snap?.requests ?? []
  const managers = snap?.managers ?? []
  const projects = snap?.projects ?? []
  // linked are the contexts of a workspace.
  const linked = (ws: string) => contexts.filter(c => c.workspaces?.includes(ws))
  const findFeature = (name: string) => workspaces.flatMap(w => w.features ?? []).find(f => f.name === name)

  useEffect(() => {
    document.title = requests.length ? `jm (${requests.length})` : 'jm'
  }, [requests.length])

  const page = () => {
    if (!snap) return <Empty>{error || 'Loading…'}</Empty>
    switch (sel.kind) {
      case 'workspaces':
        return <WorkspacesPane workspaces={workspaces} open={name => select({ kind: 'ws', name })} create={() => select({ kind: 'ws-new' })} />
      case 'ws-new':
        return <CreateWorkspace contexts={contexts} onCancel={() => select({ kind: 'workspaces' })} onDone={name => leave({ kind: 'ws', name })} />
      case 'contexts':
        return <ContextsPane contexts={contexts} open={name => select({ kind: 'ctx', name })} create={() => select({ kind: 'ctx-new' })} />
      case 'ctx-new':
        return <ContextForm initial={blankContext()} create onCancel={() => select({ kind: 'contexts' })} onSaved={name => leave({ kind: 'ctx', name })} />
      case 'approvals':
        return <ApprovalsPane requests={requests} after={refresh}
          mcpNote={snap.mcp.running ? '' : 'The agent tool server is not running: agents cannot ask for repos. Start it in Settings.'} />
      case 'sandboxes':
        return <SandboxesPane features={workspaces.flatMap(w => w.features ?? [])} openFeature={name => select({ kind: 'feature', name })} />
      case 'kit':
        return <KitPane images={snap.images ?? []} stock={snap.stock_agents} open={name => select({ kind: 'image', name })} create={() => select({ kind: 'image-new' })} />
      case 'image':
      case 'image-new': {
        const initial = sel.kind === 'image' ? (snap.images ?? []).find(i => i.name === sel.name) : undefined
        if (sel.kind === 'image' && !initial) return <Empty>Image {sel.name} is gone.</Empty>
        return <ImageForm initial={initial} stock={snap.stock_agents} onCancel={() => select({ kind: 'kit' })} onDone={() => leave({ kind: 'kit' })} />
      }
      case 'managers':
        return <ManagersPane managers={managers} open={name => select({ kind: 'manager', name })} create={() => select({ kind: 'manager-new' })} />
      case 'manager-new':
        return <NewManager existing={managers.map(m => m.name)} onCancel={() => select({ kind: 'managers' })} onDone={name => leave({ kind: 'manager', name })} />
      case 'manager': {
        const m = managers.find(x => x.name === sel.name)
        if (!m) return <Empty>Agent {sel.name} is gone.</Empty>
        return <ManagerPane manager={m} refresh={refresh} onGone={() => leave({ kind: 'managers' })} />
      }
      case 'projects':
        return <ProjectsPane projects={projects} open={name => select({ kind: 'project', name })} create={() => select({ kind: 'project-new' })} />
      case 'project-new':
        return <ProjectForm workspaces={workspaces} onCancel={() => select({ kind: 'projects' })} onDone={name => leave({ kind: 'project', name })} />
      case 'project':
      case 'project-edit':
      case 'lane-new':
      case 'lane-edit':
      case 'task-new':
      case 'task':
      case 'task-edit':
      case 'task-start': {
        const name = 'project' in sel ? sel.project : sel.name
        const p = projects.find(x => x.name === name)
        if (!p) return <Empty>Project {name} is gone.</Empty>
        const board: Selection = { kind: 'project', name }
        const features = workspaces.flatMap(w => w.features ?? [])
        const back = () => select(board), done = () => leave(board)
        switch (sel.kind) {
          case 'project-edit': return <ProjectForm project={p} workspaces={workspaces} onCancel={back} onDone={done} />
          case 'lane-new': return <LaneForm project={name} onCancel={back} onDone={done} />
          case 'project': return <ProjectPane project={p} features={features} edit={() => select({ kind: 'project-edit', name })}
            newLane={() => select({ kind: 'lane-new', name })} onGone={() => leave({ kind: 'projects' })} links={{
              openTask: t => select({ kind: 'task', project: name, id: t.id }),
              openSession: t => select({ kind: 'session', feature: t.feature, name: t.session }),
              newTask: s => select({ kind: 'task-new', project: name, lane: s.id }),
              editLane: s => select({ kind: 'lane-edit', project: name, lane: s.id }),
            }} />
          case 'lane-edit':
          case 'task-new': {
            const lane = p.swimlanes.find(s => s.id === sel.lane)
            if (!lane) return <Empty>The swimlane is gone.</Empty>
            return sel.kind === 'lane-edit' ? <LaneForm project={name} lane={lane} onCancel={back} onDone={done} />
              : <TaskForm project={p} lane={lane} features={features} onCancel={back} onDone={done} />
          }
        }
        const lane = p.swimlanes.find(s => s.tasks.some(t => t.id === sel.id))
        const task = lane?.tasks.find(t => t.id === sel.id)
        if (!lane || !task) return <Empty>Task {sel.id} is gone.</Empty>
        const ref = { project: name, id: task.id }
        const toTask: Selection = { kind: 'task', ...ref }
        if (sel.kind === 'task-edit') return <TaskForm project={p} lane={lane} task={task} features={features} onCancel={() => select(toTask)} onDone={() => leave(toTask)} />
        if (sel.kind === 'task-start') return <StartTask project={p} lane={lane} task={task} features={features} agents={snap.agents} onCancel={() => select(toTask)}
          onDone={(feature, session) => leave({ kind: 'session', feature, name: session })} />
        return <TaskPane task={task} lane={lane} feature={features.find(f => f.name === task.feature)} anyFeature={features.length > 0}
          edit={() => select({ kind: 'task-edit', ...ref })} start={() => select({ kind: 'task-start', ...ref })}
          newFeature={() => select({ kind: 'feature-new', ws: p.workspace, task: ref })}
          openFeature={() => select({ kind: 'feature', name: task.feature })} openSession={() => select({ kind: 'session', feature: task.feature, name: task.session })}
          onGone={done} />
      }
      case 'settings':
        return <SettingsPane snap={snap} />
      case 'ctx':
      case 'ctx-edit':
      case 'ctx-rules': {
        const c = contexts.find(x => x.name === sel.name)
        if (!c) return <Empty>Context {sel.name} is gone.</Empty>
        const back: Selection = { kind: 'ctx', name: c.name }
        if (sel.kind === 'ctx-rules') {
          return <RulesForm name={c.name} rules={c.rules} scope="They hold in every workspace this context is linked to."
            save={r => api.setContextRules(c.name, r)} onCancel={() => select(back)} onDone={() => leave(back)} />
        }
        return sel.kind === 'ctx'
          ? <ContextPane ctx={c} edit={() => select({ kind: 'ctx-edit', name: c.name })} editRules={() => select({ kind: 'ctx-rules', name: c.name })} onGone={() => leave({ kind: 'contexts' })} />
          : <ContextForm initial={c.settings} create={false} onCancel={() => select(back)} onSaved={() => leave(back)} />
      }
      case 'ws':
      case 'ws-edit':
      case 'ws-rules':
      case 'feature-new': {
        const name = sel.kind === 'feature-new' ? sel.ws : sel.name
        const w = workspaces.find(x => x.name === name)
        if (!w) return <Empty>Workspace {name} is gone.</Empty>
        const back: Selection = { kind: 'ws', name }
        if (sel.kind === 'ws-edit') return <EditWorkspace ws={w} contexts={contexts} onCancel={() => select(back)} onDone={() => leave(back)} />
        if (sel.kind === 'ws-rules') return <RulesForm name={w.name} rules={w.rules} scope="The rules of its contexts hold too."
          save={r => api.setRules(w.name, r)} onCancel={() => select(back)} onDone={() => leave(back)} />
        if (sel.kind === 'feature-new') {
          const ref = sel.task
          const task = ref && projects.flatMap(p => p.swimlanes).flatMap(s => s.tasks).find(t => t.id === ref.id)
          if (ref && !task) return <Empty>Task {ref.id} is gone.</Empty>
          return <CreateFeature ws={name} task={task} agents={snap.agents} images={snap.images ?? []} stock={snap.stock_agents} contexts={linked(name)}
            onCancel={() => select(ref ? { kind: 'task', ...ref } : back)}
            onDone={(n, session) => leave(session ? { kind: 'session', feature: n, name: session } : ref ? { kind: 'task', ...ref } : { kind: 'feature', name: n })} />
        }
        return <WorkspacePane ws={w} onGone={() => leave({ kind: 'workspaces' })}
          edit={() => select({ kind: 'ws-edit', name })}
          editRules={() => select({ kind: 'ws-rules', name })}
          newFeature={() => select({ kind: 'feature-new', ws: name })}
          openFeature={n => select({ kind: 'feature', name: n })} />
      }
    }
    const name = sel.kind === 'feature' ? sel.name : sel.feature
    const f = findFeature(name)
    if (!f) return <Empty>Feature {name} is gone.</Empty>
    const back: Selection = { kind: 'feature', name }
    switch (sel.kind) {
      case 'feature':
        return <FeaturePane feature={f} refresh={refresh} requests={requests.filter(r => r.feature === name)}
          addRepos={() => select({ kind: 'repo-add', feature: name })} newSession={() => select({ kind: 'session-new', feature: name })} openSession={n => select({ kind: 'session', feature: name, name: n })}
          push={repos => select({ kind: 'push', feature: name, repos })} diff={() => select({ kind: 'diff', feature: name })}
          onGone={() => leave({ kind: 'ws', name: f.workspace })} />
      case 'repo-add':
        return <AddRepos feature={name} have={(f.repos ?? []).map(r => r.source)} contexts={linked(f.workspace)}
          onCancel={() => select(back)} onDone={() => leave(back)} />
      case 'push':
        return <PushPane feature={name} running={f.state === 'running'} after={refresh} onCancel={() => select(back)}
          repos={(f.repos ?? []).filter(r => r.mode === 'write' && (!sel.repos.length || sel.repos.includes(r.name)))} />
      case 'diff':
        return <DiffPane feature={name} />
      case 'session-new':
        return <NewSession feature={name} sandbox={f.agent} agents={snap.agents} existing={(f.sessions ?? []).map(s => s.name)} onCancel={() => select(back)}
          onDone={n => leave({ kind: 'session', feature: name, name: n })} />
      case 'window-new': {
        const session: Selection = { kind: 'session', feature: name, name: sel.session }
        return <NewWindow feature={name} sandbox={f.agent} agents={snap.agents} session={sel.session} onCancel={() => select(session)} onDone={() => leave(session)} />
      }
      case 'session':
        return <SessionPane feature={f} name={sel.name} session={(f.sessions ?? []).find(s => s.name === sel.name)}
          newWindow={() => select({ kind: 'window-new', feature: name, session: sel.name })} onGone={() => leave(back)} />
    }
  }

  return (
    <NoticeProvider after={refresh}>
      <div className="app">
        <Sidebar snap={snap} open={open} toggle={key => setOpen(o => ({ ...o, [key]: !(o[key] ?? true) }))} sel={sel} select={select} />
        <main className="main">
          <Breadcrumbs crumbs={crumbsOf(sel, n => findFeature(n)?.workspace)} select={select} />
          {snap && error ? <div className="banner error">{error}</div> : null}
          <Page key={JSON.stringify(sel)}>{page()}</Page>
          <Warnings list={snap?.warnings ?? []} />
          <NoticeList />
        </main>
      </div>
    </NoticeProvider>
  )
}

// Page is keyed by the selection, so every page starts fresh.
function Page({ children }: { children: React.ReactNode }) {
  return <>{children}</>
}

// Warnings shows each new warning of jm once, as a message.
function Warnings({ list }: { list: { id: number; text: string }[] }) {
  const { notify } = useNotices()
  const seen = useRef(0)
  useEffect(() => {
    for (const w of list) {
      if (w.id <= seen.current) continue
      seen.current = w.id
      notify(w.text, true)
    }
  }, [list, notify])
  return null
}
