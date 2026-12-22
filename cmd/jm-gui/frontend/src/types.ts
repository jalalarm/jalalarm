// Mirrors of the JSON the jm service returns (pkg/jm/service.go).

export interface HostView {
  name: string
  ssh?: string
  jm?: string
  home?: string
  local: boolean
  connected: boolean
  error?: string
}

export interface ContextItem { type: string; address: string }
export interface RuleSpec { mode?: string; repos: string[] | null }

export interface Context {
  name: string
  docs: string
  remote: string
  local: string[] | null
  local_roots: string[] | null
  default_repos: string[] | null
  auto_approve: RuleSpec[] | null
  policy: string
  ssh_key: string
  notify: string
  memory: string
  cpus: number
}

export interface ContextView {
  name: string
  items: ContextItem[] | null
  settings: Context
  workspaces: string[] | null
}

export interface WindowInfo {
  index: number
  name: string
  running: boolean
  active: boolean
  argv?: string[]
}

export interface SessionInfo {
  name: string
  windows: number
  running: number
  attached: boolean
  created: string
  wins: WindowInfo[] | null
}

// source is the repo's full path; name its folder in features.
export interface RepoView { name: string; mode: string; source: string; pr?: string }
export interface PortMap { host: number; sandbox: number }

export interface WorkspaceView {
  name: string
  contexts: string[] | null
  repos: RepoView[] | null
  auto_approve: RuleSpec[] | null
  memory: string
  cpus: number
  features: FeatureView[] | null
  created: string
}

export interface FeatureView {
  name: string
  workspace: string
  folder: string
  sandbox: string
  state: string
  agent: string
  repos: RepoView[] | null
  missing: string[] | null // workspace repos without a clone here
  sessions: SessionInfo[] | null
  ports: PortMap[] | null
  pending: number
  created: string
}

export interface Request {
  id: string
  feature: string
  slug: string
  repo: string
  ref: string
  mode: string
  reason: string
  via: string
  status: string
  created: string
  error: string
}

export interface MCPStatus { running: boolean; owner: string; port: number; error?: string }

export interface Snapshot {
  home: string
  version: string
  os: string
  contexts: ContextView[] | null
  workspaces: WorkspaceView[] | null
  requests: Request[] | null
  mcp: MCPStatus
  claude_token: boolean
  log: string[] | null
}

export interface RepoStatus {
  name: string
  mode: string
  source: string
  branch: string
  commits: number
  uncommitted: number
  pushed: boolean
  error?: string
}

export interface SyncResult { cloned: string[] | null; synced: string[] | null }
export interface PushResult { repo: string; source: string; target: string; commit: string; pr?: string; note?: string; error?: string }
export interface CatalogRepo { full_name: string; source: string; description?: string; archived?: boolean }

export type Selection =
  | { kind: 'host'; host: string }
  | { kind: 'ctx'; host: string; name: string }
  | { kind: 'ws'; host: string; name: string }
  | { kind: 'feature'; host: string; name: string }
  | { kind: 'session'; host: string; feature: string; name: string }
  | { kind: 'approvals' }
  | { kind: 'none' }
