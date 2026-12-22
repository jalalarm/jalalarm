// Renders the built page in jsdom with a stand-in for the Go side
// (mock.js: sample workspaces, sessions, a pending request) and walks
// every view, clicking the main actions and checking the jm calls they make.
// Run with npm test (builds first).
import { JSDOM, VirtualConsole } from 'jsdom'
import fs from 'node:fs'

const here = new URL('.', import.meta.url)
const appJS = fs.readFileSync(new URL('.out/app.js', here), 'utf8')
const mockJS = fs.readFileSync(new URL('mock.js', here), 'utf8')
const sleep = ms => new Promise(r => setTimeout(r, ms))
let failed = 0

async function open(sel, change) {
  const errors = []
  const vc = new VirtualConsole()
  vc.on('jsdomError', e => { if (!/Not implemented|Could not parse CSS/.test(String(e.message))) errors.push('jsdom: ' + e.message) })
  vc.on('error', (...a) => errors.push('console.error: ' + a.map(String).join(' ').slice(0, 300)))
  const dom = new JSDOM('<!DOCTYPE html><html><head></head><body><div id="root"></div></body></html>', {
    url: 'http://localhost/?sel=' + encodeURIComponent(JSON.stringify(sel)),
    runScripts: 'outside-only', pretendToBeVisual: true, virtualConsole: vc,
  })
  const w = dom.window
  // Gives xterm a character size (it measures 32 characters), so the mouse works.
  const measured = (name, size) => Object.defineProperty(w.HTMLElement.prototype, name, { get() { return this.className === 'xterm-char-measure-element' ? size : 0 } })
  measured('offsetWidth', 8 * 32)
  measured('offsetHeight', 16)
  w.ResizeObserver = class { observe() {} disconnect() {} unobserve() {} }
  // The system's colors: dark until systemLight changes them.
  const media = new w.EventTarget()
  media.matches = false
  media.addListener = media.removeListener = () => {}
  w.matchMedia = () => media
  const systemLight = on => { media.matches = on; media.dispatchEvent(new w.Event('change')) }
  w.HTMLCanvasElement.prototype.getContext = () => new Proxy({}, { get: (t, k) => k === 'measureText' ? () => ({ width: 8 }) : (k in t ? t[k] : () => ({ data: [] })), set: (t, k, v) => { t[k] = v; return true } })
  w.confirm = () => false // the macOS web view: no dialog, always no
  w.addEventListener('error', e => errors.push('error: ' + (e.error?.stack || e.message)))
  w.addEventListener('unhandledrejection', e => errors.push('rejection: ' + e.reason))
  w.eval(mockJS)
  const calls = []
  const plain = w.go.main.App.Call
  // change overrides parts of the sample snapshot.
  const real = async (method, params) => {
    const res = await plain(method, params)
    return method === 'Snapshot' && change ? JSON.stringify({ ...JSON.parse(res), ...change }) : res
  }
  // Calls of the app itself, not of jm, are noted the same way.
  for (const m of ['OpenManager', 'StopManager', 'CloseTerminal']) {
    const f = w.go.main.App[m]
    w.go.main.App[m] = (...params) => { calls.push({ method: m, params }); return f(...params) }
  }
  w.go.main.App.Call = (method, params) => { calls.push({ method, params: JSON.parse(params || '{}') }); return real(method, params) }
  w.eval(appJS)
  await sleep(600)
  const d = w.document
  const text = sel => (d.querySelector(sel)?.textContent ?? '')
  const buttons = () => [...d.querySelectorAll('button')]
  const click = async label => {
    const b = buttons().find(b => b.textContent.trim() === label || b.title === label) ?? [...d.querySelectorAll('.sidebar .item')].find(i => i.textContent.trim() === label)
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
  return { w, d, errors, calls, text, click, answer, type, systemLight, close: () => w.close() }
}

// Checks mostly wait, and each has a page of its own, so several run at once.
const AT_ONCE = 8
const LIMIT = 45_000 // ms for one check, so that none hangs the run
const running = new Set()

// check starts a check. It resolves when that has begun, not when it is done.
async function check(name, sel, fn, change) {
  while (running.size >= AT_ONCE) await Promise.race(running)
  const one = runCheck(name, sel, fn, change).finally(() => running.delete(one))
  running.add(one)
}

async function runCheck(name, sel, fn, change) {
  let p, timer
  const late = new Promise((_, no) => { timer = setTimeout(() => no(new Error(`not done after ${LIMIT / 1000} s`)), LIMIT) })
  try {
    p = await open(sel, change)
    await Promise.race([fn(p), late])
    if (p.errors.length) throw new Error(p.errors.join('\n'))
    console.log('ok  ', name)
  } catch (e) {
    failed++
    console.log('FAIL', name, '\n     ', String(e.stack || e).split('\n').slice(0, 6).join('\n      '))
  } finally {
    clearTimeout(timer)
    p?.close()
  }
}

const expect = (cond, msg) => { if (!cond) throw new Error(msg) }
const has = (s, sub) => expect(s.includes(sub), `missing "${sub}" in: ${s.slice(0, 400)}`)

const until = async (what, cond) => {
  for (let i = 0; i < 60; i++) { if (cond()) return; await sleep(50) }
  throw new Error('timed out: ' + what)
}

await check('left menu: events first, then management, workspaces, projects, contexts, sandboxes, settings', { kind: 'workspaces' }, async p => {
  const side = p.text('.sidebar')
  let at = -1
  for (const s of ['Events', 'Management', 'main', 'ops', 'Workspaces', 'shop', 'feature/login', 'main', 'review', 'fix/billing', 'empty', 'Projects', 'webshop', 'Contexts', 'org', 'Sandboxes', 'Settings']) {
    const i = side.indexOf(s, at + 1)
    expect(i > at, `"${s}" missing or out of order in: ${side}`)
    at = i
  }
  expect(!/this machine|remote/i.test(side), 'hosts in the menu: ' + side)
  has(p.text('.item.top.selected'), 'Workspaces')
})

await check('left menu: sections fold', { kind: 'feature', name: 'feature/login' }, async p => {
  const lit = () => [...p.d.querySelectorAll('.sidebar .selected .name, .sidebar .item.sub.selected')].map(e => e.textContent).join()
  has(lit(), 'feature/login')
  await p.click('Fold Workspaces')
  expect(!p.text('.sidebar').includes('fix/billing') && p.text('.sidebar').includes('org') && lit() === 'Workspaces', 'folded: ' + p.text('.sidebar') + ' lit ' + lit())
  expect(p.text('.crumbs') === 'Workspaces/shop/feature/login', 'folding left the page: ' + p.text('.crumbs'))
  has(p.w.localStorage.getItem('jm.open'), '"section/workspaces":false')
  await p.click('Unfold Workspaces')
  has(lit(), 'feature/login')
  // Adding to a folded section unfolds it.
  await p.click('Fold Contexts')
  await p.click('New context')
  has(p.text('.sidebar'), 'org')
  await p.click('Fold Management')
  expect(!p.text('.sidebar').includes('ops'), 'management not folded')
  await p.click('sbx kit')
  expect(lit() === 'sbx kit', 'lit ' + lit())
  await p.click('Fold Sandboxes')
  expect(lit() === 'Sandboxes' && !p.text('.sidebar').includes('Usage'), 'folded sandboxes, lit ' + lit())
})

// Every page: its breadcrumb, the lit menu entry, and no popup.
const login = { feature: 'feature/login' }
for (const [sel, crumbs, menu] of [
  [{ kind: 'workspaces' }, 'Workspaces', 'Workspaces'],
  [{ kind: 'ws-new' }, 'Workspaces/New workspace', 'Workspaces'],
  [{ kind: 'ws', name: 'shop' }, 'Workspaces/shop', 'shop'],
  [{ kind: 'ws-edit', name: 'shop' }, 'Workspaces/shop/Edit', 'shop'],
  [{ kind: 'ws-rules', name: 'shop' }, 'Workspaces/shop/Request rules', 'shop'],
  [{ kind: 'feature-new', ws: 'shop' }, 'Workspaces/shop/New feature', 'shop'],
  [{ kind: 'feature', name: 'feature/login' }, 'Workspaces/shop/feature/login', 'feature/login'],
  [{ kind: 'repo-add', ...login }, 'Workspaces/shop/feature/login/Add repos', 'feature/login'],
  [{ kind: 'push', ...login, repos: [] }, 'Workspaces/shop/feature/login/Push', 'feature/login'],
  [{ kind: 'diff', ...login }, 'Workspaces/shop/feature/login/Diff', 'feature/login'],
  [{ kind: 'session-new', ...login }, 'Workspaces/shop/feature/login/New session', 'feature/login'],
  [{ kind: 'session', ...login, name: 'main' }, 'Workspaces/shop/feature/login/main', 'main'],
  [{ kind: 'window-new', ...login, session: 'main' }, 'Workspaces/shop/feature/login/main/New window', 'main'],
  [{ kind: 'projects' }, 'Projects', 'Projects'],
  [{ kind: 'project-new' }, 'Projects/New project', 'Projects'],
  [{ kind: 'project', name: 'webshop' }, 'Projects/webshop', 'webshop'],
  [{ kind: 'project-edit', name: 'webshop' }, 'Projects/webshop/Edit', 'webshop'],
  [{ kind: 'lane-new', name: 'webshop' }, 'Projects/webshop/New swimlane', 'webshop'],
  [{ kind: 'lane-edit', project: 'webshop', lane: 1 }, 'Projects/webshop/Edit swimlane', 'webshop'],
  [{ kind: 'task-new', project: 'webshop', lane: 1 }, 'Projects/webshop/New task', 'webshop'],
  [{ kind: 'task', project: 'webshop', id: 2 }, 'Projects/webshop/Task 2', 'webshop'],
  [{ kind: 'task-edit', project: 'webshop', id: 2 }, 'Projects/webshop/Task 2/Edit', 'webshop'],
  [{ kind: 'task-start', project: 'webshop', id: 2 }, 'Projects/webshop/Task 2/Start agent', 'webshop'],
  [{ kind: 'contexts' }, 'Contexts', 'Contexts'],
  [{ kind: 'ctx-new' }, 'Contexts/New context', 'Contexts'],
  [{ kind: 'ctx', name: 'org' }, 'Contexts/org', 'org'],
  [{ kind: 'ctx-edit', name: 'org' }, 'Contexts/org/Edit', 'org'],
  [{ kind: 'ctx-rules', name: 'org' }, 'Contexts/org/Request rules', 'org'],
  [{ kind: 'managers' }, 'Management', 'Management'],
  [{ kind: 'manager-new' }, 'Management/New agent', 'Management'],
  [{ kind: 'manager', name: 'main' }, 'Management/main', 'main'],
  [{ kind: 'approvals' }, 'Events', 'Events'],
  [{ kind: 'sandboxes' }, 'Sandboxes/Usage', 'Usage'],
  [{ kind: 'kit' }, 'Sandboxes/sbx kit', 'sbx kit'],
  [{ kind: 'image-new' }, 'Sandboxes/sbx kit/New image', 'sbx kit'],
  [{ kind: 'image', name: 'go' }, 'Sandboxes/sbx kit/go', 'sbx kit'],
  [{ kind: 'settings' }, 'Settings', 'Settings'],
]) {
  await check(`page ${crumbs}`, sel, async p => {
    expect(p.text('.crumbs') === crumbs, `breadcrumb "${p.text('.crumbs')}"`)
    has(p.text('.sidebar .selected'), menu)
    expect(p.d.querySelectorAll('.sidebar .selected').length === 1, 'more than one lit menu entry')
    expect(p.d.querySelector('.main h2'), 'no title: ' + p.text('.main'))
    expect(!p.d.querySelector('.modal'), 'a popup')
  })
}

const board = { kind: 'project', name: 'webshop' }
const cell = (p, lane, status) => [...p.d.querySelectorAll('.lane')].find(l => l.textContent.includes(lane)).querySelector(`[data-status=${status}]`)
const typeText = async (p, text) => {
  const area = p.d.querySelector('textarea')
  Object.getOwnPropertyDescriptor(p.w.HTMLTextAreaElement.prototype, 'value').set.call(area, text)
  area.dispatchEvent(new p.w.Event('input', { bubbles: true }))
  await sleep(50)
}
const pick = async (p, label, value) => {
  const s = p.d.querySelector(`select[aria-label="${label}"]`)
  Object.getOwnPropertyDescriptor(p.w.HTMLSelectElement.prototype, 'value').set.call(s, value)
  s.dispatchEvent(new p.w.Event('change', { bubbles: true }))
  await sleep(300)
}
const called = (p, method, params) => {
  const c = p.calls.filter(c => c.method === method).pop()
  expect(c && JSON.stringify(c.params) === JSON.stringify(params), `${method} ${JSON.stringify(c?.params)}`)
}

await check('board: tasks in their columns, finished swimlanes at the bottom and collapsed', board, async p => {
  expect(p.text('.columns') === 'tododesignimplementtestdeploydone', p.text('.columns'))
  has(cell(p, 'Login with SSO', 'implement').textContent, 'Add the login endpoint')
  has(cell(p, 'Login with SSO', 'done').textContent, 'Choose the provider')
  const lanes = [...p.d.querySelectorAll('.lane')]
  expect(lanes.length === 3 && lanes[2].textContent.includes('Invoices as PDF') && !lanes[2].querySelector('.cells'), 'finished: ' + p.text('.main'))
  await p.click('Unfold Invoices as PDF')
  has(lanes[2].textContent, 'Render the PDF')
  await p.click('Finish') // the first swimlane, with open tasks
  has(p.text('.modal'), '3 tasks are not done')
  await p.answer('Finish')
  called(p, 'SetSwimlane', { id: 1, finished: true })
  has(p.text('.finished-lanes'), 'Login with SSO')
  expect(!p.text('.sidebar').includes('!'), 'a finished swimlane still asks')
})

await check('board: ! leads to the session that waits', board, async p => {
  has(p.text('.sidebar'), 'webshop!')
  await p.click('Fold Projects')
  has(p.text('.sidebar'), 'Projects!')
  const asks = p.d.querySelectorAll('.ask')
  expect(asks.length === 1 && asks[0].title.includes('Which key signs'), 'the !: ' + asks.length)
  asks[0].dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await sleep(200)
  has(p.text('.crumbs'), 'feature/login/main')
})

await check('board: drag a task to another column and swimlane', board, async p => {
  const data = { setData(_, v) { this.v = v }, getData() { return this.v } }
  const fire = (el, type) => { const e = new p.w.Event(type, { bubbles: true, cancelable: true }); e.dataTransfer = data; el.dispatchEvent(e) }
  fire(cell(p, 'Login with SSO', 'todo').querySelector('.card'), 'dragstart')
  fire(cell(p, 'Faster search', 'design'), 'dragover')
  fire(cell(p, 'Faster search', 'design'), 'drop')
  await sleep(300)
  called(p, 'SetTask', { id: 4, status: 'design', swimlane: 3 })
  has(cell(p, 'Faster search', 'design').textContent, 'roll-out plan')
})

await check('descriptions are Markdown, without HTML or anything from outside', board, async p => {
  await p.click('Description')
  expect(p.text('.markdown h1') === 'Goal' && p.text('.markdown strong') === 'company account', p.text('.markdown'))
  expect(p.d.querySelectorAll('.markdown input[type=checkbox]').length === 2, 'no check list')
  expect(!p.d.querySelector('.markdown img, .markdown script') && !p.w.pwned, 'loaded something')
  has(p.text('.markdown'), '[image: logo]')
})

await check('new project, swimlane and task', { kind: 'project-new' }, async p => {
  await p.type(p.d.querySelector('.form input'), 'app')
  await p.click('Create')
  called(p, 'CreateProject', { name: 'app', workspace: 'shop' })
  await p.click('New swimlane')
  await p.type(p.d.querySelector('.form input'), 'Offline mode')
  await typeText(p, '## Why\n\nTrains.')
  await p.click('Preview')
  expect(p.text('.markdown h2') === 'Why', 'no preview')
  await p.click('Create')
  called(p, 'CreateSwimlane', { project: 'app', title: 'Offline mode', description: '## Why\n\nTrains.' })
  await p.click('+ New task')
  await p.type(p.d.querySelector('.form input'), 'Cache the pages')
  const file = p.d.querySelector('input[type=file]')
  Object.defineProperty(file, 'files', { value: [{ text: async () => '# From a file' }] })
  file.dispatchEvent(new p.w.Event('change', { bubbles: true }))
  await sleep(100)
  await p.click('Create')
  called(p, 'CreateTask', { swimlane: 100, title: 'Cache the pages', description: '# From a file' })
  has(cell(p, 'Offline mode', 'todo').textContent, 'Cache the pages')
})

await check('task: question, column, answered', { kind: 'task', project: 'webshop', id: 2 }, async p => {
  has(p.text('.task-asks'), 'Which key signs the tokens?')
  expect(p.d.querySelector('.markdown table'), 'no table in the description')
  await pick(p, 'Column', 'test')
  called(p, 'SetTask', { id: 2, status: 'test' })
  await p.click('Answered')
  called(p, 'SetTask', { id: 2, waiting: false })
  expect(!p.d.querySelector('.task-asks') && !p.text('.sidebar').includes('!'), 'still asks')
})

await check('task: start an agent in the feature of its swimlane', { kind: 'task', project: 'webshop', id: 4 }, async p => {
  await p.click('Start agent')
  expect(p.d.querySelector('select[aria-label=Feature]').value === 'feature/login', 'the feature is not preselected')
  await p.click('Start')
  called(p, 'StartTask', { id: 4, feature: 'feature/login', argv: ['claude', '--dangerously-skip-permissions'] })
  has(p.text('.crumbs'), 'feature/login/task-4')
})

await check('task: new feature for it, with an agent', { kind: 'task', project: 'webshop', id: 4 }, async p => {
  await p.click('New feature')
  has(p.text('.crumbs'), 'Workspaces/shop')
  expect(p.d.querySelector('.form input').value === 'write-the-roll-out-plan', 'name: ' + p.d.querySelector('.form input').value)
  await p.click('Create')
  await until('the session', () => p.text('.crumbs').includes('write-the-roll-out-plan/task-4'))
  called(p, 'SetTask', { id: 4, feature: 'write-the-roll-out-plan' })
  expect(!p.calls.some(c => c.method === 'Run'), 'also started a session without the task')
})

await check('sandboxes: stop, start, delete a leftover', { kind: 'sandboxes' }, async p => {
  const row = name => [...p.d.querySelectorAll('tbody tr')].find(r => r.textContent.includes(name))
  const press = async (name, label) => {
    const b = [...row(name).querySelectorAll('button')].find(b => b.textContent === label)
    expect(b, `no ${label} for ${name}: ${row(name).textContent}`)
    b.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
    await new Promise(r => setTimeout(r, 300))
  }
  has(row('feature/login').textContent, 'running')
  has(row('feature/login').textContent, '1.3 GB')
  has(p.text('.main'), '6.2 GB for all')
  expect(!row('playground').querySelector('button'), 'a button for a sandbox of another tool')
  await press('feature/login', 'Stop')
  has(p.text('.modal'), 'session main ends')
  await p.answer('Cancel')
  has(row('feature/login').textContent, 'running')
  await press('feature/login', 'Stop')
  await p.answer('Stop')
  has(row('feature/login').textContent, 'stopped')
  await press('fix/billing', 'Start')
  has(row('fix/billing').textContent, 'running')
  await press('fix/billing', 'Stop') // no session runs: no question
  has(row('fix/billing').textContent, 'stopped')
  await press('old-search', 'Delete')
  await p.answer('Delete')
  expect(!row('old-search'), 'the leftover is still there')
})

await check('images: create one', { kind: 'image-new' }, async p => {
  const inputs = p.d.querySelectorAll('.form input')
  await p.type(inputs[0], 'rust')
  await p.type(inputs[1], 'docker.io/acme/rust:1')
  await p.click('Create')
  const c = p.calls.find(c => c.method === 'SaveImage')
  expect(c && c.params.create && c.params.image.name === 'rust' && c.params.image.agent === 'claude' && c.params.image.template === 'docker.io/acme/rust:1', 'SaveImage ' + JSON.stringify(c))
  await new Promise(r => setTimeout(r, 300))
  has(p.text('.crumbs'), 'Sandboxes')
  has(p.text('.main'), 'docker.io/acme/rust:1')
})

await check('new feature from an image', { kind: 'feature-new', ws: 'shop' }, async p => {
  const image = [...p.d.querySelectorAll('.field')].find(f => f.textContent.startsWith('Image')).querySelector('select')
  Object.getOwnPropertyDescriptor(p.w.HTMLSelectElement.prototype, 'value').set.call(image, 'codex-ci')
  image.dispatchEvent(new p.w.Event('change', { bubbles: true }))
  await new Promise(r => setTimeout(r, 50))
  expect(p.d.querySelector('select[aria-label=Agent]').value === 'Codex', 'the agent of the image is not preselected')
  await p.type(p.d.querySelector('.form input'), 'feature/ci')
  await p.click('Create')
  await new Promise(r => setTimeout(r, 300))
  const c = p.calls.find(c => c.method === 'CreateFeature')
  expect(c && c.params.image === 'codex-ci' && c.params.agent === '', 'CreateFeature ' + JSON.stringify(c))
})

await check('breadcrumb leads back', { kind: 'diff', ...login }, async p => {
  has(p.text('.main'), '+func Login(user string) error {')
  expect(p.d.querySelectorAll('.diff .add').length === 3 && p.d.querySelectorAll('.diff .del').length === 1, 'diff colouring')
  const crumb = async label => {
    [...p.d.querySelectorAll('.crumb-link')].find(b => b.textContent === label).dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
    await sleep(100)
  }
  await crumb('feature/login')
  has(p.text('.main h2'), 'feature/login')
  await crumb('shop')
  has(p.text('.main h2'), 'shop')
  await crumb('Workspaces')
  has(p.text('.main h2'), 'Workspaces')
})

await check('no workspaces yet', { kind: 'workspaces' }, async p => {
  has(p.text('.main'), 'No workspaces yet')
  await p.click('New workspace')
  has(p.text('.crumbs'), 'New workspace')
}, { workspaces: [], contexts: null, requests: null })

await check('settings: tool server, token', { kind: 'settings' }, async p => {
  const m = p.text('.main')
  for (const s of ['Settings', '/Users/me/.jalalarm', 'Served by this app on port 7777', 'Token is set']) has(m, s)
  expect(!m.includes('Activity'), 'Activity is back')
  await p.click('Stop')
  expect(p.calls.some(c => c.method === 'StopMCP'), 'Stop did not call StopMCP')
})

await check('settings: the Claude token is set or can be added', { kind: 'settings' }, async p => {
  const box = () => p.d.querySelector('input[aria-label="Claude token"]')
  expect(!box(), 'a field for a token while one is set')
  await p.click('Delete')
  await p.answer('Delete')
  await until('deleted', () => p.text('.main').includes('No token') && box())
  await p.type(box(), 'sk-ant-oat01-new')
  await p.click('Save token')
  await until('set again', () => p.text('.main').includes('Token is set') && !box())
  const c = p.calls.find(c => c.method === 'SetClaudeToken')
  expect(c.params.token === 'sk-ant-oat01-new', 'SetClaudeToken ' + JSON.stringify(c))
})

await check('feature: the checkbox is part of the repo name', { kind: 'feature', name: 'feature/login' }, async p => {
  const box = name => p.d.querySelector(`input[aria-label="Select ${name}"]`)
  const cell = box('github.com/acme/api').closest('td')
  expect(cell.cellIndex === 0 && cell.textContent.includes('github.com/acme/api') && cell.closest('table').tHead.rows[0].cells[0].textContent === 'REPO', 'not in the REPO column')
  expect(box('github.com/acme/lib-auth').disabled, 'a read-only repo can be ticked')
  box('github.com/acme/api').click()
  await until('picked', () => [...p.d.querySelectorAll('button')].some(b => b.textContent === 'Push 1'))
})

await check('settings: the terminal app that sessions open in', { kind: 'settings' }, async p => {
  const radio = id => p.d.querySelector(`input[name=terminal][value=${id}]`)
  await until('listed', () => radio('ghostty'))
  expect(radio('terminal').checked, 'the default is not chosen')
  radio('ghostty').click()
  await until('chosen', () => radio('ghostty').checked && !radio('terminal').checked)
  let opened
  p.w.go.main.App.OpenExternal = async (s, app) => { opened = [s.feature, s.session, app].join() }
  const item = [...p.d.querySelectorAll('.item.session')].find(i => i.textContent.includes('main'))
  item.click()
  await until('session page', () => p.text('.pane-head').includes('Open in Terminal'))
  await p.click('Open in Terminal')
  expect(opened === 'feature/login,main,ghostty', 'opened ' + opened)
})

await check('requests: answer with Write', { kind: 'approvals' }, async p => {
  const m = p.text('.main')
  for (const s of ['payments', 'feature/login', 'login needs the payments session API', 'Read-only', 'Deny']) has(m, s)
  await p.click('Write')
  const c = p.calls.find(c => c.method === 'Decide')
  expect(c && c.params.mode === 'write' && c.params.slug === 'feature-login', 'Decide call: ' + JSON.stringify(c))
  // The answered request moves down into the history, above the older ones.
  const rows = () => [...p.d.querySelectorAll('.request-log tbody tr')].map(r => [...r.cells].map(c => c.textContent).join('|'))
  for (let i = 0; i < 40 && rows().length < 3; i++) await new Promise(r => setTimeout(r, 50))
  expect(![...p.d.querySelectorAll('.request')].some(r => r.textContent.includes('payments')), 'still waiting')
  const l = rows()
  expect(l.length === 3 && /payments.*\|Write\|feature\/login/.test(l[0]) && /secrets.*\|Denied\|fix\/billing/.test(l[1]) && /web\|Read-only · by a rule\|old\/search/.test(l[2]), 'history: ' + l.join(' / '))
})

await check('requests: packages are allowed once for a feature', { kind: 'approvals' }, async p => {
  const row = [...p.d.querySelectorAll('.request')].find(r => r.textContent.includes('Download packages from gl.company.com'))
  has(row.textContent, 'billing-client-2.1.0.gem, money-1.0.3.gem, auth-0.9.gem, log-1.0.gem, http-3.0.gem and 1 more')
  expect([...row.querySelectorAll('button')].map(b => b.textContent.trim()).join() === 'Allow for this feature,Deny', 'answers ' + row.textContent)
  await p.click('Allow for this feature')
  const c = p.calls.find(c => c.method === 'Decide')
  expect(c && c.params.mode === 'read' && c.params.id === '1222-101600-def', 'Decide ' + JSON.stringify(c))
  for (let i = 0; i < 40 && !p.text('.request-log').includes('Allowed'); i++) await new Promise(r => setTimeout(r, 50))
  has(p.text('.request-log tbody tr'), 'Packages from gl.company.com')
})

await check('feature: repos, status, diff, push', { kind: 'feature', name: 'feature/login' }, async p => {
  await new Promise(r => setTimeout(r, 300))
  const m = p.text('.main')
  for (const s of ['feature/login', 'api', 'web', 'lib-auth', 'github.com/acme/api', 'Waiting for you', 'payments', 'claude, bash', '2/2 running', 'closed', 'localhost:3000']) has(m, s)
  const head = p.d.querySelector('.pane-head .sub')
  expect(p.d.querySelectorAll('.pane-head .sub').length === 1 && head.textContent === '/Users/me/.jalalarm/ws/feature-login' && head.querySelector('.dot.run') && head.title.includes('jm-139031-feature-login running'), 'head ' + p.text('.pane-head'))
  expect(p.calls.some(c => c.method === 'RepoStatus'), 'no RepoStatus call')
  const rows = [...p.d.querySelectorAll('tbody tr')].map(r => r.textContent)
  expect(rows.some(r => r.includes('api') && r.includes('feature/login') && r.includes('no')), 'api status row: ' + rows.join(' / '))
  await p.click('Push')
  await until('counted', () => p.text('.main').includes('Push 2 repos'))
  expect(!p.text('.main').includes('acme/docs') && !p.text('.form').includes('Push even'), 'offers a repo without commits: ' + p.text('.form'))
  has(p.text('.form'), 'Push to local repo and then to repo origin')
  has(p.text('.main'), 'github.com/acme/api')
  p.d.querySelector('.form input[type=checkbox]').dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await p.click('Push')
  const c = p.calls.find(c => c.method === 'Push')
  expect(c && c.params.pr === true && c.params.repos.join() === 'api,web', 'Push call: ' + JSON.stringify(c))
  const res = [...p.d.querySelectorAll('.results')].pop().textContent
  for (const s of ['github.com/acme/api: 4f1c2d9e8 → github.com/acme/api feature/login', 'pull/42', '/Users/me/code/web: remote refused the branch']) has(res, s)
})

await check('feature: new session page', { kind: 'feature', name: 'feature/login' }, async p => {
  await p.click('New session')
  const inputs = [...p.d.querySelectorAll('.form input')]
  expect(inputs[0].value === 'main-2', 'default session name ' + inputs[0].value)
  expect(inputs[1].value === 'claude --dangerously-skip-permissions', 'command ' + inputs[1].value)
  const agent = p.d.querySelector('select[aria-label="Agent"]')
  const pick = async v => { Object.getOwnPropertyDescriptor(p.w.HTMLSelectElement.prototype, 'value').set.call(agent, v); agent.dispatchEvent(new p.w.Event('change', { bubbles: true })); await sleep(50) }
  expect([...agent.options].map(o => o.textContent).join() === 'Claude,Codex,Other command', 'agents ' + agent.textContent)
  await pick('Codex')
  expect(inputs[1].value === 'codex', 'command of Codex ' + inputs[1].value)
  await p.type(inputs[1], 'claude --model opus')
  expect(agent.value === '', 'changed command shown as ' + agent.value)
  await p.click('Start')
  const c = p.calls.find(c => c.method === 'Run')
  expect(c && c.params.session === 'main-2' && c.params.argv.join(' ') === 'claude --model opus', 'Run call: ' + JSON.stringify(c))
  has(p.text('.crumbs'), 'feature/login/main-2')
})

await check('running session: tabs and terminal', { kind: 'session', feature: 'feature/login', name: 'main' }, async p => {
  const tabs = [...p.d.querySelectorAll('.tab-name')].map(t => t.textContent)
  expect(tabs.join('|') === '0claude|1bash', 'tabs ' + tabs.join('|'))
  expect(p.d.querySelector('.terminal .xterm'), 'no xterm in the terminal view')
  await p.click('1bash')
  const c = p.calls.find(c => c.method === 'SelectWindow')
  expect(c && c.params.window === '1' && c.params.session === 'main', 'SelectWindow ' + JSON.stringify(c))
  for (const s of ['Open in Terminal', 'Delete']) has(p.text('.pane-head'), s)
  expect(p.d.querySelector('.tabs').lastElementChild.textContent === 'New window', 'New window is not after the tabs')
})

await check('tabs: a clicked one is active at once', { kind: 'session', feature: 'feature/login', name: 'main' }, async p => {
  const active = () => [...p.d.querySelectorAll('.tab.active .tab-name')].map(t => t.textContent).join()
  const tab = name => [...p.d.querySelectorAll('.tab-name')].find(t => t.textContent === name)
  const real = p.w.go.main.App.Call
  let finish
  p.w.go.main.App.Call = (method, params) => method === 'SelectWindow'
    ? new Promise((ok, fail) => { finish = { ok: () => ok(real(method, params)), fail } }) : real(method, params)
  expect(active() === '0claude', 'at first ' + active())
  tab('1bash').click()
  await sleep(50)
  expect(active() === '1bash', 'waits for the sandbox: ' + active())
  finish.ok()
  await sleep(300)
  expect(active() === '1bash', 'after the switch ' + active())
  tab('0claude').click()
  await sleep(50)
  expect(active() === '0claude', 'back ' + active())
  finish.fail('sandbox is gone')
  await until('failed switch undone', () => active() === '1bash')
})

await check('terminal: select and copy while a program has the mouse', { kind: 'session', feature: 'feature/login', name: 'main' }, async p => {
  const mac = p.w.navigator.platform.startsWith('Mac')
  has(p.text('.pane-head'), 'To copy: hold ' + (mac ? 'Option' : 'Shift'))
  const screen = p.d.querySelector('.xterm-screen')
  screen.style.padding = '0px' // jsdom has no default to compute
  const drag = async held => {
    const at = (type, x, buttons) => screen.dispatchEvent(new p.w.MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: 5, button: 0, buttons, detail: 1, ...held }))
    at('mousedown', 1, 1); at('mousemove', 180, 1); at('mouseup', 180, 0)
    await sleep(50)
  }
  const copy = () => p.d.querySelector('.xterm-helper-textarea').dispatchEvent(new p.w.KeyboardEvent('keydown',
    { key: mac ? 'c' : 'C', code: 'KeyC', keyCode: 67, bubbles: true, cancelable: true, ...(mac ? { metaKey: true } : { ctrlKey: true, shiftKey: true }) }))
  await drag({})
  copy()
  expect(p.w.mockClipboard === undefined, 'a plain drag selected: ' + p.w.mockClipboard)
  await drag(mac ? { altKey: true } : { shiftKey: true })
  copy()
  expect(/Welcome to Claude/.test(p.w.mockClipboard ?? ''), 'copied: ' + p.w.mockClipboard)
})

