import { useRef, useState } from 'react'
import { CommandField, firstCommand } from '../Agents'
import { age, api, splitArgs } from '../api'
import { Markdown } from '../Markdown'
import type { Agent, FeatureView, Project, Swimlane, Task, WorkspaceView } from '../types'
import { TASK_STATUSES } from '../types'
import { Btn, CreateBtn, Dot, Empty, Field, FormPage, Twisty, confirmAction, useNotices } from '../ui'

export const openLanes = (p: Project) => p.swimlanes.filter(s => !s.finished)
// waitingTasks are those whose agent needs the user.
export const waitingTasks = (p: Project) => openLanes(p).flatMap(s => s.tasks).filter(t => t.waiting)

const count = (n: number, what: string) => `${n} ${what}${n === 1 ? '' : 's'}`

export function ProjectsPane(props: { projects: Project[]; open: (name: string) => void; create: () => void }) {
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>Projects</h2><div className="sub">A project is a board of swimlanes and tasks. Agents work on the tasks in features and move them.</div></div>
      </div>
      {props.projects.length ? (
        <table>
          <thead><tr><th>NAME</th><th>WORKSPACE</th><th>SWIMLANES</th><th>TASKS</th><th>AGE</th></tr></thead>
          <tbody>
            {props.projects.map(p => (
              <tr key={p.name} className="click" onClick={() => props.open(p.name)}>
                <td><b>{p.name}</b>{waitingTasks(p).length ? <span className="badge" title="Agents wait for you">!</span> : null}</td>
                <td>{p.workspace}</td>
                <td>{openLanes(p).length}</td>
                <td>{openLanes(p).flatMap(s => s.tasks).length}</td>
                <td>{age(p.created)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <Empty>No projects yet.</Empty>}
      <CreateBtn onClick={props.create}>New project</CreateBtn>
    </div>
  )
}

// ProjectForm creates a project, or changes its default workspace.
export function ProjectForm(props: { project?: Project; workspaces: WorkspaceView[]; onCancel: () => void; onDone: (name: string) => void }) {
  const { project } = props
  const [name, setName] = useState(project?.name ?? '')
  const [ws, setWs] = useState(project?.workspace ?? props.workspaces[0]?.name ?? '')
  const { run } = useNotices()
  return (
    <FormPage title={project ? `Edit ${project.name}` : 'New project'}>
      {project ? null : (
        <Field label="Name" hint="Letters, digits and . _ - are allowed.">
          <input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="shop" />
        </Field>
      )}
      <Field label="Default workspace" hint={props.workspaces.length ? 'New features for its tasks are created there.' : 'There is no workspace yet. Create one first.'}>
        <select value={ws} onChange={e => setWs(e.target.value)}>
          {props.workspaces.map(w => <option key={w.name} value={w.name}>{w.name}</option>)}
        </select>
      </Field>
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim() || !ws} onClick={async () => {
          const n = name.trim()
          if (await run(() => project ? api.setProject(n, ws) : api.createProject(n, ws), project ? 'project saved' : `project ${n} created`)) props.onDone(n)
        }}>{project ? 'Save' : 'Create'}</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

// ---- the board

export interface BoardLinks {
  openTask: (t: Task) => void
  openSession: (t: Task) => void
  newTask: (lane: Swimlane) => void
  editLane: (lane: Swimlane) => void
}

// Ask is the ! of a task whose agent needs the user. It leads to the session.
function Ask(props: { task: Task; links: BoardLinks }) {
  const { task: t, links } = props
  if (!t.waiting) return null
  return (
    <button className="ask" title={t.question || 'The agent waits for you'} aria-label={`Answer task ${t.id}`}
      onClick={e => { e.stopPropagation(); t.session ? links.openSession(t) : links.openTask(t) }}>!</button>
  )
}

function Card(props: { task: Task; feature?: FeatureView; links: BoardLinks }) {
  const { task: t, feature: f } = props
  const session = f?.sessions?.find(s => s.name === t.session)
  return (
    <div className={'card' + (t.waiting ? ' waiting' : '')} draggable onClick={() => props.links.openTask(t)}
      onDragStart={e => { e.dataTransfer.setData('text/plain', String(t.id)); e.dataTransfer.effectAllowed = 'move' }}>
      <div className="card-title"><span>{t.title}</span><Ask task={t} links={props.links} /></div>
      <div className="card-info dim small">
        <span>#{t.id}</span>
        {t.feature ? <span className="card-feature" title={`Feature ${t.feature}`}>{session ? <Dot state={session.running ? 'run' : 'off'} /> : null}{t.feature}</span> : null}
      </div>
    </div>
  )
}

function Lane(props: { lane: Swimlane; features: FeatureView[]; links: BoardLinks }) {
  const { lane, links } = props
  const { run } = useNotices()
  const [open, setOpen] = useState(!lane.finished) // the tasks
  const [described, setDescribed] = useState(false)
  const [over, setOver] = useState('')
  const left = lane.tasks.filter(t => t.status !== 'done').length
  const finish = async () => {
    if (left && !await confirmAction(`Finish ${lane.title}? ${count(left, 'task')} ${left === 1 ? 'is' : 'are'} not done.`, 'Finish')) return
    await run(() => api.setSwimlane(lane.id, { finished: true }), 'swimlane finished')
  }
  const drop = (id: number, status: string) => {
    if (id) run(() => api.setTask(id, { status, swimlane: lane.id }))
  }
  return (
    <div className={'lane' + (lane.finished ? ' finished' : '')}>
      <div className="lane-head">
        <Twisty open={open} label={lane.title} toggle={() => setOpen(o => !o)} />
        <span className="lane-title" onClick={() => setOpen(o => !o)}>{lane.title}</span>
        <span className="dim small">{lane.tasks.length - left}/{lane.tasks.length} done</span>
        {lane.description ? <button className="link" onClick={() => { setDescribed(d => open ? !d : true); setOpen(true) }}>{described && open ? 'Hide description' : 'Description'}</button> : null}
        <span className="lane-actions">
          <Btn small onClick={() => links.editLane(lane)}>Edit</Btn>
          {lane.finished
            ? <Btn small onClick={() => run(() => api.setSwimlane(lane.id, { finished: false }), 'swimlane reopened')}>Reopen</Btn>
            : <Btn small onClick={finish}>Finish</Btn>}
          <Btn small kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete swimlane ${lane.title} with ${count(lane.tasks.length, 'task')}? Features stay.`, 'Delete')) return
            await run(() => api.deleteSwimlane(lane.id), 'swimlane deleted')
          }}>Delete</Btn>
        </span>
      </div>
      {open && described && lane.description ? <Markdown text={lane.description} /> : null}
      {open ? (
        <div className="cells">
          {TASK_STATUSES.map(status => (
            <div key={status} data-status={status} className={'cell' + (over === status ? ' over' : '')}
              onDragOver={e => { e.preventDefault(); setOver(status) }} onDragLeave={() => setOver('')}
              onDrop={e => { e.preventDefault(); setOver(''); drop(Number(e.dataTransfer.getData('text/plain')), status) }}>
              {lane.tasks.filter(t => t.status === status).map(t => <Card key={t.id} task={t} feature={props.features.find(f => f.name === t.feature)} links={links} />)}
              {status === TASK_STATUSES[0] && !lane.finished ? <Btn small title={`New task in ${lane.title}`} onClick={() => links.newTask(lane)}>+ New task</Btn> : null}
            </div>
          ))}
        </div>
      ) : null}
    </div>
  )
}

export function ProjectPane(props: { project: Project; features: FeatureView[]; links: BoardLinks; edit: () => void; newLane: () => void; onGone: () => void }) {
  const { project: p } = props
  const { run } = useNotices()
  const open = openLanes(p)
  const finished = p.swimlanes.filter(s => s.finished)
  const lane = (s: Swimlane) => <Lane key={`${s.id}/${s.finished}`} lane={s} features={props.features} links={props.links} />
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>{p.name}</h2><div className="sub">project · workspace {p.workspace} · {count(open.length, 'open swimlane')}</div></div>
        <div className="actions">
          <Btn onClick={props.edit}>Edit</Btn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete project ${p.name} with all its swimlanes and tasks? Features stay.`, 'Delete')) return
            if (await run(() => api.deleteProject(p.name), 'project deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>
      <div className="board">
        {open.length ? <div className="cells columns">{TASK_STATUSES.map(s => <div key={s}>{s}</div>)}</div> : null}
        {open.map(lane)}
      </div>
      {open.length ? null : <Empty>No open swimlanes. A swimlane is a larger piece of work; add its tasks to it.</Empty>}
      <CreateBtn onClick={props.newLane}>New swimlane</CreateBtn>
      {finished.length ? <section className="board finished-lanes"><h3>Finished</h3>{finished.map(lane)}</section> : null}
    </div>
  )
}

// ---- forms

// DescriptionField edits a Markdown text, typed or loaded from a file.
function DescriptionField(props: { value: string; onChange: (text: string) => void; hint: string }) {
  const file = useRef<HTMLInputElement>(null)
  const [preview, setPreview] = useState(false)
  return (
    <div className="field">
      <span className="label">Description</span>
      <span className="hint">{props.hint}</span>
      {preview ? <div className="results"><Markdown text={props.value} /></div>
        : <textarea aria-label="Description" rows={14} value={props.value} onChange={e => props.onChange(e.target.value)} />}
      <div className="row">
        <Btn small disabled={!props.value.trim()} onClick={() => setPreview(p => !p)}>{preview ? 'Write' : 'Preview'}</Btn>
        <Btn small title="Replaces the text above" onClick={() => file.current?.click()}>Load .md file…</Btn>
        <input ref={file} type="file" accept=".md,.markdown,.txt" hidden aria-label="Markdown file" onChange={async e => {
          const f = e.target.files?.[0]
          e.target.value = ''
          if (f) props.onChange(await f.text())
        }} />
      </div>
    </div>
  )
}

export function LaneForm(props: { project: string; lane?: Swimlane; onCancel: () => void; onDone: () => void }) {
  const { lane } = props
  const [title, setTitle] = useState(lane?.title ?? '')
  const [description, setDescription] = useState(lane?.description ?? '')
  const { run } = useNotices()
  return (
    <FormPage title={lane ? `Edit ${lane.title}` : `New swimlane in ${props.project}`}>
      <Field label="Title"><input autoFocus value={title} onChange={e => setTitle(e.target.value)} placeholder="Login with SSO" /></Field>
      <DescriptionField value={description} onChange={setDescription} hint="Markdown. Agents get it with each task of this swimlane." />
      <div className="form-actions">
        <Btn kind="primary" disabled={!title.trim()} onClick={async () => {
          if (await run(() => lane ? api.setSwimlane(lane.id, { title, description }) : api.createSwimlane(props.project, title, description),
            lane ? 'swimlane saved' : 'swimlane created')) props.onDone()
        }}>{lane ? 'Save' : 'Create'}</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

const featureOptions = (features: FeatureView[], ws: string) =>
  [...features.filter(f => f.workspace === ws), ...features.filter(f => f.workspace !== ws)]
    .map(f => <option key={f.name} value={f.name}>{f.workspace === ws ? f.name : `${f.name} (${f.workspace})`}</option>)

export function TaskForm(props: { project: Project; lane: Swimlane; task?: Task; features: FeatureView[]; onCancel: () => void; onDone: () => void }) {
  const { lane, task } = props
  const [title, setTitle] = useState(task?.title ?? '')
  const [description, setDescription] = useState(task?.description ?? '')
  const [feature, setFeature] = useState(task?.feature ?? '')
  const { run } = useNotices()
  return (
    <FormPage title={task ? `Edit task ${task.id}` : `New task in ${lane.title}`}>
      <Field label="Title"><input autoFocus value={title} onChange={e => setTitle(e.target.value)} placeholder="Add the login endpoint" /></Field>
      <DescriptionField value={description} onChange={setDescription} hint="Markdown. The agent that works on the task gets it." />
      {task ? (
        <Field label="Feature" hint="Its agents can move the task. Another feature ends the link to the session.">
          <select value={feature} onChange={e => setFeature(e.target.value)}>
            <option value="">None</option>
            {featureOptions(props.features, props.project.workspace)}
          </select>
        </Field>
      ) : null}
      <div className="form-actions">
        <Btn kind="primary" disabled={!title.trim()} onClick={async () => {
          if (await run(() => task ? api.setTask(task.id, { title, description, ...(feature === task.feature ? {} : { feature }) }) : api.createTask(lane.id, title, description),
            task ? 'task saved' : 'task created')) props.onDone()
        }}>{task ? 'Save' : 'Create'}</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

// ---- a task

export function TaskPane(props: {
  task: Task; lane: Swimlane; feature?: FeatureView; anyFeature: boolean
  edit: () => void; start: () => void; newFeature: () => void; openFeature: () => void; openSession: () => void; onGone: () => void
}) {
  const { task: t, feature: f } = props
  const { run } = useNotices()
  const session = f?.sessions?.find(s => s.name === t.session)
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>{t.title}</h2><div className="sub">task {t.id} · {props.lane.title}{age(t.created) ? ` · ${age(t.created)} old` : ''}</div></div>
        <div className="actions">
          <Btn onClick={props.edit}>Edit</Btn>
          <Btn kind="danger" onClick={async () => {
            if (!await confirmAction(`Delete task ${t.title}? Its feature stays.`, 'Delete')) return
            if (await run(() => api.deleteTask(t.id), 'task deleted')) props.onGone()
          }}>Delete</Btn>
        </div>
      </div>
      {t.waiting ? (
        <div className="banner task-asks">
          <div><b>The agent waits for you</b>{t.question ? <div className="question">{t.question}</div> : null}</div>
          <div className="actions">
            {session ? <Btn kind="primary" onClick={props.openSession}>Open session</Btn> : null}
            <Btn title="Take the ! away" onClick={() => run(() => api.setTask(t.id, { waiting: false }))}>Answered</Btn>
          </div>
        </div>
      ) : null}
      <section>
        <h3>Column</h3>
        <select aria-label="Column" value={t.status} onChange={e => { const status = e.target.value; run(() => api.setTask(t.id, { status })) }}>
          {TASK_STATUSES.map(s => <option key={s} value={s}>{s}</option>)}
        </select>
      </section>
      <section>
        <h3>Agent</h3>
        {f ? (
          <div className="row">Feature <button className="link" onClick={props.openFeature}>{f.name}</button>
            {session ? <>, session <button className="link" onClick={props.openSession}><Dot state={session.running ? 'run' : 'off'} /> {session.name}</button></> : null}
          </div>
        ) : <div className="dim">No agent has worked on it yet.</div>}
        <div className="create actions">
          <Btn kind={session ? 'plain' : 'primary'} disabled={!props.anyFeature} title={props.anyFeature ? 'In a new session of a feature' : 'No features yet; create one for this task'} onClick={props.start}>Start agent</Btn>
          <Btn kind={props.anyFeature ? 'plain' : 'primary'} title="With its own sandbox and branch" onClick={props.newFeature}>New feature</Btn>
        </div>
      </section>
      <section>
        <h3>Description</h3>
        {t.description ? <Markdown text={t.description} /> : <span className="dim">None. Edit the task to add one.</span>}
      </section>
    </div>
  )
}

// StartTask starts an agent on a task in a feature that exists.
export function StartTask(props: { project: Project; lane: Swimlane; task: Task; features: FeatureView[]; agents: Agent[]; onCancel: () => void; onDone: (feature: string, session: string) => void }) {
  const { task, features } = props
  // Tasks of a swimlane are often done in one feature.
  const guess = [task.feature, ...props.lane.tasks.map(t => t.feature), features.find(f => f.workspace === props.project.workspace)?.name, features[0]?.name]
    .find(n => n && features.some(f => f.name === n)) ?? ''
  const commandFor = (name: string) => firstCommand(props.agents, features.find(f => f.name === name)?.agent ?? '')
  const [feature, setFeature] = useState(guess)
  const [cmd, setCmd] = useState(() => commandFor(guess))
  const { run } = useNotices()
  return (
    <FormPage title={`Start an agent on ${task.title}`} intro="It gets the task, its swimlane and column as its first message, and moves the task while it works.">
      <Field label="Feature" hint="The agent works there, in a new session.">
        <select aria-label="Feature" value={feature} onChange={e => { setFeature(e.target.value); setCmd(commandFor(e.target.value)) }}>
          {featureOptions(features, props.project.workspace)}
        </select>
      </Field>
      <CommandField agents={props.agents} value={cmd} onChange={setCmd} />
      <div className="form-actions">
        <Btn kind="primary" disabled={!feature || !splitArgs(cmd).length} onClick={async () => {
          let session = ''
          if (await run(async () => { session = await api.startTask(task.id, feature, splitArgs(cmd)) })) props.onDone(feature, session)
        }}>Start</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
