import { createContext, ReactNode, useCallback, useContext, useEffect, useRef, useState } from 'react'
import { errText } from './api'

// ---- notices

interface Notice { id: number; text: string; error: boolean; alert?: boolean }
interface Notices {
  notify: (text: string, error?: boolean) => void
  // alert shows a yellow notice that stays; it returns what removes it.
  alert: (text: string) => () => void
  // run does fn, shows its error, and calls after() (a refresh) either way.
  run: (fn: () => Promise<unknown>, ok?: string) => Promise<boolean>
  list: Notice[]
  dismiss: (id: number) => void
}
const NoticeCtx = createContext<Notices>({ notify: () => {}, alert: () => () => {}, run: async () => false, list: [], dismiss: () => {} })
export const useNotices = () => useContext(NoticeCtx)

export function NoticeProvider({ children, after }: { children: ReactNode; after: () => void }) {
  const [list, setList] = useState<Notice[]>([])
  const next = useRef(1)
  const dismiss = useCallback((id: number) => setList(l => l.filter(n => n.id !== id)), [])
  const notify = useCallback((text: string, error = false) => {
    const id = next.current++
    setList(l => [...l, { id, text, error }])
  }, [])
  const alert = useCallback((text: string) => {
    const id = next.current++
    setList(l => [...l, { id, text, error: false, alert: true }])
    return () => dismiss(id)
  }, [dismiss])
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
    <NoticeCtx.Provider value={{ notify, alert, run, list, dismiss }}>
      {children}
      <ConfirmDialog />
    </NoticeCtx.Provider>
  )
}

// useAlert shows text while the page is open and text is not empty, unless
// the user dismisses it.
export function useAlert(text: string) {
  const { alert } = useNotices()
  useEffect(() => text ? alert(text) : undefined, [text, alert])
}

const MAX_NOTICES = 4 // at once; more wait until one is gone
const FADE = 200 // ms, as in style.css

// NoticeList shows results and errors for a moment, above the bottom of the page.
export function NoticeList() {
  const { list, dismiss } = useNotices()
  return (
    <div className="notices" role="status">
      {list.slice(0, MAX_NOTICES).map(n => <NoticeLine key={n.id} notice={n} gone={() => dismiss(n.id)} />)}
    </div>
  )
}

// NoticeLine disappears by itself, but not while the mouse is on it. An alert stays.
function NoticeLine({ notice: n, gone }: { notice: Notice; gone: () => void }) {
  const [held, setHeld] = useState(false)
  const [leaving, setLeaving] = useState(false)
  useEffect(() => {
    if (n.alert) return
    if (held) { setLeaving(false); return }
    const shown = n.error ? 12000 : 4000
    const fade = setTimeout(() => setLeaving(true), shown)
    const end = setTimeout(gone, shown + FADE)
    return () => { clearTimeout(fade); clearTimeout(end) }
  }, [held])
  return (
    <div className={'notice' + (n.error ? ' error' : n.alert ? ' alert' : '') + (leaving ? ' leaving' : '')} onMouseEnter={() => setHeld(true)} onMouseLeave={() => setHeld(false)}>
      <span>{n.text}</span><button className="x" title="Dismiss" onClick={gone}>×</button>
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

// Twisty folds and unfolds what is below an entry; without anything
// there it only keeps the space.
export function Twisty(props: { open: boolean; label: string; toggle: () => void }) {
  return (
    <button className="twisty" title={`${props.open ? 'Fold' : 'Unfold'} ${props.label}`} aria-expanded={props.open} onClick={props.toggle}>
      <svg viewBox="0 0 16 16" aria-hidden="true"><path d={props.open ? 'M3.5 6 8 10.5 12.5 6' : 'M6 3.5 10.5 8 6 12.5'} /></svg>
    </button>
  )
}
export const NoTwisty = () => <span className="twisty" />
