import * as App from '../wailsjs/go/main/App'
import type {
  CatalogRepo, Context, MCPStatus, PushResult, RepoStatus, Request, Snapshot, SyncResult,
} from './types'

// call runs one jm service call on a host ("local" or a saved host name).
async function call<T>(host: string, method: string, params: object = {}): Promise<T> {
  const res = await App.Call(host, method, JSON.stringify(params))
  return (res ? JSON.parse(res) : null) as T
}

// api is one host's jm: the same calls locally and over ssh.
export function api(host: string) {
  return {
    snapshot: () => call<Snapshot>(host, 'Snapshot'),
    createWorkspace: (p: {
      name: string; contexts: string[]; repos: string[]; auto_approve: string[]; memory: string; cpus: number
    }) => call<string>(host, 'CreateWorkspace', p),
    deleteWorkspace: (name: string) => call(host, 'DeleteWorkspace', { name }),
    createFeature: (p: {
      ws: string; name: string; ports: number[]; memory: string; cpus: number; agent: string; allow_ssh_agent: boolean
    }) => call<string>(host, 'CreateFeature', p),
    deleteFeature: (name: string, force: boolean) => call(host, 'DeleteFeature', { name, force }),
    saveContext: (context: Context, create: boolean) => call(host, 'SaveContext', { context, create }),
    deleteContext: (name: string) => call(host, 'DeleteContext', { name }),
    contextRepos: (name: string, refresh: boolean) => call<CatalogRepo[] | null>(host, 'ContextRepos', { name, refresh }),
    link: (ws: string, context: string) => call(host, 'Link', { ws, context }),
    unlink: (ws: string, context: string) => call(host, 'Unlink', { ws, context }),
    addRepo: (ws: string, ref: string, as: string, read_only: boolean) => call<string>(host, 'AddRepo', { ws, ref, as, read_only }),
    deleteRepo: (ws: string, source: string) => call(host, 'DeleteRepo', { ws, source }),
    deleteClone: (feature: string, name: string, force: boolean) => call(host, 'DeleteClone', { feature, name, force }),
    repoStatus: (feature: string) => call<RepoStatus[] | null>(host, 'RepoStatus', { feature }),
    diff: (feature: string) => call<string>(host, 'Diff', { feature }),
    push: (p: { feature: string; repos: string[]; pr: boolean; upstream: boolean; force: boolean; force_push: boolean }) =>
      call<PushResult[] | null>(host, 'Push', p),
    sync: (feature: string, repos: string[]) => call<SyncResult>(host, 'Sync', { feature, repos }),
    run: (feature: string, session: string, argv: string[], dir = '') => call(host, 'Run', { feature, session, argv, dir }),
    resume: (feature: string, session: string) => call(host, 'Resume', { feature, session }),
    deleteSession: (feature: string, session: string) => call(host, 'DeleteSession', { feature, session }),
    closeWindow: (feature: string, session: string, name: string, index: number) => call(host, 'CloseWindow', { feature, session, name, index }),
    selectWindow: (feature: string, session: string, window: string) => call(host, 'SelectWindow', { feature, session, window }),
    decide: (slug: string, id: string, mode: 'write' | 'read' | 'deny', to_workspace = false) =>
      call<Request>(host, 'Decide', { slug, id, mode, to_workspace }),
    setClaudeToken: (token: string) => call(host, 'SetClaudeToken', { token }),
    removeClaudeToken: () => call(host, 'RemoveClaudeToken'),
    startMCP: (port = 0) => call<MCPStatus>(host, 'StartMCP', { port }),
    stopMCP: () => call(host, 'StopMCP'),
  }
}

export type HostAPI = ReturnType<typeof api>

// pickFolder opens the system's folder dialog on this machine ("" if cancelled).
export const pickFolder = (title: string) => App.PickFolder(title)

// splitArgs splits a command line like a shell: spaces separate, quotes group.
export function splitArgs(line: string): string[] {
  const out: string[] = []
  let cur = ''
  let quote: string | null = null
  let has = false
  for (let i = 0; i < line.length; i++) {
    const c = line[i]
    if (quote) {
      if (c === quote) quote = null
      else if (c === '\\' && quote === '"' && i + 1 < line.length) cur += line[++i]
      else cur += c
    } else if (c === '"' || c === "'") {
      quote = c
      has = true
    } else if (c === '\\' && i + 1 < line.length) {
      cur += line[++i]
      has = true
    } else if (/\s/.test(c)) {
      if (has || cur) out.push(cur)
      cur = ''
      has = false
    } else {
      cur += c
    }
  }
  if (has || cur) out.push(cur)
  return out
}

export function errText(e: unknown): string {
  if (e instanceof Error) return e.message
  return String(e)
}

export function age(iso: string): string {
  const t = Date.parse(iso)
  if (!t || t < 0 || iso.startsWith('0001-')) return ''
  const s = Math.max(0, (Date.now() - t) / 1000)
  if (s < 120) return `${Math.floor(s)}s`
  if (s < 7200) return `${Math.floor(s / 60)}m`
  if (s < 48 * 3600) return `${Math.floor(s / 3600)}h`
  return `${Math.floor(s / 86400)}d`
}

export const lines = (s: string) => s.split('\n').map(l => l.trim()).filter(Boolean)
