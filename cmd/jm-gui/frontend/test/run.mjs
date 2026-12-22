// Renders the built page in jsdom with a stand-in for the Go side
// (mock.js: sample hosts, workspaces, sessions, a pending request) and walks
// every view, clicking the main actions and checking the jm calls they make.
// Run with npm test (builds first).
import { JSDOM, VirtualConsole } from 'jsdom'
import fs from 'node:fs'

const here = new URL('.', import.meta.url)
const appJS = fs.readFileSync(new URL('.out/app.js', here), 'utf8')
const mockJS = fs.readFileSync(new URL('mock.js', here), 'utf8')
const sleep = ms => new Promise(r => setTimeout(r, ms))
let failed = 0

async function open(sel) {
  const errors = []
  const vc = new VirtualConsole()
  vc.on('jsdomError', e => { if (!/Not implemented|Could not parse CSS/.test(String(e.message))) errors.push('jsdom: ' + e.message) })
  vc.on('error', (...a) => errors.push('console.error: ' + a.map(String).join(' ').slice(0, 300)))
  const dom = new JSDOM('<!DOCTYPE html><html><head></head><body><div id="root"></div></body></html>', {
    url: 'http://localhost/?sel=' + encodeURIComponent(JSON.stringify(sel)),
    runScripts: 'outside-only', pretendToBeVisual: true, virtualConsole: vc,
  })
  const w = dom.window
  w.ResizeObserver = class { observe() {} disconnect() {} unobserve() {} }
  w.matchMedia = () => ({ matches: false, addListener() {}, removeListener() {}, addEventListener() {}, removeEventListener() {} })
  w.HTMLCanvasElement.prototype.getContext = () => new Proxy({}, { get: (t, k) => k === 'measureText' ? () => ({ width: 8 }) : (k in t ? t[k] : () => ({ data: [] })), set: (t, k, v) => { t[k] = v; return true } })
  w.confirm = () => false // the macOS web view: no dialog, always no
  w.addEventListener('error', e => errors.push('error: ' + (e.error?.stack || e.message)))
  w.addEventListener('unhandledrejection', e => errors.push('rejection: ' + e.reason))
  w.eval(mockJS)
  const calls = []
  const real = w.go.main.App.Call
  w.go.main.App.Call = (host, method, params) => { calls.push({ host, method, params: JSON.parse(params || '{}') }); return real(host, method, params) }
  w.eval(appJS)
  await sleep(600)
  const d = w.document
  const text = sel => (d.querySelector(sel)?.textContent ?? '')
  const buttons = () => [...d.querySelectorAll('button')]
  const click = async label => {
    const b = buttons().find(b => b.textContent.trim() === label || b.title === label)
    if (!b) throw new Error(`no button "${label}"; have: ${buttons().map(b => b.textContent.trim() || b.title).join(' | ')}`)
    b.dispatchEvent(new w.MouseEvent('click', { bubbles: true }))
    await sleep(300)
  }
  const type = async (input, value) => {
    const setter = Object.getOwnPropertyDescriptor(w.HTMLInputElement.prototype, 'value').set
    setter.call(input, value)
    input.dispatchEvent(new w.Event('input', { bubbles: true }))
    await sleep(50)
  }
  // answer presses a button of the open dialog.
  const answer = async label => {
    const b = [...d.querySelectorAll('.modal .modal-actions button')].find(b => b.textContent.trim() === label)
    if (!b) throw new Error(`no "${label}" in the dialog: ${text('.modal')}`)
    b.dispatchEvent(new w.MouseEvent('click', { bubbles: true }))
    await sleep(300)
  }
  return { w, d, errors, calls, text, click, answer, type, close: () => w.close() }
}

async function check(name, sel, fn) {
  const p = await open(sel)
  try {
    await fn(p)
    if (p.errors.length) throw new Error(p.errors.join('\n'))
    console.log('ok  ', name)
  } catch (e) {
    failed++
    console.log('FAIL', name, '\n     ', String(e.stack || e).split('\n').slice(0, 6).join('\n      '))
  } finally {
    p.close()
  }
}

const expect = (cond, msg) => { if (!cond) throw new Error(msg) }
const has = (s, sub) => expect(s.includes(sub), `missing "${sub}" in: ${s.slice(0, 400)}`)

