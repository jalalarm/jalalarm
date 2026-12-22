import { useEffect, useMemo, useState } from 'react'
import { api, lines } from '../api'
import type { CatalogRepo, Context, ContextView, RuleSpec, WorkspaceView } from '../types'
import { Btn, Empty, Field, confirmAction, useNotices } from '../ui'

const rulesText = (rs: RuleSpec[] | null) =>
  (rs ?? []).map(r => `${r.mode || 'write'}: ${(r.repos ?? []).join(', ')}`).join('\n')

function parseRules(text: string): RuleSpec[] {
  return lines(text).map(l => {
    const m = /^(write|read)\s*:\s*(.*)$/.exec(l)
    const mode = m ? m[1] : 'write'
    const repos = (m ? m[2] : l).split(/[,\s]+/).filter(Boolean)
    return { mode: mode === 'write' ? '' : mode, repos }
  }).filter(r => r.repos.length)
}

export function blankContext(name = ''): Context {
  return { name, docs: '', remote: '', local: [], local_roots: [], default_repos: [], auto_approve: [], policy: '', ssh_key: '', notify: '', memory: '', cpus: 0 }
}

// ContextForm edits every setting of a context.
export function ContextForm(props: { initial: Context; create: boolean; host: string; onSaved: (name: string) => void; onCancel?: () => void }) {
  const c0 = props.initial
  const [name, setName] = useState(c0.name)
  const [remote, setRemote] = useState(c0.remote)
  const [local, setLocal] = useState((c0.local ?? []).join('\n'))
  const [roots, setRoots] = useState((c0.local_roots ?? []).join('\n'))
  const [docs, setDocs] = useState(c0.docs)
  const [defaults, setDefaults] = useState((c0.default_repos ?? []).join('\n'))
  const [rules, setRules] = useState(rulesText(c0.auto_approve))
  const [policy, setPolicy] = useState(c0.policy)
  const [sshKey, setSshKey] = useState(c0.ssh_key)
  const [notifyURL, setNotifyURL] = useState(c0.notify)
  const [memory, setMemory] = useState(c0.memory)
  const [cpus, setCpus] = useState(c0.cpus ? String(c0.cpus) : '')
  const { run } = useNotices()
  const save = async () => {
    const c: Context = {
      name: name.trim(), remote: remote.trim(), local: lines(local), local_roots: lines(roots), docs: docs.trim(),
      default_repos: lines(defaults), auto_approve: parseRules(rules), policy, ssh_key: sshKey.trim(),
      notify: notifyURL.trim(), memory: memory.trim(), cpus: parseInt(cpus) || 0,
    }
    if (await run(() => api(props.host).saveContext(c, props.create), props.create ? 'context created' : 'context saved')) props.onSaved(c.name)
  }
  return (
    <div className="form">
      {props.create ? (
        <Field label="Name"><input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="org" /></Field>
      ) : null}
      <Field label="Remote" hint="Where agents' repo requests resolve: github:<org> or gitlab:<group>">
        <input value={remote} onChange={e => setRemote(e.target.value)} placeholder="github:acme" />
      </Field>
      <div className="grid2">
        <Field label="Local repos" hint="One git repo path per line; requested by folder name">
          <textarea rows={3} value={local} onChange={e => setLocal(e.target.value)} placeholder="~/code/web" />
        </Field>
        <Field label="Local roots" hint="Folders whose git subfolders can be requested">
          <textarea rows={3} value={roots} onChange={e => setRoots(e.target.value)} placeholder="~/code" />
        </Field>
      </div>
      <div className="grid2">
        <Field label="Default repos" hint="Full paths; added to every new workspace with this context">
          <textarea rows={2} value={defaults} onChange={e => setDefaults(e.target.value)} />
        </Field>
        <Field label="Auto-approve" hint="One rule per line: write: api, lib-* or read: *">
          <textarea rows={2} value={rules} onChange={e => setRules(e.target.value)} placeholder="read: *" />
        </Field>
      </div>
      <Field label="Docs folder" hint="Mounted read-only in the sandbox at /ctx/<name>">
        <input value={docs} onChange={e => setDocs(e.target.value)} />
      </Field>
      <Field label="Policy" hint="Guidance shown to agents with this context">
        <textarea rows={3} value={policy} onChange={e => setPolicy(e.target.value)} />
      </Field>
      <div className="grid3">
        <Field label="SSH key (host git)"><input value={sshKey} onChange={e => setSshKey(e.target.value)} placeholder="~/.ssh/id_ed25519" /></Field>
        <Field label="Memory"><input value={memory} onChange={e => setMemory(e.target.value)} placeholder="8g" /></Field>
        <Field label="CPUs"><input value={cpus} onChange={e => setCpus(e.target.value)} /></Field>
      </div>
      <Field label="Notify webhook" hint="Optional ntfy/Slack URL told about new requests">
        <input value={notifyURL} onChange={e => setNotifyURL(e.target.value)} />
      </Field>
      <div className="modal-actions">
        {props.onCancel ? <Btn onClick={props.onCancel}>Cancel</Btn> : null}
        <Btn kind="primary" disabled={!name.trim()} onClick={save}>{props.create ? 'Create' : 'Save'}</Btn>
      </div>
    </div>
  )
}