await check('close a window from its tab', { kind: 'session', feature: 'feature/login', name: 'main' }, async p => {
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

await check('delete a session', { kind: 'session', feature: 'feature/login', name: 'main' }, async p => {
  await p.click('Delete')
  await p.answer('Delete')
  const c = p.calls.find(c => c.method === 'DeleteSession')
  expect(c && c.params.session === 'main', 'DeleteSession ' + JSON.stringify(c))
})

await check('delete a feature with unpushed work asks twice', { kind: 'feature', name: 'feature/login' }, async p => {
  const call = p.w.go.main.App.Call
  p.w.go.main.App.Call = async (method, params) => {
    const res = await call(method, params)
    if (method === 'DeleteFeature' && !JSON.parse(params).force) throw 'api has unpushed work'
    return res
  }
  await p.click('Delete')
  await p.answer('Delete')
  await p.answer('Delete anyway')
  const forced = p.calls.filter(c => c.method === 'DeleteFeature').map(c => c.params.force)
  expect(forced.join() === 'false,true', 'DeleteFeature force ' + forced)
})

await check('remove a clone', { kind: 'feature', name: 'feature/login' }, async p => {
  await p.click('remove')
  await p.answer('Remove')
  expect(p.calls.some(c => c.method === 'DeleteClone'), 'no DeleteClone call')
})

await check('closed session: resume', { kind: 'session', feature: 'feature/login', name: 'review' }, async p => {
  has(p.text('.main'), 'This session is closed')
  expect(!p.d.querySelector('.terminal'), 'terminal shown for a closed session')
  await p.click('Resume')
  const c = p.calls.find(c => c.method === 'Resume')
  expect(c && c.params.session === 'review', 'Resume ' + JSON.stringify(c))
})

await check('context: items, editor, offered repos', { kind: 'ctx', name: 'org' }, async p => {
  const m = p.text('.main')
  for (const s of ['read the acme-docs folder.', 'gl.company.com', 'logged in as me', '/Users/me/code/web', 'Local folder with multiple repos', '/Users/me/work', 'Docs folders', '/Users/me/handbook', 'Other settings', '8gmemory', 'Auto-approve read-only*']) has(m, s)
  expect(!m.includes('auto-approve'), 'rules under other settings too')
  expect(![...p.d.querySelectorAll('.main button')].some(b => /List repos|Refresh|Reload/.test(b.textContent)), 'a load button')
  has(p.text('.main'), 'github.com/acme/billing')
  has(m, 'max depth 3')
  const s = [...p.d.querySelectorAll('.main section')].pop()
  expect(!s.querySelector('button') && !/add to|read-only|✓/.test(s.textContent), 'adding to a feature from the context page')
  await p.click('Edit')
  for (const s of ['Auto-approve', 'Memory', 'CPUs', 'Notify', 'SSH', 'Policy']) expect(!p.text('.form').includes(s), s + ' in the context form')
  await p.click('Save')
  has(p.text('.crumbs'), 'Contexts/org')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && JSON.stringify(c.params.context.servers) === '[{"host":"gl.company.com","type":"gitlab","group":""}]' && c.params.context.auto_approve[0].mode === 'read' && c.params.context.local_depth === 3, 'SaveContext ' + JSON.stringify(c))
})

await check('new context page: lists of items', { kind: 'ctx-new' }, async p => {
  const labels = [...p.d.querySelectorAll('.form .label')].map(l => l.textContent).join()
  expect(labels === 'Name,Prompt,Servers,Local repos,Local folder with multiple repos,Docs folders', 'fields: ' + labels)
  const prompt = p.d.querySelector('.form textarea')
  Object.getOwnPropertyDescriptor(p.w.HTMLTextAreaElement.prototype, 'value').set.call(prompt, 'Use tabs.\nBe brief.')
  prompt.dispatchEvent(new p.w.Event('input', { bubbles: true }))
  await p.type(p.d.querySelector('.form input'), 'team')
  const box = label => p.d.querySelector(`input[aria-label="Add to ${label}"]`)
  await p.click('Choose folders for Docs folders')
  await p.click('Choose folders for Docs folders') // the same ones again
  await p.click('Remove /Users/me/My Code/tool')
  await p.type(box('Docs folders'), '~/more docs')
  box('Docs folders').dispatchEvent(new p.w.KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
  await sleep(50)
  await p.type(box('Local folder with multiple repos'), '~/code') // typed, not added: saved all the same
  const depth = p.d.querySelector('.depth select')
  expect(depth.value === '4' && depth.closest('.list-box'), 'depth ' + depth.value)
  Object.getOwnPropertyDescriptor(p.w.HTMLSelectElement.prototype, 'value').set.call(depth, '2')
  depth.dispatchEvent(new p.w.Event('change', { bubbles: true }))
  await p.click('Create')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && c.params.create && c.params.context.local_depth === 2 && c.params.context.name === 'team' && c.params.context.prompt === 'Use tabs.\nBe brief.' && c.params.context.docs.join() === '/Users/me/My Code/site,~/more docs' &&
    c.params.context.local_roots.join() === '~/code', 'SaveContext ' + JSON.stringify(c))
  has(p.text('.crumbs'), 'Contexts/team')
})

const tick = async (p, label) => {
  const box = p.d.querySelector(`input[aria-label="${label}"]`)
  if (!box) throw new Error(`no checkbox "${label}" in ${p.text('.repo-table')}`)
  box.dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await sleep(50)
}
const ticked = p => [...p.d.querySelectorAll('.repo-table input')].filter(b => b.checked).map(b => b.getAttribute('aria-label')).join()


await check('new context: add a server and log in', { kind: 'ctx-new' }, async p => {
  p.w.mockLoginMs = 400
  await p.type(p.d.querySelector('.form input'), 'corp')
  await p.click('+ Add server')
  await p.type(p.d.querySelector('input[aria-label=Server]'), 'https://github.corp.com/team')
  await until('type asked for', () => p.text('.login-line').includes('choose GitLab or GitHub'))
  const type = p.d.querySelector('select[aria-label=Type]')
  Object.getOwnPropertyDescriptor(p.w.HTMLSelectElement.prototype, 'value').set.call(type, 'github')
  type.dispatchEvent(new p.w.Event('change', { bubbles: true }))
  await until('login state', () => p.text('.login-line').includes('not logged in'))
  await p.click('Log in')
  expect(p.d.querySelector('.login-term .terminal'), 'no terminal')
  await until('logged in', () => p.text('.login-line').includes('logged in as me'))
  await until('terminal gone', () => !p.d.querySelector('.login-term'))
  await p.click('+ Add server') // left empty: not saved
  await p.click('Create')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && JSON.stringify(c.params.context.servers) === '[{"host":"https://github.corp.com/team","type":"github","group":""}]', 'SaveContext ' + JSON.stringify(c))
})

