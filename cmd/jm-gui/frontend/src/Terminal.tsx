import { useEffect, useRef } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { CloseTerminal, ResizeTerminal, WriteTerminal } from '../wailsjs/go/main/App'
import { ClipboardSetText, EventsOn } from '../wailsjs/runtime/runtime'
import { errText } from './api'
import { onTheme, terminalColors } from './theme'

let counter = 0

const isMac = navigator.platform.startsWith('Mac')

// Programs like Claude take the mouse for themselves; with this key held,
// dragging selects text anyway.
export const COPY_HINT = isMac
  ? 'To copy: hold Option and drag, then ⌘C'
  : 'To copy: hold Shift and drag, then Ctrl+Shift+C'

const isCopyKey = (e: KeyboardEvent) => e.type === 'keydown' && e.key.toLowerCase() === 'c' && !e.altKey &&
  (isMac ? e.metaKey && !e.ctrlKey : e.ctrlKey && e.shiftKey)

function decode(b64: string): Uint8Array {
  const s = atob(b64)
  const out = new Uint8Array(s.length)
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i)
  return out
}

// Terminal shows with xterm.js what start opens under the given terminal id.
// It starts once: give it another key to start again. Closing the view ends
// the command; for a session that is only its attachment, and an agent under
// Management goes on.
export function Terminal(props: {
  start: (id: string, cols: number, rows: number) => Promise<void>
  onExit: (code: number) => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const onExit = useRef(props.onExit)
  onExit.current = props.onExit
  const start = useRef(props.start)

  useEffect(() => {
    const el = box.current!
    const term = new XTerm({
      fontFamily: 'Menlo, "DejaVu Sans Mono", "Ubuntu Mono", monospace',
      fontSize: 13,
      cursorBlink: true,
      scrollback: 5000,
      macOptionIsMeta: true,
      macOptionClickForcesSelection: true,
      ...terminalColors(),
    })
    const offTheme = onTheme(() => { Object.assign(term.options, terminalColors()) })
    // Only the user copies: programs in the sandbox can't set the clipboard.
    term.attachCustomKeyEventHandler(e => {
      if (!isCopyKey(e) || !term.hasSelection()) return true
      e.preventDefault()
      ClipboardSetText(term.getSelection()).catch(() => {})
      return false
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    try { fit.fit() } catch { /* not laid out yet */ }

    const id = `t${Date.now().toString(36)}-${++counter}`
    let open = false
    let gone = false
    const offOut = EventsOn('term:' + id, (b64: string) => term.write(decode(b64)))
    const offExit = EventsOn('term-exit:' + id, (code: number) => {
      open = false
      if (!gone) onExit.current(code)
    })
    start.current(id, term.cols, term.rows)
      .then(() => {
        open = true
        if (gone) CloseTerminal(id)
        else term.focus()
      })
      .catch(e => term.write(`\x1b[31m${errText(e)}\x1b[0m\r\n`))

    const input = term.onData(d => { if (open) WriteTerminal(id, d).catch(() => {}) })
    let last = ''
    const ro = new ResizeObserver(() => {
      try { fit.fit() } catch { return }
      const size = `${term.cols}x${term.rows}`
      if (open && size !== last) {
        last = size
        ResizeTerminal(id, term.cols, term.rows).catch(() => {})
      }
    })
    ro.observe(el)
    return () => {
      gone = true
      ro.disconnect()
      input.dispose()
      offTheme()
      offOut()
      offExit()
      if (open) CloseTerminal(id)
      term.dispose()
    }
  }, [])

  return <div className="terminal" ref={box} />
}
