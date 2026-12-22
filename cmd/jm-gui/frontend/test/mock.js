// Stand-in for the Go side of jm-gui, for rendering the page in a browser.
(function () {
  const params = new URLSearchParams(location.search)
  const sel = params.get('sel')
  if (sel) localStorage.setItem('jm.sel', sel)

  const now = Date.now()
  const ago = m => new Date(now - m * 60000).toISOString()
  const snap = {
    home: '/Users/me/.jalalarm', version: 'bd46d7a', os: 'darwin',
    contexts: [{
      name: 'org',
      items: [
        { type: 'server', address: 'gl.company.com' },
        { type: 'local', address: '/Users/me/code/web' },
        { type: 'local-root', address: '/Users/me/work' },
        { type: 'docs', address: '/Users/me/acme-docs' },
        { type: 'docs', address: '/Users/me/handbook' },
        { type: 'auto-approve-read', address: '*' },
        { type: 'memory', address: '8g' },
        { type: 'workspace', address: 'shop' },
      ],
      settings: { name: 'org', prompt: 'API contracts: get the team/api-specs repo.\nArchitecture: read the acme-docs folder.', docs: ['/Users/me/acme-docs', '/Users/me/handbook'], servers: [{ host: 'gl.company.com', type: 'gitlab', group: '' }], local: ['/Users/me/code/web'], local_roots: ['/Users/me/work'], local_depth: 3, auto_approve: [{ mode: 'read', repos: ['*'] }], auto_deny: [], policy: '', ssh_key: '', memory: '8g', cpus: 0 },
      rules: { write: [], read: ['*'], deny: [] }, workspaces: ['shop'],
    }],
    workspaces: [{
      name: 'shop', contexts: ['org'], rules: { write: ['team/lib-*'], read: [], deny: ['*-secrets'] }, created: ago(4000),
      features: [{
      name: 'feature/login', workspace: 'shop', folder: '/Users/me/.jalalarm/ws/feature-login', sandbox: 'jm-139031-feature-login', state: 'running', agent: 'claude',
      ports: [{ host: 3000, sandbox: 3000 }], pending: 1, created: ago(180),
      repos: [
        { name: 'api', mode: 'write', source: 'github.com/acme/api' },
        { name: 'web', mode: 'write', source: '/Users/me/code/web' },
        { name: 'docs', mode: 'write', source: 'github.com/acme/docs' },
        { name: 'lib-auth', mode: 'read', source: 'github.com/acme/lib-auth' },
      ],
      sessions: [
        { name: 'main', windows: 2, running: 2, attached: false, created: ago(170), wins: [
          { index: 0, name: 'claude', running: true, active: true, argv: ['claude'] },
          { index: 1, name: 'bash', running: true, active: false, argv: ['bash'] }] },
        { name: 'review', windows: 1, running: 0, attached: false, created: ago(90), wins: [
          { index: 0, name: 'codex', running: false, active: true, argv: ['codex'] }] },
      ],
    }, {
      name: 'fix/billing', workspace: 'shop', folder: '/Users/me/.jalalarm/ws/fix-billing', sandbox: 'jm-139031-fix-billing', state: 'stopped', agent: 'claude',
      ports: [], pending: 0, created: ago(3000), repos: [{ name: 'billing', mode: 'write', source: 'github.com/acme/billing' }], sessions: [],
    }],
    }, { name: 'empty', contexts: [], features: [], rules: { write: [], read: [], deny: [] }, created: ago(10) }],
    requests: [{ id: '1222-101500-abc', feature: 'feature/login', slug: 'feature-login', repo: 'github.com/acme/payments', ref: 'payments', mode: 'write', reason: 'login needs the payments session API', status: 'pending', created: ago(4), error: '', kind: '', files: null },
      { id: '1222-101600-def', kind: 'packages', feature: 'feature/login', slug: 'feature-login', repo: 'gl.company.com', ref: 'gl.company.com', mode: 'read', reason: 'the tests need our private gems', status: 'pending', created: ago(2), error: '',
        files: ['billing-client-2.1.0.gem', 'money-1.0.3.gem', 'auth-0.9.gem', 'log-1.0.gem', 'http-3.0.gem', 'kit-1.1.gem'].map(f => 'projects/7/packages/rubygems/gems/' + f) }],
    mcp: { running: true, owner: 'this app', port: 7777 },
    managers: [{ name: 'main', agent: 'claude', created: ago(300), running: true }, { name: 'ops', agent: 'codex', created: ago(90), running: false }],
    agents: [{ name: 'Claude', command: 'claude --dangerously-skip-permissions' }, { name: 'Codex', command: 'codex' }],
    images: [{ name: 'go', agent: 'claude', template: 'docker.io/acme/claude-go:1' }, { name: 'codex-ci', agent: 'codex', template: 'docker.io/acme/codex-ci:4' }],
    stock_agents: ['claude', 'codex', 'copilot', 'cursor', 'devin', 'docker-agent', 'droid', 'kiro', 'opencode', 'shell'],
    claude_token: true,
    projects: [{ name: 'webshop', workspace: 'shop', created: ago(5000), swimlanes: [
      { id: 1, project: 'webshop', title: 'Login with SSO', finished: false, created: ago(4000), description: '# Goal\n\nCustomers sign in with their **company account**.\n\n- [x] OIDC provider chosen\n- [ ] Roll-out plan\n\n![logo](https://evil.example/x.png)<script>window.pwned = 1</script>', tasks: [
        { id: 1, project: 'webshop', swimlane: 1, title: 'Choose the provider', description: '', status: 'done', feature: '', session: '', waiting: false, question: '', created: ago(3900) },
        { id: 2, project: 'webshop', swimlane: 1, title: 'Add the login endpoint', description: 'Add `POST /login/sso`.\n\n| code | meaning |\n|---|---|\n| 401 | not signed in |', status: 'implement', feature: 'feature/login', session: 'main', waiting: true, question: 'Which key signs the tokens?\nA new one, or that of the billing service?', created: ago(3800) },
        { id: 3, project: 'webshop', swimlane: 1, title: 'Login form', description: '', status: 'test', feature: 'feature/login', session: 'review', waiting: false, question: '', created: ago(3700) },
        { id: 4, project: 'webshop', swimlane: 1, title: 'Write the roll-out plan', description: '', status: 'todo', feature: '', session: '', waiting: false, question: '', created: ago(3600) }] },
      { id: 3, project: 'webshop', title: 'Faster search', finished: false, created: ago(900), description: '', tasks: [] },
      { id: 2, project: 'webshop', title: 'Invoices as PDF', finished: true, created: ago(4900), description: '', tasks: [
        { id: 5, project: 'webshop', swimlane: 2, title: 'Render the PDF', description: '', status: 'done', feature: '', session: '', waiting: false, question: '', created: ago(4800) }] },
    ] }],
    warnings: [],
  }
  const answered = [
    { id: 'b', feature: 'fix/billing', slug: 'fix-billing', repo: 'github.com/acme/secrets', ref: 'secrets', mode: 'read', reason: 'look up the API key', status: 'denied', created: ago(95), decided: ago(90), auto: false, error: '' },
    { id: 'a', feature: 'old/search', slug: 'old-search', repo: '/Users/me/code/web', ref: 'web', mode: 'read', reason: '', status: 'approved', created: ago(3000), decided: ago(3000), auto: true, error: '' },
  ]
  const results = {
    Snapshot: snap,
    RequestLog: answered,
    Push: [
      { repo: 'api', source: 'github.com/acme/api', target: 'github.com/acme/api feature/login', commit: '4f1c2d9e8a7b', pr: 'https://github.com/acme/api/pull/42' },
      { repo: 'web', source: '/Users/me/code/web', target: '', commit: '', error: 'remote refused the branch' },
    ],
    RepoStatus: [
      { name: 'api', mode: 'write', source: 'github.com/acme/api', branch: 'feature/login', commits: 3, uncommitted: 2, pushed: false },
      { name: 'web', mode: 'write', source: '/Users/me/code/web', branch: 'feature/login', commits: 1, uncommitted: 0, pushed: true },
      { name: 'docs', mode: 'write', source: 'github.com/acme/docs', branch: 'feature/login', commits: 0, uncommitted: 1, pushed: true },
      { name: 'lib-auth', mode: 'read', source: 'github.com/acme/lib-auth', branch: '', commits: 0, uncommitted: 0, pushed: true },
    ],
    ContextRepos: { failed: [], repos: [{ full_name: 'web', source: '/Users/me/code/web', description: 'local: /Users/me/code/web' }, { full_name: 'acme/api', source: 'github.com/acme/api', description: 'Public API' }, { full_name: 'acme/billing', source: 'github.com/acme/billing', description: 'Invoices and payments' }] },
    Fetch: ['github.com/acme/api', '/Users/me/code/web'],
    Diff: 'diff --git a/api/login.go b/api/login.go\nindex 1..2 100644\n--- a/api/login.go\n+++ b/api/login.go\n@@ -1,3 +1,4 @@\n package api\n-func Login() {}\n+func Login(user string) error {\n+\treturn nil\n+}\n',
  }
  // Changes to the sample data, so pages can be tried from start to end. They
  // last until the page is reloaded.
  const features = () => snap.workspaces.flatMap(w => w.features)
  const feature = n => features().find(f => f.name === n)
  const ws = n => snap.workspaces.find(w => w.name === n)
  const without = (list, test) => { const i = list.findIndex(test); if (i >= 0) list.splice(i, 1) }
  const repo = (source, mode = 'write') => ({ name: source.replace(/\/$/, '').split('/').pop(), mode, source })
  const fresh = () => new Date().toISOString()
  let nextID = 100
  const lanes = () => snap.projects.flatMap(p => p.swimlanes)
  const lane = id => lanes().find(s => s.id === id)
  const task = id => lanes().flatMap(s => s.tasks).find(t => t.id === id)
  const actions = {
    CreateWorkspace: p => { snap.workspaces.push({ ...p, rules: { write: [], read: [], deny: [] }, features: [], created: fresh() }); p.contexts.forEach(n => snap.contexts.find(c => c.name === n).workspaces.push(p.name)) },
    DeleteWorkspace: p => without(snap.workspaces, w => w.name === p.name),
    CreateFeature: p => { ws(p.ws).features.push({
      name: p.name, workspace: p.ws, folder: '/Users/me/.jalalarm/ws/' + p.name.replace(/\W/g, '-'), sandbox: 'jm-139031-' + p.name.replace(/\W/g, '-'),
      state: 'running', agent: p.agent || (snap.images.find(i => i.name === p.image)?.agent ?? p.image), image: p.image, ports: p.ports.map(n => ({ host: n, sandbox: n })), pending: 0, created: fresh(), repos: [...p.repos.map(r => repo(r)), ...p.read_repos.map(r => repo(r, 'read'))], sessions: [] }) },
    DeleteFeature: p => snap.workspaces.forEach(w => without(w.features, f => f.name === p.name)),
    AddRepo: p => feature(p.feature).repos.push(repo(p.ref, p.read_only ? 'read' : 'write')),
    Link: p => { ws(p.ws).contexts.push(p.context); snap.contexts.find(c => c.name === p.context).workspaces.push(p.ws) },
    Unlink: p => { without(ws(p.ws).contexts, c => c === p.context); without(snap.contexts.find(c => c.name === p.context).workspaces, w => w === p.ws) },
    DeleteClone: p => without(feature(p.feature).repos, r => r.name === p.name),
    Run: p => {
      const f = feature(p.feature)
      let s = f.sessions.find(s => s.name === p.session)
      if (!s) f.sessions.push(s = { name: p.session, windows: 0, running: 0, attached: false, created: fresh(), wins: [] })
      s.wins.forEach(w => { w.active = false })
      s.wins.push({ index: s.wins.length, name: p.argv[0], running: true, active: true, argv: p.argv })
      s.windows++; s.running++
    },
    Resume: p => { const s = feature(p.feature).sessions.find(s => s.name === p.session); s.wins.forEach(w => { w.running = true }); s.running = s.windows },
    DeleteSession: p => without(feature(p.feature).sessions, s => s.name === p.session),
    CloseWindow: p => {
      const f = feature(p.feature), s = f.sessions.find(s => s.name === p.session)
      without(s.wins, w => w.index === p.index)
      s.windows = s.wins.length; s.running = s.wins.filter(w => w.running).length
      if (!s.windows) without(f.sessions, x => x === s)
    },
    SelectWindow: p => feature(p.feature).sessions.find(s => s.name === p.session).wins.forEach(w => { w.active = String(w.index) === p.window }),
    SaveContext: p => {
      const c = p.context
      const old = snap.contexts.find(x => x.name === c.name)
      const list = (type, l) => (l || []).map(address => ({ type, address }))
      const items = [...list('server', c.servers.map(s => s.group ? s.host + '/' + s.group : s.host)), ...list('local', c.local), ...list('local-root', c.local_roots),
        ...list('docs', c.docs), ...(old ? old.items.filter(i => i.type === 'auto-approve-read' || i.type === 'memory' || i.type === 'workspace') : [])]
      if (old) Object.assign(old, { items, settings: c })
      else snap.contexts.push({ name: c.name, items, settings: c, rules: { write: [], read: [], deny: [] }, workspaces: [] })
    },
    DeleteContext: p => without(snap.contexts, c => c.name === p.name),
    Decide: p => { const r = snap.requests.find(r => r.id === p.id); answered.unshift({ ...r, status: p.mode === 'deny' ? 'denied' : 'approved', mode: p.mode === 'deny' ? r.mode : p.mode, decided: new Date().toISOString(), auto: false }); without(snap.requests, x => x === r); feature(r.feature).pending--; if (p.mode !== 'deny' && !r.kind) feature(r.feature).repos.push(repo(r.repo, p.mode)) },
    SetRules: p => { ws(p.ws).rules = p.rules },
    CreateManager: p => { snap.managers.push({ ...p, created: fresh(), running: false }) },
    DeleteManager: p => without(snap.managers, m => m.name === p.name),
    CreateProject: p => { snap.projects.push({ name: p.name, workspace: p.workspace, created: fresh(), swimlanes: [] }) },
    SetProject: p => { snap.projects.find(x => x.name === p.name).workspace = p.workspace },
    DeleteProject: p => without(snap.projects, x => x.name === p.name),
    CreateSwimlane: p => { snap.projects.find(x => x.name === p.project).swimlanes.unshift({ id: nextID++, ...p, finished: false, created: fresh(), tasks: [] }) },
    SetSwimlane: ({ id, ...change }) => {
      const p = snap.projects.find(p => p.swimlanes.some(s => s.id === id))
      Object.assign(p.swimlanes.find(s => s.id === id), change)
      p.swimlanes.sort((a, b) => a.finished - b.finished)
    },
    DeleteSwimlane: p => snap.projects.forEach(x => without(x.swimlanes, s => s.id === p.id)),
    CreateTask: p => { const s = lane(p.swimlane); s.tasks.push({ id: nextID++, project: s.project, ...p, status: 'todo', feature: '', session: '', waiting: false, question: '', created: fresh() }) },
    SetTask: ({ id, ...change }) => {
      const t = task(id)
      if ('feature' in change) t.session = ''
      if (change.swimlane && change.swimlane !== t.swimlane) { without(lane(t.swimlane).tasks, x => x === t); lane(change.swimlane).tasks.push(t) }
      Object.assign(t, change)
      if (!t.waiting || t.status === 'done') { t.waiting = false; t.question = '' }
    },
    DeleteTask: p => without(lane(task(p.id).swimlane).tasks, t => t.id === p.id),
    StartTask: p => {
      actions.Run({ feature: p.feature, session: 'task-' + p.id, argv: p.argv })
      Object.assign(task(p.id), { feature: p.feature, session: 'task-' + p.id, waiting: false, question: '' })
      results.StartTask = 'task-' + p.id
    },
    SetContextRules: p => { snap.contexts.find(c => c.name === p.context).rules = p.rules },
    SaveAgents: p => { snap.agents = results.SaveAgents = p.agents },
    StopMCP: () => { snap.mcp = { running: false, owner: '', port: 0 } },
    StartMCP: () => { snap.mcp = { running: true, owner: 'this app', port: 7777 } },
  }

  // Servers: gl.company.com is logged in, others once their login ran.
  // Sandboxes follow the features, plus one leftover and one of another tool.
  const others = [
    { name: 'jm-139031-old-search', owner: 'leftover', feature: '', workspace: '', agent: 'claude', state: 'stopped', cpus: 4, memory: '4g', disk: 812e6, ports: null, created: ago(9000), last_used: ago(5000) },
    { name: 'playground', owner: 'other', feature: '', workspace: '', agent: 'shell', state: 'running', cpus: 2, memory: '2g', disk: 40e6, ports: null, created: ago(700), last_used: ago(3) },
  ]
  const sandboxes = () => ({
    sandboxes: [...features().map(f => ({ name: f.sandbox, owner: 'feature', feature: f.name, workspace: f.workspace, agent: f.agent, image: f.image || '', state: f.state, cpus: 4, memory: '4g', disk: 1.34e9, ports: f.ports, created: f.created, last_used: ago(f.state === 'running' ? 0.2 : 1500) })), ...others],
    disk: { total: 6.2e9, reclaimable: 2.45e9 },
  })
  actions.SaveImage = p => { without(snap.images, i => i.name === p.image.name); snap.images.push(p.image) }
  actions.DeleteImage = p => without(snap.images, i => i.name === p.name)
  actions.StartSandbox = p => { feature(p.feature).state = 'running' }
  actions.StopSandbox = p => { const f = feature(p.feature); f.state = 'stopped'; f.sessions.forEach(s => { s.running = 0; s.wins.forEach(w => { w.running = false }) }) }
  actions.DeleteSandbox = p => without(others, s => s.name === p.name)

  const loggedIn = { 'gl.company.com': 'gitlab' }
  const login = p => {
    const host = p.host.replace(/^https?:\/\//, '').split('/')[0]
    const type = p.type || loggedIn[host] || (host === 'github.com' ? 'github' : '')
    const tool = { gitlab: 'glab', github: 'gh' }[type] || ''
    const state = loggedIn[host] ? 'ok' : type ? 'login' : 'unknown'
    return { host, type, tool, state, user: state === 'ok' ? 'me' : '', detail: '', command: state === 'login' ? `${tool} auth login --hostname ${host}` : '' }
  }
  window.mockLogin = loggedIn

  const listeners = {}
  window.runtime = {
    EventsOnMultiple(name, cb) { (listeners[name] = listeners[name] || []).push(cb); return () => { listeners[name] = listeners[name].filter(f => f !== cb) } },
    EventsEmit() {},
    ClipboardSetText: async text => { window.mockClipboard = text; await navigator.clipboard?.writeText(text); return true },
  }
  const emit = (name, ...a) => (listeners[name] || []).forEach(f => f(...a))
  // Like Claude, it takes the mouse (1002, 1006).
  const screen = '\x1b[?1002h\x1b[?1006h\x1b[1;38;5;208m✻ Welcome to Claude Code\x1b[0m\r\n\r\n  /help for help, /status for your current setup\r\n\r\n  cwd: /Users/me/.jalalarm/ws/feature-login\r\n\r\n' +
    '\x1b[38;5;245m> \x1b[0madd a login endpoint to api and a form to web\r\n\r\n' +
    '\x1b[32m⏺\x1b[0m I\'ll add the endpoint first. Reading api/login.go…\r\n\r\n' +
    '\x1b[32m⏺\x1b[0m \x1b[1mUpdate\x1b[0m(api/login.go)\r\n  ⎿  Updated api/login.go with 3 additions and 1 removal\r\n\r\n' +
    '\x1b[7m[main] 0:claude* 1:bash                                       "feature/login" 10:14\x1b[0m'
  window.go = { main: { App: {
    Call: async (method, params) => {
      if (actions[method]) actions[method](JSON.parse(params || '{}'))
      if (method === 'Sandboxes') return JSON.stringify(sandboxes())
      if (method === 'ServerGroups') {
        const { host, query } = JSON.parse(params)
        await new Promise(r => setTimeout(r, 150))
        const all = host.includes('github') ? ['acme'] : ['mobile', 'platform', 'platform/tools', 'team', ...(query ? ['team/deep/backend'] : [])]
        return JSON.stringify({ groups: all.filter(g => g.includes(query.toLowerCase())), more: !query })
      }
      if (method === 'SetClaudeToken' || method === 'RemoveClaudeToken') { snap.claude_token = method === 'SetClaudeToken'; return '{}' }
      if (method === 'ServerLogin') return JSON.stringify(login(JSON.parse(params)))
      if (method === 'ContextRepos') {
        const { query, from } = JSON.parse(params), q = query.toLowerCase()
        await new Promise(r => setTimeout(r, 150))
        const old = snap.contexts.some(c => c.name === JSON.parse(params).name && c.settings.archived)
          ? [{ full_name: 'platform/legacy-billing', source: 'gl.company.com/platform/legacy-billing', description: 'Replaced by billing', archived: true }] : []
        const repos = [...results.ContextRepos.repos, ...old, ...(q ? [{ full_name: 'platform/tools/deploy', source: 'gl.company.com/platform/tools/deploy', description: 'Only found by searching' }] : [])]
          .filter(r => (r.source + r.description).toLowerCase().includes(q))
          .filter(r => { const local = r.source.startsWith('/'); return !from || (from === 'local' ? local : from === 'remote' ? !local : r.source.startsWith(from + '/')) })
        const c = snap.contexts.find(c => c.name === JSON.parse(params).name)
        const failed = c.settings.servers.map(login).filter(s => s.state !== 'ok')
        return JSON.stringify({ repos, failed, more: !q })
      }
      return JSON.stringify(method in results ? results[method] : {})
    },
    OpenTerminal: async (id) => { setTimeout(() => emit('term:' + id, btoa(unescape(encodeURIComponent(screen)))), 50) },
    OpenManager: async (id, name) => {
      const m = snap.managers.find(m => m.name === name)
      const line = m.running ? 'still here' : 'started'
      m.running = true
      m.view = id
      setTimeout(() => emit('term:' + id, btoa(`${m.agent} ${name} ${line}\r\n`)), 50)
      return window.mockWarning || ''
    },
    StopManager: async name => { const m = snap.managers.find(m => m.name === name); m.running = false; emit('term-exit:' + m.view, 1) },
    OpenServerTerminal: async (id, host, type, action) => {
      setTimeout(() => emit('term:' + id, btoa(`$ ${type === 'github' ? 'gh' : 'glab'} auth login --hostname ${host}\r\n? Token: ****\r\nLogged in as me\r\n`)), 50)
      setTimeout(() => { loggedIn[host] = type; emit('term-exit:' + id, 0) }, window.mockLoginMs || 2500)
    },
    WriteTerminal: async () => {}, ResizeTerminal: async () => {}, CloseTerminal: async () => {},
    OpenExternal: async () => {},
    TerminalApps: async () => [{ id: 'terminal', name: 'Terminal' }, { id: 'ghostty', name: 'Ghostty' }],
    PickFolders: async () => ['/Users/me/My Code/tool', '/Users/me/My Code/site'],
    Home: async () => snap.home, Version: async () => snap.version,
  } } }
})()