await check('known server fills in its type; a row can be removed', { kind: 'ctx-new' }, async p => {
  await p.click('+ Add server')
  await p.type(p.d.querySelector('input[aria-label=Server]'), 'gl.company.com')
  await until('type found', () => p.d.querySelector('select[aria-label=Type]').value === 'gitlab')
  await until('logged in', () => p.text('.login-line').includes('logged in as me'))
  await p.click('Remove server gl.company.com')
  expect(!p.d.querySelector('.server'), 'row still there')
})

await check('new feature: a server without login can be fixed in place', { kind: 'ws', name: 'shop' }, async p => {
  p.w.mockLoginMs = 200
  delete p.w.mockLogin['gl.company.com']
  await p.click('New feature')
  await until('problem shown', () => p.text('.server.failed').includes('not logged in'))
  has(p.text('.repo-table'), '/Users/me/code/web')
  const before = p.calls.filter(c => c.method === 'ContextRepos').length
  await p.click('Log in')
  await until('problem gone', () => !p.d.querySelector('.server.failed'))
  expect(p.calls.filter(c => c.method === 'ContextRepos').length > before, 'list not loaded again')
})

await check('repo search: the first repos at once, the rest by typing', { kind: 'ws', name: 'shop' }, async p => {
  await p.click('New feature')
  await until('first repos', () => p.text('.repo-table').includes('github.com/acme/api'))
  has(p.text('.form'), 'There are more repos; type to search all of them')
  await tick(p, 'Write github.com/acme/api')
  const search = p.d.querySelector('input[aria-label="Search repos"]')
  const before = p.calls.filter(c => c.method === 'ContextRepos').length
  await p.type(search, 'dep')
  await p.type(search, 'deploy')
  await until('found', () => p.text('.repo-table').includes('platform/tools/deploy'))
  const asked = p.calls.filter(c => c.method === 'ContextRepos').slice(before)
  expect(asked.length === 1 && asked[0].params.query === 'deploy', 'searches ' + JSON.stringify(asked))
  await tick(p, 'Read gl.company.com/platform/tools/deploy')
  expect(ticked(p) === 'Write github.com/acme/api,Read gl.company.com/platform/tools/deploy', 'ticked repo lost: ' + ticked(p))
  expect(!p.text('.repo-table').includes('billing'), 'not narrowed down')
})

