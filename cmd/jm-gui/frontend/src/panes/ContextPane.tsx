import { useEffect, useMemo, useState } from 'react'
import { api } from '../api'
import { ListField, useList } from '../ListField'
import { ServerLine, ServersField, serverName } from '../Servers'
import type { CatalogRepo, Context, ContextView, WorkspaceView } from '../types'
import { Btn, Empty, Field, FormPage, confirmAction, useNotices } from '../ui'

export function blankContext(name = ''): Context {
  return { name, docs: [], servers: [], local: [], local_roots: [], auto_approve: [], policy: '', ssh_key: '', memory: '', cpus: 0 }
}

// ContextForm edits a context: its servers and its lists.
export function ContextForm(props: { initial: Context; create: boolean; onSaved: (name: string) => void; onCancel: () => void }) {
  const c0 = props.initial
  const [name, setName] = useState(c0.name)
  const [servers, setServers] = useState(c0.servers ?? [])
  const local = useList(c0.local)
  const roots = useList(c0.local_roots)
  const docs = useList(c0.docs)
  const { run } = useNotices()
  const save = async () => {
    const c: Context = {
      ...c0, // settings without a field here are kept
      name: name.trim(), servers: servers.filter(s => s.host.trim()), local: local.all(), local_roots: roots.all(), docs: docs.all(),
    }
    if (await run(() => api.saveContext(c, props.create), props.create ? 'context created' : 'context saved')) props.onSaved(c.name)
  }
  return (
    <FormPage title={props.create ? 'New context' : `Edit ${c0.name}`} intro="The repos and docs you offer to agents. Everything is optional but the name.">
      {props.create ? (
        <Field label="Name"><input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="org" /></Field>
      ) : null}
      <ServersField value={servers} onChange={setServers} />
      <ListField label="Local repos" hint="Git repos on this computer" placeholder="~/code/web" list={local} folders />
      <ListField label="Local folder with multiple repos" hint="Every git repo directly inside is offered" placeholder="~/code" list={roots} folders />
      <ListField label="Docs folders" hint="Read-only in the sandbox of every new feature" placeholder="~/acme-docs" list={docs} folders />
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim()} onClick={save}>{props.create ? 'Create' : 'Save'}</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}

// GROUPS are the lists of a context page, by item type.
const GROUPS: [type: string, title: string][] = [
  ['local', 'Local repos'], ['local-root', 'Local folder with multiple repos'], ['docs', 'Docs folders'],
]

export function ContextPane(props: { ctx: ContextView; workspaces: WorkspaceView[]; edit: () => void; onGone: () => void; refresh: () => void }) {
  const { ctx } = props
  const { run, notify } = useNotices()
  const [offered, setOffered] = useState<CatalogRepo[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [filter, setFilter] = useState('')
  const [target, setTarget] = useState('')
  const linkedWS = (ctx.workspaces ?? [])
  const servers = ctx.settings.servers ?? []
  const targets = props.workspaces.filter(w => linkedWS.includes(w.name)).flatMap(w => w.features ?? [])
  useEffect(() => { setOffered(null); setFilter(''); setTarget(targets[0]?.name ?? '') }, [ctx.name])
  const load = async (refresh: boolean) => {
    setLoading(true)
    try {
      const res = await api.contextRepos(ctx.name, refresh)
      setOffered(res.repos ?? [])
      for (const st of res.failed ?? []) {
        notify(`${st.host}: ${st.state === 'login' ? 'not logged in' : st.state === 'missing' ? `${st.tool} is not installed` : st.detail}`, true)
      }
    } catch (e) { notify(String(e), true) } finally { setLoading(false) }
  }
  const shown = useMemo(() => (offered ?? []).filter(r => r.source.toLowerCase().includes(filter.toLowerCase())).slice(0, 300), [offered, filter])
  const others = (ctx.items ?? []).filter(it => it.type !== 'workspace' && it.type !== 'server' && !GROUPS.some(([t]) => t === it.type))
  const inTarget = new Set((targets.find(f => f.name === target)?.repos ?? []).map(r => r.source))

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>{ctx.name}</h2><div className="sub">context · linked to {linkedWS.length ? linkedWS.join(', ') : 'no workspace'}</div></div>
        <div className="actions">
          <Btn onClick={props.edit}>Edit</Btn>
          <Btn kind="danger" disabled={linkedWS.length > 0} title={linkedWS.length ? 'Unlink it from its workspaces first' : ''}
            onClick={async () => {
              if (!await confirmAction(`Delete context ${ctx.name}?`, 'Delete')) return
              if (await run(() => api.deleteContext(ctx.name), 'context deleted')) props.onGone()
            }}>Delete</Btn>
        </div>
      </div>
      <section>
        <h3>Servers</h3>
        {servers.length ? <div className="list-box">{servers.map(s => <ServerLine key={serverName(s)} server={s} />)}</div> : <span className="dim">None</span>}
      </section>
      {GROUPS.map(([type, title]) => {
        const items = (ctx.items ?? []).filter(it => it.type === type)
        return (
          <section key={type}>
            <h3>{title}</h3>
            {items.length ? <div className="list-box">{items.map(it => <div key={it.address} className="list-item mono">{it.address}</div>)}</div>
              : <span className="dim">None</span>}
          </section>
        )
      })}
      {others.length ? (
        <section>
          <h3>Other settings</h3>
          <div className="list-box">{others.map((it, i) => <div key={i} className="list-item"><span className="mono">{it.address}</span><span className="dim">{it.type}</span></div>)}</div>
        </section>
      ) : null}
      <section>
        <div className="section-head">
          <h3>Repos it offers</h3>
          <div className="actions">
            <Btn small onClick={() => load(false)}>{offered ? 'Reload' : 'List repos'}</Btn>
            {servers.length ? <Btn small onClick={() => load(true)} title="Ask the servers again instead of using the list of the last hour">Refresh from servers</Btn> : null}
          </div>
        </div>
        {loading ? <div className="dim">Loading…</div> : null}
        {offered ? (
          <>
            <div className="row">
              <input placeholder="filter" value={filter} onChange={e => setFilter(e.target.value)} />
              {targets.length ? (
                <label className="inline">add to
                  <select value={target} onChange={e => setTarget(e.target.value)}>
                    {targets.map(f => <option key={f.name}>{f.name}</option>)}
                  </select>
                </label>
              ) : <span className="dim">Features of linked workspaces can use these repos.</span>}
            </div>
            <table>
              <tbody>
                {shown.map(r => (
                  <tr key={r.source}>
                    <td className="mono">{r.source}{r.archived ? <span className="dim"> (archived)</span> : null}</td>
                    <td className="dim">{(r.description ?? '').startsWith('local: ') ? '' : r.description}</td>
                    <td className="nowrap">{target ? <>
                      <button className="link" onClick={() => run(() => api.addRepo(target, r.source, '', false), `added to ${target}`).then(props.refresh)}>add</button>
                      {' · '}
                      <button className="link" onClick={() => run(() => api.addRepo(target, r.source, '', true), `added to ${target} read-only`).then(props.refresh)}>read-only</button>
                    </> : null}{inTarget.has(r.source) ? ' ✓' : ''}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {!shown.length ? <Empty>No repos match.</Empty> : null}
          </>
        ) : null}
      </section>
    </div>
  )
}
