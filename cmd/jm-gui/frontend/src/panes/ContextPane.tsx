import { useState } from 'react'
import { api } from '../api'
import { ListField, useList } from '../ListField'
import { RulesSection } from '../Rules'
import { RepoSearchBar, ServerLine, ServersField, serverName } from '../Servers'
import type { Context, ContextView } from '../types'
import { Btn, Empty, Field, FormPage, confirmAction, useNotices } from '../ui'
import { repoOrigins, useRepoSearch } from '../useRepoSearch'

const DEFAULT_DEPTH = 4 // as DefaultLocalDepth in pkg/jm

export function blankContext(name = ''): Context {
  return { name, prompt: '', docs: [], servers: [], archived: false, local: [], local_roots: [], local_depth: DEFAULT_DEPTH, auto_approve: [], auto_deny: [], policy: '', ssh_key: '', memory: '', cpus: 0 }
}

// ContextForm edits a context: its servers and its lists.
export function ContextForm(props: { initial: Context; create: boolean; onSaved: (name: string) => void; onCancel: () => void }) {
  const c0 = props.initial
  const [name, setName] = useState(c0.name)
  const [prompt, setPrompt] = useState(c0.prompt)
  const [servers, setServers] = useState(c0.servers ?? [])
  const [archived, setArchived] = useState(!!c0.archived)
  const local = useList(c0.local)
  const roots = useList(c0.local_roots)
  const [depth, setDepth] = useState(c0.local_depth || DEFAULT_DEPTH)
  const docs = useList(c0.docs)
  const { run } = useNotices()
  const save = async () => {
    const c: Context = {
      ...c0, // settings without a field here are kept
      name: name.trim(), prompt, servers: servers.filter(s => s.host.trim()), archived, local: local.all(), local_roots: roots.all(), local_depth: depth, docs: docs.all(),
    }
    if (await run(() => api.saveContext(c, props.create), props.create ? 'context created' : 'context saved')) props.onSaved(c.name)
  }
  return (
    <FormPage title={props.create ? 'New context' : `Edit ${c0.name}`} intro="Instructions, repos and docs for your agents. Everything is optional but the name.">
      {props.create ? (
        <Field label="Name"><input autoFocus value={name} onChange={e => setName(e.target.value)} placeholder="org" /></Field>
      ) : null}
      <Field label="Prompt" hint="Tell agents where to find what: which docs to read, which repo to ask for.">
        <textarea rows={5} value={prompt} onChange={e => setPrompt(e.target.value)} placeholder={'How our services fit together: read the architecture docs folder.\nAPI contracts: get the team/api-specs repo.\nDeployment and environments: get the team/infra repo.'} />
      </Field>
      <ServersField value={servers} onChange={setServers} archived={archived} setArchived={setArchived} />
      <ListField label="Local repos" hint="Git repos on this computer." placeholder="~/code/web" list={local} folders />
      <ListField label="Local folder with multiple repos" hint="Every git repo inside is offered, also in nested folders." placeholder="~/code" list={roots} folders>
        <label className="inline depth">Max depth
          <select value={depth} onChange={e => setDepth(Number(e.target.value))}>
            {Array.from({ length: 10 }, (_, i) => i + 1).map(n => <option key={n} value={n}>{n === 1 ? '1 (directly inside)' : n}</option>)}
          </select>
        </label>
      </ListField>
      <ListField label="Docs folders" hint="Read-only in the sandbox of every new feature." placeholder="~/acme-docs" list={docs} folders />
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

export function ContextPane(props: { ctx: ContextView; edit: () => void; editRules: () => void; onGone: () => void }) {
  const { ctx } = props
  const { run } = useNotices()
  const [filter, setFilter] = useState('')
  const [from, setFrom] = useState('')
  const linkedWS = (ctx.workspaces ?? [])
  const servers = ctx.settings.servers ?? []
  const { repos, failed, more, error, loading, reload } = useRepoSearch([ctx.name], filter, from)
  const others = (ctx.items ?? []).filter(it => it.type !== 'workspace' && it.type !== 'server' && it.type !== 'archived' && it.type !== 'prompt' && it.type !== 'local-depth' && !it.type.startsWith('auto-') && !GROUPS.some(([t]) => t === it.type))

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
        <h3>Prompt</h3>
        {ctx.settings.prompt ? <pre className="policy">{ctx.settings.prompt}</pre> : <span className="dim">None</span>}
      </section>
      <section>
        <h3>Servers{servers.length && ctx.settings.archived ? <span className="dim"> · with archived repos</span> : null}</h3>
        {servers.length ? <div className="list-box">{servers.map(s => <ServerLine key={serverName(s)} server={s} onLogin={reload} />)}</div> : <span className="dim">None</span>}
      </section>
      {GROUPS.map(([type, title]) => {
        const items = (ctx.items ?? []).filter(it => it.type === type)
        return (
          <section key={type}>
            <h3>{title}{type === 'local-root' && items.length ? <span className="dim"> · max depth {ctx.settings.local_depth || DEFAULT_DEPTH}</span> : null}</h3>
            {items.length ? <div className="list-box">{items.map(it => <div key={it.address} className="list-item mono">{it.address}</div>)}</div>
              : <span className="dim">None</span>}
          </section>
        )
      })}
      <RulesSection rules={ctx.rules} edit={props.editRules} />
      {others.length ? (
        <section>
          <h3>Other settings</h3>
          <div className="list-box">{others.map((it, i) => <div key={i} className="list-item"><span className="mono">{it.address}</span><span className="dim">{it.type}</span></div>)}</div>
        </section>
      ) : null}
      <section>
        <h3>Repos it offers</h3>
        <div className="row">
          <RepoSearchBar origins={repoOrigins([ctx])} query={filter} setQuery={setFilter} from={from} setFrom={setFrom} />
        </div>
        <table>
          <tbody>
            {repos.map(r => (
              <tr key={r.source}>
                <td className="mono">{r.source}{r.archived ? <span className="dim"> (archived)</span> : null}</td>
                <td className="dim">{(r.description ?? '').startsWith('local: ') ? '' : r.description}</td>
              </tr>
            ))}
          </tbody>
        </table>
        {!repos.length && !loading ? <Empty>{filter.trim() || from ? 'No repos match.' : 'No repos.'}</Empty> : null}
        <div className="hint">{loading ? 'Searching…' : more ? 'There are more repos; type to search all of them.' : ''}&nbsp;</div>
        {error ? <div className="error-text">{error}</div> : null}
        {failed.map(st => <div key={st.host} className="error-text">{st.host}: {st.state === 'error' ? st.detail : 'its repos are not listed; see Servers above'}</div>)}
      </section>
    </div>
  )
}