await check('server group: picked from the groups on the server', { kind: 'ctx-edit', name: 'org' }, async p => {
  await until('login', () => p.text('.form').includes('logged in as me'))
  const box = p.d.querySelector('input[aria-label="Group"]')
  const list = () => [...p.d.querySelectorAll('.group-list [role=option]')].map(o => o.textContent).join()
  expect(!p.calls.some(c => c.method === 'ServerGroups'), 'groups loaded before they are needed')
  box.focus()
  await until('groups', () => list() === 'mobile,platform,platform/tools,team,me')
  has(p.text('.group-list'), 'type to search all of them')
  await p.type(box, 'back')
  await until('found', () => list() === 'team/deep/backend')
  p.d.querySelector('.group-list [role=option]').click()
  await sleep(50)
  expect(box.value === 'team/deep/backend' && !p.d.querySelector('.group-list'), 'picked ' + box.value)
  await p.click('Save')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && c.params.context.servers[0].group === 'team/deep/backend', 'SaveContext ' + JSON.stringify(c))
})

await check('repo list: only local, only remote, or one server', { kind: 'ctx', name: 'org' }, async p => {
  const from = p.d.querySelector('select[aria-label="Show repos from"]')
  expect([...from.options].map(o => o.textContent).join() === 'All repos,Local,Remote,gl.company.com', 'choices ' + from.textContent)
  const rows = () => [...p.d.querySelectorAll('.main table:not(.rules) tr td:first-child')].map(t => t.textContent).join()
  const choose = async v => {
    Object.getOwnPropertyDescriptor(p.w.HTMLSelectElement.prototype, 'value').set.call(from, v)
    from.dispatchEvent(new p.w.Event('change', { bubbles: true }))
    await sleep(600)
    const c = p.calls.filter(c => c.method === 'ContextRepos').pop()
    expect(c.params.from === v, 'asked ' + JSON.stringify(c))
  }
  await until('all', () => rows() === '/Users/me/code/web,github.com/acme/api,github.com/acme/billing')
  await choose('local')
  expect(rows() === '/Users/me/code/web', 'local: ' + rows())
  await choose('remote')
  expect(rows() === 'github.com/acme/api,github.com/acme/billing', 'remote: ' + rows())
  await choose('gl.company.com')
  expect(rows() === '', 'server: ' + rows())
  has(p.text('.main'), 'No repos match.')
})

