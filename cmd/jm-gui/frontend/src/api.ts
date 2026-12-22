import * as App from '../wailsjs/go/main/App'
import type {
  CatalogRepo, Context, MCPStatus, PushResult, RepoStatus, Request, Snapshot,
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
      name: string; contexts: string[]; repos: string[]; ports: number[]; auto_approve: string[]
      memory: string; cpus: number; agent: string; allow_ssh_agent: boolean
    }) => call<string>(host, 'CreateWorkspace', p),
    deleteWorkspace: (name: string, force: boolean) => call(host, 'DeleteWorkspace', { name, force }),
    saveContext: (context: Context, create: boolean) => call(host, 'SaveContext', { context, create }),
    deleteContext: (name: string) => call(host, 'DeleteContext', { name }),
    contextRepos: (name: string, refresh: boolean) => call<CatalogRepo[] | null>(host, 'ContextRepos', { name, refresh }),
    link: (ws: string, context: string) => call(host, 'Link', { ws, context }),
    unlink: (ws: string, context: string) => call(host, 'Unlink', { ws, context }),
    addRepo: (ws: string, ref: string, as: string, read_only: boolean) => call<string>(host, 'AddRepo', { ws, ref, as, read_only }),
    deleteRepo: (ws: string, name: string, force: boolean) => call(host, 'DeleteRepo', { ws, name, force }),
    repoStatus: (ws: string) => call<RepoStatus[] | null>(host, 'RepoStatus', { ws }),
    diff: (ws: string) => call<string>(host, 'Diff', { ws }),
    push: (p: { ws: string; repos: string[]; pr: boolean; upstream: boolean; force: boolean; force_push: boolean }) =>
      call<PushResult[] | null>(host, 'Push', p),
    sync: (ws: string, repos: string[]) => call<string[] | null>(host, 'Sync', { ws, repos }),
    run: (ws: string, session: string, argv: string[], dir = '') => call(host, 'Run', { ws, session, argv, dir }),
    resume: (ws: string, session: string) => call(host, 'Resume', { ws, session }),
    deleteSession: (ws: string, session: string) => call(host, 'DeleteSession', { ws, session }),
    closeWindow: (ws: string, session: string, name: string, index: number) => call(host, 'CloseWindow', { ws, session, name, index }),
    selectWindow: (ws: string, session: string, window: string) => call(host, 'SelectWindow', { ws, session, window }),
    decide: (slug: string, id: string, mode: 'write' | 'read' | 'deny') => call<Request>(host, 'Decide', { slug, id, mode }),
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