export function ContextPane(props: { host: string; ctx: ContextView; workspaces: WorkspaceView[]; onGone: () => void; refresh: () => void }) {
  const { host, ctx } = props
  const { run, notify } = useNotices()
  const [editing, setEditing] = useState(false)
  const [offered, setOffered] = useState<CatalogRepo[] | null>(null)
  const [loading, setLoading] = useState(false)
  const [filter, setFilter] = useState('')
  const [target, setTarget] = useState('')
  const linkedWS = (ctx.workspaces ?? [])
  useEffect(() => { setEditing(false); setOffered(null); setFilter(''); setTarget(linkedWS[0] ?? '') }, [host, ctx.name])
  const load = async (refresh: boolean) => {
    setLoading(true)
    try { setOffered(await api(host).contextRepos(ctx.name, refresh) ?? []) } catch (e) { notify(String(e), true) } finally { setLoading(false) }
  }
  const shown = useMemo(() => (offered ?? []).filter(r => r.source.toLowerCase().includes(filter.toLowerCase())).slice(0, 300), [offered, filter])
  const inTarget = new Set((props.workspaces.find(w => w.name === target)?.repos ?? []).map(r => r.source))

  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div><h2>{ctx.name}</h2><div className="sub">context · linked to {linkedWS.length ? linkedWS.join(', ') : 'no workspace'}</div></div>
        <div className="actions">
          <Btn onClick={() => setEditing(e => !e)}>{editing ? 'Close editor' : 'Edit'}</Btn>
          <Btn kind="danger" disabled={linkedWS.length > 0} title={linkedWS.length ? 'Unlink it from its workspaces first' : ''}
            onClick={async () => {
              if (!await confirmAction(`Delete context ${ctx.name}?`, 'Delete')) return
              if (await run(() => api(host).deleteContext(ctx.name), 'context deleted')) props.onGone()
            }}>Delete</Btn>
        </div>
      </div>
      {editing ? (
        <section><ContextForm key={ctx.name} initial={ctx.settings} create={false} host={host}
          onSaved={() => { setEditing(false); props.refresh() }} onCancel={() => setEditing(false)} /></section>
      ) : (
        <section>
          <table>
            <thead><tr><th>TYPE</th><th>ADDRESS</th></tr></thead>
            <tbody>{(ctx.items ?? []).map((it, i) => <tr key={i}><td>{it.type}</td><td className="mono">{it.address}</td></tr>)}</tbody>
          </table>
          {ctx.settings.policy ? <><h3>Policy</h3><pre className="policy">{ctx.settings.policy}</pre></> : null}
        </section>
      )}
      <section>
        <div className="section-head">
          <h3>Repos it offers</h3>
          <div className="actions">
            <Btn small onClick={() => load(false)}>{offered ? 'Reload' : 'List repos'}</Btn>
            {ctx.settings.remote ? <Btn small onClick={() => load(true)} title="Fetch the list from the provider again">Refresh from {ctx.settings.remote}</Btn> : null}
          </div>
        </div>
        {loading ? <div className="dim">Loading…</div> : null}
        {offered ? (
          <>
            <div className="row">
              <input placeholder="filter" value={filter} onChange={e => setFilter(e.target.value)} />
              {linkedWS.length ? (
                <label className="inline">add to
                  <select value={target} onChange={e => setTarget(e.target.value)}>
                    {linkedWS.map(w => <option key={w}>{w}</option>)}
                  </select>
                </label>
              ) : <span className="dim">Link this context to a workspace to add its repos there.</span>}
            </div>
            <table>
              <tbody>
                {shown.map(r => (
                  <tr key={r.source}>
                    <td className="mono">{r.source}{r.archived ? <span className="dim"> (archived)</span> : null}</td>
                    <td className="dim">{(r.description ?? '').startsWith('local: ') ? '' : r.description}</td>
                    <td className="nowrap">{target ? <>
                      <button className="link" onClick={() => run(() => api(host).addRepo(target, r.source, '', false), `added to ${target}`).then(props.refresh)}>add</button>
                      {' · '}
                      <button className="link" onClick={() => run(() => api(host).addRepo(target, r.source, '', true), `added to ${target} read-only`).then(props.refresh)}>read-only</button>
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
