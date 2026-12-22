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
  w.confirm = () => true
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
  return { w, d, errors, calls, text, click, type, close: () => w.close() }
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

await check('sidebar shows hosts, workspaces, sessions, contexts', { kind: 'host', host: 'local' }, async p => {
  const side = p.text('.sidebar')
  for (const s of ['This machine', 'box', 'gpu', 'feature/login', 'fix/billing', 'main', 'review', 'org', 'perf/cache', 'Requests', '+ Remote host']) has(side, s)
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
  await p.click('Write')
  const c = p.calls.find(c => c.method === 'Decide')
  expect(c && c.params.mode === 'write' && c.params.slug === 'feature-login', 'Decide call: ' + JSON.stringify(c))
})

await check('workspace: repos, status, diff, push', { kind: 'ws', host: 'local', name: 'feature/login' }, async p => {
  await new Promise(r => setTimeout(r, 300))
  const m = p.text('.main')
  for (const s of ['feature/login', 'jm-139031-feature-login running', 'api', 'web', 'lib-auth', 'github.com/acme/api', 'Waiting for you', 'payments', 'claude, bash', '2/2 running', 'closed', 'localhost:3000', 'org']) has(m, s)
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
  has(p.text('.modal'), 'Push api, web')
  const box = [...p.d.querySelectorAll('.modal input[type=checkbox]')][0]
  box.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 50))
  const pushBtn = [...p.d.querySelectorAll('.modal button')].find(b => b.textContent.trim() === 'Push')
  pushBtn.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 300))
  const c = p.calls.find(c => c.method === 'Push')
  expect(c && c.params.pr === true && c.params.repos.join() === 'api,web', 'Push call: ' + JSON.stringify(c))
  const res = p.text('.results')
  for (const s of ['api: 4f1c2d9e8 → github.com/acme/api feature/login', 'pull/42', 'web: 2 uncommitted changes']) has(res, s)
})

await check('workspace: new session dialog', { kind: 'ws', host: 'local', name: 'feature/login' }, async p => {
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

await check('running session: tabs and terminal', { kind: 'session', host: 'local', ws: 'feature/login', name: 'main' }, async p => {
  const tabs = [...p.d.querySelectorAll('.tab')].map(t => t.textContent)
  expect(tabs.join('|') === '0claude|1bash', 'tabs ' + tabs.join('|'))
  expect(p.d.querySelector('.terminal .xterm'), 'no xterm in the terminal view')
  await p.click('1bash')
  const c = p.calls.find(c => c.method === 'SelectWindow')
  expect(c && c.params.window === '1' && c.params.session === 'main', 'SelectWindow ' + JSON.stringify(c))
  for (const s of ['New window', 'Open in Terminal', 'Delete']) has(p.text('.pane-head'), s)
})

await check('closed session: resume', { kind: 'session', host: 'local', ws: 'feature/login', name: 'review' }, async p => {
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
  has(p.text('.main'), 'acme/billing')
  await p.click('Edit')
  const area = [...p.d.querySelectorAll('textarea')].find(t => t.value.startsWith('read:'))
  expect(area && area.value === 'read: *', 'auto-approve text ' + area?.value)
  await p.click('Save')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && c.params.context.remote === 'github:acme' && c.params.context.auto_approve[0].mode === 'read', 'SaveContext ' + JSON.stringify(c))
})

await check('new workspace dialog creates and starts main', { kind: 'host', host: 'local' }, async p => {
  await p.click('New workspace')
  has(p.text('.modal'), 'New workspace')
  await p.type(p.d.querySelector('.modal input'), 'feature/new')
  const create = [...p.d.querySelectorAll('.modal button')].find(b => b.textContent.trim() === 'Create')
  create.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await new Promise(r => setTimeout(r, 400))
  const cw = p.calls.find(c => c.method === 'CreateWorkspace')
  const run = p.calls.find(c => c.method === 'Run')
  expect(cw && cw.params.name === 'feature/new' && cw.params.contexts.join() === 'org', 'CreateWorkspace ' + JSON.stringify(cw))
  expect(run && run.params.session === 'main' && run.params.argv[0] === 'claude', 'Run ' + JSON.stringify(run))
})

await check('add host dialog', { kind: 'host', host: 'local' }, async p => {
  await p.click('+ Remote host')
  has(p.text('.modal'), 'Add a remote host')
})

console.log(failed ? `${failed} failed` : 'all passed')
process.exit(failed ? 1 : 0)
