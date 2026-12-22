// Stand-in for the Go side of jm-gui, for rendering the page in a browser.
(function () {
  const params = new URLSearchParams(location.search)
  const sel = params.get('sel')
  if (sel) localStorage.setItem('jm.sel', sel)
  localStorage.setItem('jm.open', JSON.stringify({ box: true, gpu: true }))

  const now = Date.now()
  const ago = m => new Date(now - m * 60000).toISOString()
  const snap = {
    home: '/Users/me/.jalalarm', version: 'bd46d7a', os: 'darwin',
    contexts: [{
      name: 'org',
      items: [
        { type: 'remote', address: 'github:acme' },
        { type: 'local', address: '/Users/me/code/web' },
        { type: 'local-root', address: '/Users/me/work' },
        { type: 'auto-approve', address: 'read: *' },
        { type: 'workspace', address: 'shop' },
      ],
      settings: { name: 'org', docs: '', remote: 'github:acme', local: ['/Users/me/code/web'], local_roots: ['/Users/me/work'], default_repos: [], auto_approve: [{ mode: 'read', repos: ['*'] }], policy: 'Never push to main.', ssh_key: '', notify: '', memory: '', cpus: 0 },
      workspaces: ['shop'],
    }],
    workspaces: [{
      name: 'shop', contexts: ['org'], auto_approve: null, memory: '', cpus: 0, created: ago(4000),
      repos: [
        { name: 'api', mode: 'write', source: 'github.com/acme/api' },
        { name: 'web', mode: 'write', source: '/Users/me/code/web' },
        { name: 'docs', mode: 'read', source: 'github.com/acme/docs' },
      ],
      features: [{
      name: 'feature/login', workspace: 'shop', missing: ['github.com/acme/docs'], folder: '/Users/me/.jalalarm/ws/feature-login', sandbox: 'jm-139031-feature-login', state: 'running', agent: 'claude',
      ports: [{ host: 3000, sandbox: 3000 }], pending: 1, created: ago(180),
      repos: [
        { name: 'api', mode: 'write', source: 'github.com/acme/api' },
        { name: 'web', mode: 'write', source: '/Users/me/code/web' },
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
      name: 'fix/billing', workspace: 'shop', missing: [], folder: '/Users/me/.jalalarm/ws/fix-billing', sandbox: 'jm-139031-fix-billing', state: 'stopped', agent: 'claude',
      ports: [], pending: 0, created: ago(3000), repos: [{ name: 'billing', mode: 'write', source: 'github.com/acme/billing' }], sessions: [],
    }],
    }, { name: 'empty', contexts: [], repos: [], features: [], auto_approve: null, memory: '', cpus: 0, created: ago(10) }],
    requests: [{ id: '1222-101500-abc', feature: 'feature/login', slug: 'feature-login', repo: 'github.com/acme/payments', ref: 'payments', mode: 'write', reason: 'login needs the payments session API', via: 'mcp', status: 'pending', created: ago(4), error: '' }],
    mcp: { running: true, owner: 'this app', port: 7777 },
    claude_token: true,
    log: ['10:12:01 cloned api', '10:12:04 cloned web', '10:12:09 sandbox jm-139031-feature-login created'],
  }
  const results = {
    Snapshot: snap,
    Push: [
      { repo: 'api', source: 'github.com/acme/api', target: 'github.com/acme/api feature/login', commit: '4f1c2d9e8a7b', pr: 'https://github.com/acme/api/pull/42' },
      { repo: 'web', source: '/Users/me/code/web', target: '', commit: '', error: '2 uncommitted changes; commit them in the sandbox or push with force' },
    ],
    RepoStatus: [
      { name: 'api', mode: 'write', source: 'github.com/acme/api', branch: 'feature/login', commits: 3, uncommitted: 2, pushed: false },
      { name: 'web', mode: 'write', source: '/Users/me/code/web', branch: 'feature/login', commits: 1, uncommitted: 0, pushed: true },
      { name: 'lib-auth', mode: 'read', source: 'github.com/acme/lib-auth', branch: '', commits: 0, uncommitted: 0, pushed: true },
    ],
    ContextRepos: [{ full_name: 'web', source: '/Users/me/code/web', description: 'local: /Users/me/code/web' }, { full_name: 'acme/api', source: 'github.com/acme/api', description: 'Public API' }, { full_name: 'acme/billing', source: 'github.com/acme/billing', description: 'Invoices and payments' }],
    Sync: { cloned: ['github.com/acme/docs'], synced: ['github.com/acme/api', '/Users/me/code/web'] },
    Diff: 'diff --git a/api/login.go b/api/login.go\nindex 1..2 100644\n--- a/api/login.go\n+++ b/api/login.go\n@@ -1,3 +1,4 @@\n package api\n-func Login() {}\n+func Login(user string) error {\n+\treturn nil\n+}\n',
  }
  const remoteSnap = JSON.parse(JSON.stringify(snap))
  remoteSnap.home = '/srv/jalalarm'; remoteSnap.os = 'linux'; remoteSnap.requests = []
  remoteSnap.workspaces = [{ ...snap.workspaces[0], name: 'infra', features: [{ ...snap.workspaces[0].features[1], name: 'perf/cache', workspace: 'infra', pending: 0, state: 'running',
    sessions: [{ name: 'main', windows: 1, running: 1, attached: true, created: ago(30), wins: [{ index: 0, name: 'claude', running: true, active: true }] }] }] }]
  remoteSnap.mcp = { running: true, owner: 'jm mcp (pid 4121)', port: 7777 }

  const listeners = {}
  window.runtime = {
    EventsOnMultiple(name, cb) { (listeners[name] = listeners[name] || []).push(cb); return () => { listeners[name] = listeners[name].filter(f => f !== cb) } },
    EventsEmit() {},
  }
  const emit = (name, ...a) => (listeners[name] || []).forEach(f => f(...a))
  const screen = '\x1b[1;38;5;208m✻ Welcome to Claude Code\x1b[0m\r\n\r\n  /help for help, /status for your current setup\r\n\r\n  cwd: /Users/me/.jalalarm/ws/feature-login\r\n\r\n' +
    '\x1b[38;5;245m> \x1b[0madd a login endpoint to api and a form to web\r\n\r\n' +
    '\x1b[32m⏺\x1b[0m I\'ll add the endpoint first. Reading api/login.go…\r\n\r\n' +
    '\x1b[32m⏺\x1b[0m \x1b[1mUpdate\x1b[0m(api/login.go)\r\n  ⎿  Updated api/login.go with 3 additions and 1 removal\r\n\r\n' +
    '\x1b[7m[main] 0:claude* 1:bash                                       "feature/login" 10:14\x1b[0m'
  window.go = { main: { App: {
    Call: async (host, method) => {
      if (host === 'gpu') throw 'gpu: ssh: connect to host gpu.example.com port 22: Connection refused'
      if (method === 'Snapshot') return JSON.stringify(host === 'box' ? remoteSnap : snap)
      return JSON.stringify(method in results ? results[method] : {})
    },
    Hosts: async () => [
      { name: 'local', home: '/Users/me/.jalalarm', local: true, connected: true },
      { name: 'box', ssh: 'me@box.example.com', local: false, connected: true },
      { name: 'gpu', ssh: 'me@gpu.example.com', local: false, connected: false, error: 'gpu: ssh: connect to host gpu.example.com port 22: Connection refused' },
    ],
    OpenTerminal: async (id) => { setTimeout(() => emit('term:' + id, btoa(unescape(encodeURIComponent(screen)))), 50) },
    WriteTerminal: async () => {}, ResizeTerminal: async () => {}, CloseTerminal: async () => {},
    OpenExternal: async () => {}, SaveHost: async () => {}, RemoveHost: async () => {}, Reconnect: async () => {},
    PickFolder: async () => '/Users/me/My Code/tool',
    Home: async () => snap.home, Version: async () => snap.version,
  } } }
})()