await check('servers: include archived repos of all', { kind: 'ctx-edit', name: 'org' }, async p => {
  await p.click('+ Add server') // still one box for all servers
  const boxes = [...p.d.querySelectorAll('.form label')].filter(l => l.textContent === 'Include archived repos')
  expect(boxes.length === 1, boxes.length + ' boxes')
  const box = boxes[0].querySelector('input')
  expect(!box.checked, 'on at first')
  box.click()
  await sleep(50)
  await p.click('Save')
  const c = p.calls.find(c => c.method === 'SaveContext')
  expect(c && c.params.context.archived === true, 'SaveContext ' + JSON.stringify(c))
  await until('listed', () => p.text('.main').includes('gl.company.com/platform/legacy-billing (archived)'))
  has(p.text('.main'), 'with archived repos')
})

for (const [page, labels] of [
  [{ kind: 'workspaces' }, ['New workspace']], [{ kind: 'contexts' }, ['New context']], [{ kind: 'managers' }, ['New agent']],
  [{ kind: 'ws', name: 'shop' }, ['New feature']], [{ kind: 'feature', name: 'feature/login' }, ['New session', 'Add repos,Refresh,Diff,Fetch,Push']],
]) await check('create buttons are below their table: ' + labels.join(', '), page, async p => {
  const got = [...p.d.querySelectorAll('.main table:not(.rules) + .create')].map(e => [...e.querySelectorAll('button')].map(b => b.textContent.trim()).join())
  expect(got.join() === labels.join(), 'below a table: ' + got)
  expect(![...p.d.querySelectorAll('.pane-head button')].some(b => /^(New|Add)/.test(b.textContent)), 'also at the top')
})