await check('sidebar shows hosts, workspaces, features, sessions, contexts', { kind: 'host', host: 'local' }, async p => {
  const side = p.text('.sidebar')
  for (const s of ['This machine', 'box', 'gpu', 'shop', 'feature/login', 'fix/billing', 'main', 'review', 'org', 'perf/cache', 'Requests', '+ Remote host']) has(side, s)
  has(p.text('.side-error') + p.text('.sidebar'), 'Connection refused')
})

await check('this machine: tool server, token, activity', { kind: 'host', host: 'local' }, async p => {
  const m = p.text('.main')
  for (const s of ['This machine', 'Served by this app on port 7777', 'claude setup-token is stored', 'cloned api']) has(m, s)
  await p.click('Stop')
  expect(p.calls.some(c => c.method === 'StopMCP'), 'Stop did not call StopMCP')
})

await check('remote host pane', { kind: 'host', host: 'box' }, async p => {
  const m = p.text('.main')
  for (const s of ['ssh me@box.example.com', 'jm mcp (pid 4121)', '/srv/jalalarm', 'Reconnect']) has(m, s)
  expect(p.calls.some(c => c.host === 'box' && c.method === 'Snapshot'), 'no snapshot of box')
})

await check('unreachable host shows the ssh error', { kind: 'host', host: 'gpu' }, async p => {
  has(p.text('.main'), 'Connection refused')
})

await check('requests: answer with Write', { kind: 'approvals' }, async p => {
  const m = p.text('.main')
  for (const s of ['payments', 'feature/login', 'login needs the payments session API', 'Read-only', 'Deny']) has(m, s)
  const box = p.d.querySelector('.request input[type=checkbox]')
  box.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await p.click('Write')
  const c = p.calls.find(c => c.method === 'Decide')
  expect(c && c.params.mode === 'write' && c.params.to_workspace === true && c.params.slug === 'feature-login', 'Decide call: ' + JSON.stringify(c))
})

await check('feature: repos, status, diff, push', { kind: 'feature', host: 'local', name: 'feature/login' }, async p => {
  await new Promise(r => setTimeout(r, 300))
  const m = p.text('.main')
  for (const s of ['feature/login', 'jm-139031-feature-login running', 'api', 'web', 'lib-auth', 'github.com/acme/api', 'Waiting for you', 'payments', 'claude, bash', '2/2 running', 'closed', 'localhost:3000', 'shop', 'not cloned here', 'github.com/acme/docs']) has(m, s)
  expect(p.calls.some(c => c.method === 'RepoStatus'), 'no RepoStatus call')
  const rows = [...p.d.querySelectorAll('tbody tr')].map(r => r.textContent)
  expect(rows.some(r => r.includes('api') && r.includes('feature/login') && r.includes('no')), 'api status row: ' + rows.join(' / '))
  await p.click('Diff')
  has(p.text('.modal'), '+func Login(user string) error {')
  expect(p.d.querySelectorAll('.diff .add').length === 3 && p.d.querySelectorAll('.diff .del').length === 1, 'diff colouring')
  p.d.querySelector('.modal .x').dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 200))
  expect(!p.d.querySelector('.modal'), 'diff dialog did not close')
  await p.click('Push')
  has(p.text('.modal'), 'Push 2 repos')
  has(p.text('.modal'), 'github.com/acme/api')
  const box = [...p.d.querySelectorAll('.modal input[type=checkbox]')][0]
  box.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 50))
  const pushBtn = [...p.d.querySelectorAll('.modal button')].find(b => b.textContent.trim() === 'Push')
  pushBtn.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 300))
  const c = p.calls.find(c => c.method === 'Push')
  expect(c && c.params.pr === true && c.params.repos.join() === 'api,web', 'Push call: ' + JSON.stringify(c))
  const res = p.text('.results')
  for (const s of ['github.com/acme/api: 4f1c2d9e8 → github.com/acme/api feature/login', 'pull/42', '/Users/me/code/web: 2 uncommitted changes']) has(res, s)
})

