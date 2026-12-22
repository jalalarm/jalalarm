// Mirrors of the JSON the jm service returns (pkg/jm/service.go).

export interface ContextItem { type: string; address: string }
export interface RuleSpec { mode?: string; repos: string[] | null }

// Server is a Git server a context offers repos from; type is gitlab or github.
export interface Server { host: string; type: string; group: string }
export interface ServerStatus {
  host: string
  type: string
  tool: string // glab or gh
  state: 'ok' | 'login' | 'missing' | 'error' | 'unknown'
  user: string
  detail: string
  command: string
}

export interface Context {
  name: string
  prompt: string
  docs: string[] | null
  servers: Server[] | null
  archived: boolean // offer archived repos of all servers too
  local: string[] | null
  local_roots: string[] | null
  local_depth: number // levels to look for repos in local_roots; 0 is the default
  auto_approve: RuleSpec[] | null
  auto_deny: string[] | null
  policy: string
  ssh_key: string
  memory: string
  cpus: number
}

// ManagerView is an agent that manages jm. It runs on this computer.
export interface ManagerView { name: string; agent: string; created: string; running: boolean }

export interface ContextView {
  name: string
  items: ContextItem[] | null
  rules: RequestRules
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

// source is the repo's full path; name the folder of the feature's clone.
export interface RepoView { name: string; mode: string; source: string; pr?: string }
export interface PortMap { host: number; sandbox: number }

// RequestRules are masks of repos whose requests are answered without asking.
export interface RequestRules { write: string[]; read: string[]; deny: string[] }

export interface WorkspaceView {
  name: string
  contexts: string[] | null
  rules: RequestRules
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
  sessions: SessionInfo[] | null
  ports: PortMap[] | null
  pending: number
  created: string
}

// SandboxView is a sandbox on this computer. owner: feature (of this home),
// leftover (its feature is gone) or other (another home or tool).
export interface SandboxView {
  name: string
  owner: 'feature' | 'leftover' | 'other'
  feature: string
  workspace: string
  image: string // name of the image it was made from
  agent: string
  state: string
  cpus: number
  memory: string
  disk: number // bytes
  ports: PortMap[] | null
  created: string
  last_used: string
}
export interface SandboxList { sandboxes: SandboxView[] | null; disk: { total: number; reclaimable: number } | null }

export interface Request {
  kind: '' | 'packages' | 'download' // '': for a repo
  id: string
  feature: string
  slug: string
  repo: string
  ref: string
  mode: string
  reason: string
  status: string
  created: string
  decided: string // when it was answered
  auto: boolean // answered by a rule
  error: string
  files: string[] | null // of packages
}

export interface MCPStatus { running: boolean; owner: string; port: number; error?: string }

export interface Agent { name: string; command: string }

// Image is what sandboxes are made from: an agent, and a container image that
// replaces the agent's own.
export interface Image { name: string; agent: string; template: string }

// The columns of every project, as in pkg/jm/projects.go.
export const TASK_STATUSES = ['todo', 'design', 'implement', 'test', 'deploy', 'done']

// Descriptions are Markdown. Finished swimlanes come last.
export interface Project { name: string; workspace: string; created: string; swimlanes: Swimlane[] }
export interface Swimlane { id: number; project: string; title: string; description: string; finished: boolean; created: string; tasks: Task[] }
export interface Task {
  id: number
  project: string
  swimlane: number
  title: string
  description: string
  status: string
  feature: string // where an agent works on it, and in which session
  session: string
  waiting: boolean // its agent needs the user
  question: string
  created: string
}

export interface Snapshot {
  home: string
  version: string
  os: string
  contexts: ContextView[] | null
  workspaces: WorkspaceView[] | null
  requests: Request[] | null
  mcp: MCPStatus
  agents: Agent[]
  managers: ManagerView[] | null
  projects: Project[] | null
  images: Image[] | null
  stock_agents: string[]
  claude_token: boolean
  warnings: { id: number; text: string }[] | null // the last ones, oldest first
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

export interface PushResult { repo: string; source: string; target: string; commit: string; pr?: string; note?: string; error?: string }
export interface CatalogRepo { full_name: string; source: string; description?: string; archived?: boolean }

// Selection is the page shown.
export type Selection =
  | { kind: 'ws-edit' | 'ws-rules'; name: string }
  | { kind: 'workspaces' | 'ws-new' | 'contexts' | 'ctx-new' | 'approvals' | 'sandboxes' | 'kit' | 'image-new' | 'settings' }
  | { kind: 'managers' | 'manager-new' }
  | { kind: 'manager'; name: string }
  | { kind: 'image'; name: string }
  | { kind: 'ws' | 'ctx' | 'ctx-edit' | 'ctx-rules'; name: string }
  | { kind: 'feature'; name: string }
  | { kind: 'feature-new'; ws: string; task?: { project: string; id: number } }
  | { kind: 'projects' | 'project-new' }
  | { kind: 'project' | 'project-edit' | 'lane-new'; name: string }
  | { kind: 'lane-edit' | 'task-new'; project: string; lane: number }
  | { kind: 'task' | 'task-edit' | 'task-start'; project: string; id: number }
  | { kind: 'push'; feature: string; repos: string[] }
  | { kind: 'diff' | 'session-new' | 'repo-add'; feature: string }
  | { kind: 'session'; feature: string; name: string }
  | { kind: 'window-new'; feature: string; session: string }
