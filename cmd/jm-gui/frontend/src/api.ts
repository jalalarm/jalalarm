import * as App from '../wailsjs/go/main/App'
import type {
  Agent, CatalogRepo, Context, Image, MCPStatus, PushResult, RepoStatus, Request, SandboxList, ServerStatus, Snapshot, RequestRules } from './types'

// call runs one jm service call.
async function call<T>(method: string, params: object = {}): Promise<T> {
  const res = await App.Call(method, JSON.stringify(params))
  return (res ? JSON.parse(res) : null) as T
}

// api is every jm call the app makes.
export const api = {
  snapshot: () => call<Snapshot>('Snapshot'),
  createWorkspace: (name: string, contexts: string[]) => call<string>('CreateWorkspace', { name, contexts }),
  deleteWorkspace: (name: string) => call('DeleteWorkspace', { name }),
  createFeature: (p: {
    ws: string; name: string; repos: string[]; read_repos: string[]; ports: number[]; agent: string; image: string; allow_ssh_agent: boolean
  }) => call<string>('CreateFeature', p),
  deleteFeature: (name: string, force: boolean) => call('DeleteFeature', { name, force }),
  sandboxes: () => call<SandboxList>('Sandboxes'),
  startSandbox: (feature: string) => call('StartSandbox', { feature }),
  stopSandbox: (feature: string) => call('StopSandbox', { feature }),
  deleteSandbox: (name: string) => call('DeleteSandbox', { name }),
  saveImage: (image: Image, create: boolean) => call('SaveImage', { image, create }),
  deleteImage: (name: string) => call('DeleteImage', { name }),
  saveContext: (context: Context, create: boolean) => call('SaveContext', { context, create }),
  deleteContext: (name: string) => call('DeleteContext', { name }),
  contextRepos: (name: string, query: string, from: string) => call<{ repos: CatalogRepo[] | null; failed: ServerStatus[] | null; more: boolean }>('ContextRepos', { name, query, from }),
  requestLog: () => call<Request[] | null>('RequestLog', {}),
  serverGroups: (host: string, type: string, query: string) => call<{ groups: string[] | null; more: boolean }>('ServerGroups', { host, type, query }),
  serverLogin: (host: string, type: string, refresh: boolean) => call<ServerStatus>('ServerLogin', { host, type, refresh }),
  link: (ws: string, context: string) => call('Link', { ws, context }),
  unlink: (ws: string, context: string) => call('Unlink', { ws, context }),
  addRepo: (feature: string, ref: string, as: string, read_only: boolean) => call<string>('AddRepo', { feature, ref, as, read_only }),
  deleteClone: (feature: string, name: string, force: boolean) => call('DeleteClone', { feature, name, force }),
  repoStatus: (feature: string) => call<RepoStatus[] | null>('RepoStatus', { feature }),
  diff: (feature: string) => call<string>('Diff', { feature }),
  push: (p: { feature: string; repos: string[]; pr: boolean; upstream: boolean; force_push: boolean }) =>
    call<PushResult[] | null>('Push', p),
  fetch: (feature: string, repos: string[]) => call<string[] | null>('Fetch', { feature, repos }),
  run: (feature: string, session: string, argv: string[], dir = '') => call('Run', { feature, session, argv, dir }),
  resume: (feature: string, session: string) => call('Resume', { feature, session }),
  deleteSession: (feature: string, session: string) => call('DeleteSession', { feature, session }),
  closeWindow: (feature: string, session: string, name: string, index: number) => call('CloseWindow', { feature, session, name, index }),
  selectWindow: (feature: string, session: string, window: string) => call('SelectWindow', { feature, session, window }),
  decide: (slug: string, id: string, mode: 'write' | 'read' | 'deny') =>
    call<Request>('Decide', { slug, id, mode }),
  setRules: (ws: string, rules: RequestRules) => call('SetRules', { ws, rules }),
  createManager: (name: string, agent: string) => call('CreateManager', { name, agent }),
  deleteManager: (name: string) => call('DeleteManager', { name }),
  createProject: (name: string, workspace: string) => call('CreateProject', { name, workspace }),
  setProject: (name: string, workspace: string) => call('SetProject', { name, workspace }),
  deleteProject: (name: string) => call('DeleteProject', { name }),
  createSwimlane: (project: string, title: string, description: string) => call<number>('CreateSwimlane', { project, title, description }),
  setSwimlane: (id: number, change: { title?: string; description?: string; finished?: boolean }) => call('SetSwimlane', { id, ...change }),
  deleteSwimlane: (id: number) => call('DeleteSwimlane', { id }),
  createTask: (swimlane: number, title: string, description: string) => call<number>('CreateTask', { swimlane, title, description }),
  setTask: (id: number, change: { title?: string; description?: string; status?: string; swimlane?: number; feature?: string; waiting?: boolean }) =>
    call('SetTask', { id, ...change }),
  deleteTask: (id: number) => call('DeleteTask', { id }),
  startTask: (id: number, feature: string, argv: string[]) => call<string>('StartTask', { id, feature, argv }),
  setContextRules: (context: string, rules: RequestRules) => call('SetContextRules', { context, rules }),
  saveAgents: (agents: Agent[]) => call<Agent[]>('SaveAgents', { agents }),
  setClaudeToken: (token: string) => call('SetClaudeToken', { token }),
  removeClaudeToken: () => call('RemoveClaudeToken'),
  startMCP: (port = 0) => call<MCPStatus>('StartMCP', { port }),
  stopMCP: () => call('StopMCP'),
}

// pickFolders opens the system's folder dialog (empty if cancelled).
export const pickFolders = async (title: string) => (await App.PickFolders(title)) ?? []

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