await check('feature: new session dialog', { kind: 'feature', host: 'local', name: 'feature/login' }, async p => {
  await p.click('New session')
  const inputs = [...p.d.querySelectorAll('.modal input')]
  expect(inputs[0].value === 'main-2', 'default session name ' + inputs[0].value)
  await p.type(inputs[1], 'claude --model opus')
  const start = [...p.d.querySelectorAll('.modal button')].find(b => b.textContent.trim() === 'Start')
  start.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 300))
  const c = p.calls.find(c => c.method === 'Run')
  expect(c && c.params.session === 'main-2' && c.params.argv.join(' ') === 'claude --model opus', 'Run call: ' + JSON.stringify(c))
})

await check('running session: tabs and terminal', { kind: 'session', host: 'local', feature: 'feature/login', name: 'main' }, async p => {
  const tabs = [...p.d.querySelectorAll('.tab-name')].map(t => t.textContent)
  expect(tabs.join('|') === '0claude|1bash', 'tabs ' + tabs.join('|'))
  expect(p.d.querySelector('.terminal .xterm'), 'no xterm in the terminal view')
  await p.click('1bash')
  const c = p.calls.find(c => c.method === 'SelectWindow')
  expect(c && c.params.window === '1' && c.params.session === 'main', 'SelectWindow ' + JSON.stringify(c))
  for (const s of ['New window', 'Open in Terminal', 'Delete']) has(p.text('.pane-head'), s)
})

await check('close a window from its tab', { kind: 'session', host: 'local', feature: 'feature/login', name: 'main' }, async p => {
  await p.click('Close bash')
  has(p.text('.modal'), 'Close bash? Its program is stopped.')
  await p.answer('Cancel')
  expect(!p.d.querySelector('.modal'), 'dialog still open')
  expect(!p.calls.some(c => c.method === 'CloseWindow'), 'closed although cancelled')
  await p.click('Close bash')
  await p.answer('Close')
  const c = p.calls.find(c => c.method === 'CloseWindow')
  expect(c && c.params.session === 'main' && c.params.name === 'bash' && c.params.index === 1, 'CloseWindow ' + JSON.stringify(c))
  expect(!p.calls.some(c => c.method === 'SelectWindow'), 'closing also switched windows')
})

await check('delete a session', { kind: 'session', host: 'local', feature: 'feature/login', name: 'main' }, async p => {
  await p.click('Delete')
  await p.answer('Delete')
  const c = p.calls.find(c => c.method === 'DeleteSession')
  expect(c && c.params.session === 'main', 'DeleteSession ' + JSON.stringify(c))
})

await check('delete a feature with unpushed work asks twice', { kind: 'feature', host: 'local', name: 'feature/login' }, async p => {
  const call = p.w.go.main.App.Call
  p.w.go.main.App.Call = async (host, method, params) => {
    const res = await call(host, method, params)
    if (method === 'DeleteFeature' && !JSON.parse(params).force) throw 'api has unpushed work'
    return res
  }
  await p.click('Delete')
  await p.answer('Delete')
  await p.answer('Delete anyway')
  const forced = p.calls.filter(c => c.method === 'DeleteFeature').map(c => c.params.force)
  expect(forced.join() === 'false,true', 'DeleteFeature force ' + forced)
})

await check('remove a clone', { kind: 'feature', host: 'local', name: 'feature/login' }, async p => {
  await p.click('remove')
  await p.answer('Remove')
  expect(p.calls.some(c => c.method === 'DeleteClone'), 'no DeleteClone call')
})

await check('closed session: resume', { kind: 'session', host: 'local', feature: 'feature/login', name: 'review' }, async p => {
  has(p.text('.main'), 'This session is closed')
  expect(!p.d.querySelector('.terminal'), 'terminal shown for a closed session')
  await p.click('Resume')
  const c = p.calls.find(c => c.method === 'Resume')
  expect(c && c.params.session === 'review', 'Resume ' + JSON.stringify(c))
})

await check('context: items, editor, offered repos', { kind: 'ctx', host: 'local', name: 'org' }, async p => {
  const m = p.text('.main')
  for (const s of ['github:acme', '/Users/me/code/web', 'local-root', 'Never push to main.']) has(m, s)
  await p.click('List repos')
  has(p.text('.main'), 'github.com/acme/billing')
  await p.click('add')
  const add = p.calls.find(c => c.method === 'AddRepo')
  expect(add && add.params.ws === 'shop' && add.params.ref === '/Users/me/code/web', 'AddRepo ' + JSON.stringify(add))
  await p.click('Edit')
  const area = [...p.d.querySelectorAll('textarea')].find(t => t.value.startsWith('read:'))
  expect(area && area.value === 'read: *', 'auto-approve text ' + area?.value)
  await p.click('Save')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && c.params.context.remote === 'github:acme' && c.params.context.auto_approve[0].mode === 'read', 'SaveContext ' + JSON.stringify(c))
})

