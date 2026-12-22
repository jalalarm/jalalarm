import { createContext, ReactNode, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { errText } from './api'

// ---- notices

interface Notice { id: number; text: string; error: boolean }
interface Notices {
  notify: (text: string, error?: boolean) => void
  // run does fn, shows its error, and calls after() (a refresh) either way.
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<boolean>
  list: Notice[]
  dismiss: (id: number) => void
}
const NoticeCtx = createContext<Notices>({ notify: () => {}, run: async () => false, list: [], dismiss: () => {} })
export const useNotices = () => useContext(NoticeCtx)

export function NoticeProvider({ children, after }: { children: ReactNode; after: () => void }) {
  const [list, setList] = useState<Notice[]>([])
  const next = useRef(1)
  const dismiss = useCallback((id: number) => setList(l => l.filter(n => n.id !== id)), [])
  const notify = useCallback((text: string, error = false) => {
    const id = next.current++
    setList(l => [...l, { id, text, error }])
    setTimeout(() => dismiss(id), error ? 12000 : 4000)
  }, [])
  const run = useCallback(async (fn: () => Promise<unknown>, ok?: string) => {
    try {
      await fn()
      if (ok) notify(ok)
      return true
    } catch (e) {
      notify(errText(e), true)
      return false
    } finally {
      after()
    }
  }, [notify, after])
  return (
    <NoticeCtx.Provider value={{ notify, run, list, dismiss }}>
      {children}
      <ConfirmDialog />
    </NoticeCtx.Provider>
  )
}

// NoticeList shows results and errors as lines at the top of the page.
export function NoticeList() {
  const { list, dismiss } = useNotices()
  if (!list.length) return null
  return (
    <div className="notices" role="status">
      {list.map(n => (
        <div key={n.id} className={'notice' + (n.error ? ' error' : '')}>
          <span>{n.text}</span><button className="x" title="Dismiss" onClick={() => dismiss(n.id)}>×</button>
        </div>
      ))}
    </div>
  )
}

// ---- buttons

// CreateBtn goes right below the list that the new item will be in.
export function CreateBtn(props: { onClick: () => void; children: ReactNode }) {
  return <div className="create"><Btn kind="primary" onClick={props.onClick}>{props.children}</Btn></div>
}

export function Btn(props: {
  onClick: () => unknown | Promise<unknown>
  children: ReactNode
  kind?: 'primary' | 'danger' | 'plain'
  disabled?: boolean
  title?: string
  small?: boolean
}) {
  const [busy, setBusy] = useState(false)
  const mounted = useRef(true)
  // Set on mount too: in development React mounts everything twice.
  useEffect(() => { mounted.current = true; return () => { mounted.current = false } }, [])
  return (
    <button
      className={`btn ${props.kind ?? 'plain'}${props.small ? ' small' : ''}`}
      disabled={props.disabled || busy}
      title={props.title}
      onClick={async () => {
        setBusy(true)
        try { await props.onClick() } finally { if (mounted.current) setBusy(false) }
      }}>
      {busy ? <span className="spin" /> : null}{props.children}
    </button>
  )
}

// ---- pages with a form

export function FormPage(props: { title: string; intro?: ReactNode; children: ReactNode }) {
  return (
    <div className="pane scroll">
      <div className="pane-head"><div><h2>{props.title}</h2>{props.intro ? <div className="sub">{props.intro}</div> : null}</div></div>
      <div className="form">{props.children}</div>
    </div>
  )
}

// ---- yes/no questions, the only popup

function Modal(props: { title: string; onClose: () => void; children: ReactNode }) {
  useEffect(() => {
    const k = (e: KeyboardEvent) => { if (e.key === 'Escape') props.onClose() }
    window.addEventListener('keydown', k)
    return () => window.removeEventListener('keydown', k)
  }, [props.onClose])
  return (
    <div className="overlay" onMouseDown={e => { if (e.target === e.currentTarget) props.onClose() }}>
      <div className="modal">
        <div className="modal-head">
          <span>{props.title}</span>
          <button className="x" onClick={props.onClose}>×</button>
        </div>
        <div className="modal-body">{props.children}</div>
      </div>
    </div>
  )
}

export function Field(props: { label: string; hint?: string; children: ReactNode }) {
  return (
    <label className="field">
      <span className="label">{props.label}</span>
      {props.hint ? <span className="hint">{props.hint}</span> : null}
      {props.children}
    </label>
  )
}

interface Question { text: string; action: string; answer: (yes: boolean) => void }
let ask: ((q: Question) => void) | null = null

// confirmAction asks before something that cannot be undone; action names the
// button that does it. Not window.confirm: the macOS web view has none and
// answers no without showing anything.
export function confirmAction(text: string, action: string): Promise<boolean> {
  return new Promise(answer => { ask ? ask({ text, action, answer }) : answer(false) })
}

// ConfirmDialog shows confirmAction's question; NoticeProvider renders one.
function ConfirmDialog() {
  const [q, setQ] = useState<Question | null>(null)
  const current = useRef<Question | null>(null)
  const done = useCallback((yes: boolean) => {
    current.current?.answer(yes)
    current.current = null
    setQ(null)
  }, [])
  const cancel = useCallback(() => done(false), [done])
  useEffect(() => {
    ask = next => { current.current?.answer(false); current.current = next; setQ(next) }
    return () => { ask = null; current.current?.answer(false); current.current = null }
  }, [])
  if (!q) return null
  return (
    <Modal title={q.action} onClose={cancel}>
      <p>{q.text}</p>
      <div className="modal-actions">
        <button className="btn plain" autoFocus onClick={cancel}>Cancel</button>
        <button className="btn danger" onClick={() => done(true)}>{q.action}</button>
      </div>
    </Modal>
  )
}

export function Dot({ state }: { state: 'run' | 'part' | 'off' | 'warn' }) {
  return <span className={'dot ' + state} />
}

export function Empty({ children }: { children: ReactNode }) {
  return <div className="empty">{children}</div>
}