await check('workspace: request rules', { kind: 'ws', name: 'shop' }, async p => {
  has(p.text('.rules'), 'Auto-approveteam/lib-*Auto-approve read-onlyNoneAuto-deny*-secrets')
  await p.click('Edit rules')
  for (const s of ['Examples', 'every repo', 'team/lib-*', '**/devops/**', '~/work/**']) has(p.text('.form section'), s)
  expect([...p.d.querySelectorAll('.form .label')].map(l => l.textContent).join() === 'Auto-approve,Auto-approve read-only,Auto-deny', 'lists ' + p.text('.form'))
  await p.type(p.d.querySelector('input[aria-label="Add to Auto-approve read-only"]'), 'team/**')
  p.d.querySelector('[title="Remove team/lib-*"]').click()
  await sleep(50)
  await p.click('Save')
  const c = p.calls.find(c => c.method === 'SetRules')
  expect(c && JSON.stringify(c.params) === '{"ws":"shop","rules":{"write":[],"read":["team/**"],"deny":["*-secrets"]}}', 'SetRules ' + JSON.stringify(c))
  await until('shown', () => p.text('.rules')?.includes('Auto-approve read-onlyteam/**'))
})

await check('management: create an agent, leave its page, stop and delete it', { kind: 'manager-new' }, async p => {
  const count = m => p.calls.filter(c => c.method === m).length
  has(p.text('.form'), 'on your computer as you, without a sandbox')
  const agent = p.d.querySelector('select[aria-label="Agent"]')
  expect([...agent.options].map(o => o.value).join() === 'claude,codex', 'agents ' + agent.textContent)
  expect(p.d.querySelectorAll('.form input').length === 1 && p.d.querySelector('.form input').value === 'main-2', 'fields ' + p.text('.form'))
  p.w.mockWarning = 'The agent uses the jm command of another version'
  await p.click('Start')
  const c = p.calls.find(c => c.method === 'CreateManager')
  expect(c && JSON.stringify(c.params) === '{"name":"main-2","agent":"claude"}', 'CreateManager ' + JSON.stringify(c))
  await until('started', () => count('OpenManager') === 1)
  expect(p.calls.find(c => c.method === 'OpenManager').params[1] === 'main-2', 'opened another')
  await until('warning', () => p.text('.notice.alert').includes('another version'))
  // Leaving the page keeps it running.
  await p.click('Management')
  await until('left', () => p.text('.main tbody').includes('main-2'))
  expect(count('CloseTerminal') === 1 && count('StopManager') === 0, 'stopped by leaving')
  await until('running', () => [...p.d.querySelectorAll('.main tbody tr')].pop().textContent.includes('running'))
  ;[...p.d.querySelectorAll('.main tbody tr')].pop().dispatchEvent(new p.w.MouseEvent('click', { bubbles: true }))
  await until('shown again', () => count('OpenManager') === 2)
  await p.click('Stop')
  await until('stopped', () => p.text('.main').includes('This agent is stopped'))
  await p.click('Delete')
  await p.answer('Delete')
  await until('deleted', () => p.text('.crumbs') === 'Management' && !p.text('.main tbody').includes('main-2'))
})