await check('new workspace dialog: repos by full path', { kind: 'host', host: 'local' }, async p => {
  await p.click('New workspace')
  await p.type(p.d.querySelector('.modal input'), 'pay')
  await p.click('Choose folder…')
  await p.click('Choose folder…')
  const area = p.d.querySelector('.modal textarea')
  expect(area.value === '/Users/me/My Code/tool', 'repos text ' + area.value)
  await p.answer('Create')
  const c = p.calls.find(c => c.method === 'CreateWorkspace')
  expect(c && c.params.name === 'pay' && c.params.contexts.join() === 'org' && JSON.stringify(c.params.repos) === '["/Users/me/My Code/tool"]', 'CreateWorkspace ' + JSON.stringify(c))
  expect(!p.calls.some(c => c.method === 'CreateFeature' || c.method === 'Run'), 'a feature was started')
})

await check('new feature dialog creates it and starts main', { kind: 'ws', host: 'local', name: 'shop' }, async p => {
  await p.click('New feature')
  for (const s of ['New feature in shop', 'github.com/acme/api', '/Users/me/code/web', 'github.com/acme/docs (read-only)']) has(p.text('.modal'), s)
  await p.type(p.d.querySelector('.modal input'), 'feature/new')
  await p.answer('Create')
  await new Promise(r => setTimeout(r, 200))
  const cf = p.calls.find(c => c.method === 'CreateFeature')
  const run = p.calls.find(c => c.method === 'Run')
  expect(cf && cf.params.ws === 'shop' && cf.params.name === 'feature/new', 'CreateFeature ' + JSON.stringify(cf))
  expect(run && run.params.feature === 'feature/new' && run.params.session === 'main' && run.params.argv[0] === 'claude', 'Run ' + JSON.stringify(run))
})

await check('workspace: features, repos, add and remove', { kind: 'ws', host: 'local', name: 'shop' }, async p => {
  const m = p.text('.main')
  for (const s of ['3 repos · 2 features', 'feature/login', 'fix/billing', '1 to sync', '/Users/me/code/web', 'github.com/acme/api', 'org']) has(m, s)
  expect([...p.d.querySelectorAll('.pane-head button')].find(b => b.textContent === 'Delete').disabled, 'Delete enabled with features')
  await p.click('Add repos')
  await p.click('Choose folder…')
  await p.answer('Add')
  const a = p.calls.find(c => c.method === 'AddRepo')
  expect(a && a.params.ws === 'shop' && a.params.ref === '/Users/me/My Code/tool', 'AddRepo ' + JSON.stringify(a))
  await p.click('remove')
  await p.answer('Remove')
  const d = p.calls.find(c => c.method === 'DeleteRepo')
  expect(d && d.params.ws === 'shop' && d.params.source === 'github.com/acme/api', 'DeleteRepo ' + JSON.stringify(d))
})

await check('delete an empty workspace', { kind: 'ws', host: 'local', name: 'empty' }, async p => {
  await p.click('Delete')
  await p.answer('Delete')
  expect(p.calls.some(c => c.method === 'DeleteWorkspace' && c.params.name === 'empty'), 'no DeleteWorkspace call')
})

await check('feature: sync clones missing repos', { kind: 'feature', host: 'local', name: 'feature/login' }, async p => {
  await p.click('Sync')
  const c = p.calls.find(c => c.method === 'Sync')
  expect(c && c.params.feature === 'feature/login' && c.params.repos.length === 0, 'Sync ' + JSON.stringify(c))
  has(p.text('.notices'), 'cloned github.com/acme/docs')
})

await check('selection saved by an older version', { kind: 'session', host: 'local', ws: 'old', name: 'main' }, async p => {
  has(p.text('.main'), 'This machine')
})

await check('add host dialog', { kind: 'host', host: 'local' }, async p => {
  await p.click('+ Remote host')
  has(p.text('.modal'), 'Add a remote host')
})

console.log(failed ? `${failed} failed` : 'all passed')
process.exit(failed ? 1 : 0)