await check('management: a stopped agent starts only by a click', { kind: 'manager', name: 'ops' }, async p => {
  has(p.text('.main'), 'This agent is stopped')
  expect(!p.calls.some(c => c.method === 'OpenManager'), 'started by opening the app')
  await p.click('Start')
  await until('started', () => p.calls.some(c => c.method === 'OpenManager'))
})

await check('context: request rules', { kind: 'ctx', name: 'org' }, async p => {
  has(p.text('.rules'), 'Auto-approveNoneAuto-approve read-only*Auto-denyNone')
  await p.click('Edit rules')
  has(p.text('.pane-head'), 'every workspace this context is linked to')
  await p.type(p.d.querySelector('input[aria-label="Add to Auto-deny"]'), '*-secrets')
  await p.click('Save')
  const c = p.calls.find(c => c.method === 'SetContextRules')
  expect(c && JSON.stringify(c.params) === '{"context":"org","rules":{"write":[],"read":["*"],"deny":["*-secrets"]}}', 'SetContextRules ' + JSON.stringify(c))
  await until('shown', () => p.text('.rules')?.includes('Auto-deny*-secrets'))
})

await check('messages: a queue at the bottom that disappears', { kind: 'settings' }, async p => {
  const shown = () => p.d.querySelectorAll('.notice').length
  for (let i = 0; i < 6; i++) {
    await p.type(p.d.querySelector('input[aria-label="Agent name"]'), 'Claude ' + i)
    await p.click('Save agents')
  }
  expect(p.d.querySelector('.main').lastElementChild.className === 'notices', 'not at the end of the page')
  expect(shown() === 4, 'at once: ' + shown())
  p.d.querySelector('.notice .x').click()
  await sleep(50)
  expect(shown() === 4, 'the next one did not move up: ' + shown())
  for (let i = 0; i < 130 && shown(); i++) await sleep(100)
  expect(!shown(), 'still there: ' + shown())
})

await check('messages: a warning of jm is shown once', { kind: 'workspaces' }, async p => {
  const count = () => [...p.d.querySelectorAll('.notice')].filter(n => n.textContent.includes('remove sandbox: busy')).length
  await until('shown', () => count() === 1)
  const loads = () => p.calls.filter(c => c.method === 'Snapshot').length
  const n = loads()
  for (let i = 0; i < 80 && loads() === n; i++) await sleep(50)
  await sleep(50)
  expect(loads() > n && count() === 1, `after ${loads() - n} more loads: ${count()}`)
}, { warnings: [{ id: 1, text: 'remove sandbox: busy' }] })

await check('settings: agents', { kind: 'settings' }, async p => {
  const names = () => [...p.d.querySelectorAll('.agent-name')].map(i => i.value).join()
  const save = () => [...p.d.querySelectorAll('button')].find(b => b.textContent === 'Save agents')
  expect(names() === 'Claude,Codex' && save().disabled, 'at first ' + names())
  await p.type(p.d.querySelector('input[aria-label="Command of Claude"]'), 'claude --permission-mode plan')
  p.d.querySelector('[title="Remove agent Codex"]').click()
  await p.click('+ Add agent')
  await p.type([...p.d.querySelectorAll('.agent-name')].pop(), 'Opus')
  await p.type(p.d.querySelector('input[aria-label="Command of Opus"]'), 'claude --model opus')
  await p.click('Save agents')
  const c = p.calls.find(c => c.method === 'SaveAgents')
  expect(c && JSON.stringify(c.params.agents) === '[{"name":"Claude","command":"claude --permission-mode plan"},{"name":"Opus","command":"claude --model opus"}]', 'SaveAgents ' + JSON.stringify(c))
  expect(names() === 'Claude,Opus', 'after saving ' + names())
})

await check('new workspace page: name, then context, nothing else', { kind: 'workspaces' }, async p => {
  await p.click('New workspace')
  expect([...p.d.querySelectorAll('.form .label')].map(l => l.textContent).join() === 'Name,Contexts', 'fields: ' + p.text('.form'))
  await p.type(p.d.querySelector('.form input'), 'pay')
  await p.click('Create')
  const c = p.calls.find(c => c.method === 'CreateWorkspace')
  expect(c && JSON.stringify(c.params) === '{"name":"pay","contexts":["org"]}', 'CreateWorkspace ' + JSON.stringify(c))
  expect(!p.calls.some(c => c.method === 'CreateFeature' || c.method === 'Run'), 'a feature was started')
  has(p.text('.crumbs'), 'Workspaces/pay')
})


await check('new feature page: repo table with write and read', { kind: 'ws', name: 'shop' }, async p => {
  await p.click('New feature')
  for (const s of ['New feature in shop', 'WRITE', 'READ', 'github.com/acme/api', '/Users/me/code/web', 'Public API']) has(p.text('.main'), s)
  for (const s of ['Memory', 'CPUs']) expect(!p.text('.form').includes(s), s + ' in the form')
  await p.type(p.d.querySelector('.form input'), 'feature/new')
  expect(ticked(p) === '', 'ticked at first: ' + ticked(p))
  await tick(p, 'Write github.com/acme/api')
  await tick(p, 'Write /Users/me/code/web')
  await tick(p, 'Read /Users/me/code/web') // moves it from write to read
  await tick(p, 'Write github.com/acme/billing')
  await tick(p, 'Write github.com/acme/billing') // and off again
  expect(!p.d.querySelector('.repo-path') && !p.text('.form').includes('Choose folders'), 'other repos can be added')
  expect(ticked(p) === 'Read /Users/me/code/web,Write github.com/acme/api', 'ticked: ' + ticked(p))
  await p.click('Create')
  await sleep(200)
  const cf = p.calls.find(c => c.method === 'CreateFeature')
  const run = p.calls.find(c => c.method === 'Run')
  expect(cf && cf.params.ws === 'shop' && cf.params.name === 'feature/new' && cf.params.repos.join() === 'github.com/acme/api' &&
    cf.params.read_repos.join() === '/Users/me/code/web', 'CreateFeature ' + JSON.stringify(cf))
  expect(run && run.params.feature === 'feature/new' && run.params.session === 'main' && run.params.argv.join(' ') === 'claude --dangerously-skip-permissions' && cf.params.agent === 'claude', 'Run ' + JSON.stringify(run))
  has(p.text('.crumbs'), 'shop/feature/new')
})

await check('add repos to a feature', { kind: 'feature', name: 'feature/login' }, async p => {
  await p.click('Add repos')
  expect(!p.text('.repo-table').includes('github.com/acme/api'), 'lists a repo the feature has')
  await tick(p, 'Read github.com/acme/billing')
  expect(!p.d.querySelector('.repo-path') && !p.text('.form').includes('Choose folders'), 'other repos can be added')
  await p.click('Add')
  await sleep(100)
  const adds = p.calls.filter(c => c.method === 'AddRepo').map(c => `${c.params.feature} ${c.params.ref} ${c.params.read_only}`)
  expect(adds.join() === 'feature/login github.com/acme/billing true', 'AddRepo ' + adds)
})

await check('workspace page: features and contexts, no repos', { kind: 'ws', name: 'shop' }, async p => {
  const m = p.text('.main')
  for (const s of ['2 features', 'feature/login', 'fix/billing', 'org']) has(m, s)
  expect([...p.d.querySelectorAll('.main h3')].map(h => h.textContent).join() === 'Features,Contexts,Request rules', 'sections')
  expect([...p.d.querySelectorAll('.pane-head button')].find(b => b.textContent === 'Delete' && b.title === 'Delete its features first').disabled, 'Delete enabled with features')
  expect(p.d.querySelectorAll('.pane-head .sub').length === 1, 'more than one status line')
})

await check('edit a workspace: remove and add a context', { kind: 'ws', name: 'shop' }, async p => {
  const box = () => p.d.querySelector('.form input[type=checkbox]')
  const contexts = () => [...p.d.querySelectorAll('section')].find(s => s.textContent.startsWith('Contexts')).textContent
  const edit = async () => { await p.click('Edit'); expect(!p.d.querySelector('.form input:not([type=checkbox])'), 'more than contexts can be edited') }
  await edit()
  expect(box().checked, 'org is not ticked')
  box().click()
  await sleep(50)
  await p.click('Save')
  await until('removed', () => p.text('.crumbs') === 'Workspaces/shop' && contexts().includes('None'))
  await edit()
  box().click()
  await sleep(50)
  await p.click('Save')
  await until('added', () => p.text('.crumbs') === 'Workspaces/shop' && contexts().includes('org'))
  const calls = p.calls.filter(c => /^(Link|Unlink)$/.test(c.method)).map(c => `${c.method} ${c.params.ws} ${c.params.context}`)
  expect(calls.join() === 'Unlink shop org,Link shop org', 'calls ' + calls)
})

await check('delete an empty workspace', { kind: 'ws', name: 'empty' }, async p => {
  await p.click('Delete')
  await p.answer('Delete')
  expect(p.calls.some(c => c.method === 'DeleteWorkspace' && c.params.name === 'empty'), 'no DeleteWorkspace call')
  expect(p.text('.crumbs') === 'Workspaces', 'still on ' + p.text('.crumbs'))
})

await check('settings: light, dark or system colors', { kind: 'settings' }, async p => {
  const shown = () => p.d.documentElement.dataset.theme
  const radio = v => p.d.querySelector(`input[name=theme][value=${v}]`)
  const saved = () => p.w.localStorage.getItem('jm.theme')
  expect(radio('system').checked && shown() === 'dark', 'at first: ' + shown())
  p.systemLight(true)
  expect(shown() === 'light', 'does not follow the system')
  radio('dark').click()
  await sleep(50)
  expect(radio('dark').checked && shown() === 'dark' && saved() === 'dark', 'dark: ' + shown() + ' ' + saved())
  radio('light').click()
  await sleep(50)
  p.systemLight(false)
  expect(radio('light').checked && shown() === 'light' && saved() === 'light', 'light: ' + shown() + ' ' + saved())
  radio('system').click()
  await sleep(50)
  expect(shown() === 'dark' && saved() === 'system', 'system: ' + shown() + ' ' + saved())
})

await check('feature: fetch', { kind: 'feature', name: 'feature/login' }, async p => {
  await p.click('Fetch')
  const c = p.calls.find(c => c.method === 'Fetch')
  expect(c && c.params.feature === 'feature/login' && c.params.repos.length === 0, 'Fetch ' + JSON.stringify(c))
  has(p.text('.notices'), 'fetched github.com/acme/api')
})

await check('feature: opened merge requests are listed', { kind: 'feature', name: 'feature/login' }, async p => {
  const rows = [...p.d.querySelectorAll('table.requests tbody tr')]
  expect(rows.length === 1 && rows[0].textContent.includes('github.com/acme/api'), 'rows ' + rows.map(r => r.textContent))
  expect(rows[0].querySelector('a').href === 'https://github.com/acme/api/pull/42', 'link ' + rows[0].innerHTML)
}, { workspaces: [{
  name: 'shop', contexts: [], rules: { write: [], read: [], deny: [] }, created: new Date().toISOString(),
  features: [{
    name: 'feature/login', workspace: 'shop', folder: '/f', sandbox: 'jm-f', state: 'stopped', agent: 'claude', ports: [], pending: 0, sessions: [], created: new Date().toISOString(),
    repos: [{ name: 'api', mode: 'write', source: 'github.com/acme/api', pr: 'https://github.com/acme/api/pull/42' }, { name: 'web', mode: 'write', source: '/Users/me/code/web' }],
  }],
}] })

await check('feature: start and stop the sandbox', { kind: 'feature', name: 'fix/billing' }, async p => {
  await sleep(4500) // longer than other messages stay
  const alerts = [...p.d.querySelectorAll('.notice.alert')].map(n => n.firstChild.textContent)
  expect(alerts.join() === 'The sandbox is stopped. Start it to see the git status.', 'alerts: ' + alerts)
  await p.click('Start sandbox')
  expect(p.calls.some(c => c.method === 'StartSandbox' && c.params.feature === 'fix/billing'), 'no StartSandbox')
  await until('git status read', () => p.calls.some(c => c.method === 'RepoStatus'))
  expect(!p.text('.main').includes('The sandbox is stopped'), 'still shown as stopped')
  await p.click('Stop sandbox')
  expect(p.calls.some(c => c.method === 'StopSandbox' && c.params.feature === 'fix/billing'), 'no StopSandbox')
  await until('alert back', () => p.d.querySelector('.notice.alert'))
  p.d.querySelector('.notice.alert .x').click()
  await sleep(50)
  expect(!p.d.querySelector('.notice.alert'), 'not dismissed')
})

await check('feature: stopping the sandbox asks while sessions run', { kind: 'feature', name: 'feature/login' }, async p => {
  await p.click('Stop sandbox')
  has(p.text('.modal'), 'session main ends')
  expect(!p.calls.some(c => c.method === 'StopSandbox'), 'stopped without asking')
  await p.answer('Stop')
  await until('stopped', () => p.text('.pane-head').includes('Start sandbox'))
})

for (const [name, ft, enabled] of [
  ['no repos', { repos: [] }, 'Add repos'],
  ['only read-only repos', { repos: [{ name: 'lib-auth', mode: 'read', source: 'github.com/acme/lib-auth' }] }, 'Add repos'],
  ['no commits', { repos: [{ name: 'docs', mode: 'write', source: 'github.com/acme/docs' }] }, 'Add repos,Refresh,Diff,Fetch'],
  ['stopped', { state: 'stopped' }, 'Add repos,Fetch,Push'],
  ['sandbox gone', { state: 'missing' }, 'Add repos,Push'],
  ['commits', {}, 'Add repos,Refresh,Diff,Fetch,Push'],
]) await check('feature: repo buttons that apply: ' + name, { kind: 'feature', name: 'feature/login' }, async p => {
  const buttons = [...p.d.querySelectorAll('.create.actions button')]
  const got = buttons.filter(b => !b.disabled).map(b => b.textContent.trim()).join()
  expect(got === enabled, 'enabled: ' + got)
  expect(buttons.every(b => !b.disabled || b.title), 'disabled without a reason')
  expect(buttons.filter(b => b.classList.contains('primary')).length === 1, 'more than one highlighted')
}, { workspaces: [{
  name: 'shop', contexts: [], rules: { write: [], read: [], deny: [] }, created: new Date().toISOString(),
  features: [{
    name: 'feature/login', workspace: 'shop', folder: '/f', sandbox: 'jm-f', state: 'running', agent: 'claude', ports: [], pending: 0, sessions: [],
    created: new Date().toISOString(), repos: [{ name: 'api', mode: 'write', source: 'github.com/acme/api' }], ...ft,
  }],
}] })

await check('selection saved by a version with hosts', { kind: 'host', host: 'local' }, async p => {
  has(p.text('.main h2'), 'Workspaces')
})

await Promise.all(running)
console.log(failed ? `${failed} failed` : 'all passed')
process.exit(failed ? 1 : 0)
