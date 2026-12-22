import { useEffect, useRef } from 'react'
import { Terminal as XTerm } from '@xterm/xterm'
import { FitAddon } from '@xterm/addon-fit'
import '@xterm/xterm/css/xterm.css'
import { CloseTerminal, OpenTerminal, ResizeTerminal, WriteTerminal } from '../wailsjs/go/main/App'
import { EventsOn } from '../wailsjs/runtime/runtime'
import { errText } from './api'

let counter = 0

function decode(b64: string): Uint8Array {
  const s = atob(b64)
  const out = new Uint8Array(s.length)
  for (let i = 0; i < s.length; i++) out[i] = s.charCodeAt(i)
  return out
}

// Terminal attaches to a running session (tmux in the sandbox) and shows it
// with xterm.js. Closing the view only detaches: the session keeps running.
export function Terminal(props: {
  host: string
  feature: string
  session: string
  attempt: number
  onExit: () => void
}) {
  const box = useRef<HTMLDivElement>(null)
  const onExit = useRef(props.onExit)
  onExit.current = props.onExit

  useEffect(() => {
    const el = box.current!
    const term = new XTerm({
      fontFamily: 'Menlo, "DejaVu Sans Mono", "Ubuntu Mono", monospace',
      fontSize: 13,
      cursorBlink: true,
      scrollback: 5000,
      macOptionIsMeta: true,
      theme: { background: '#121417', foreground: '#d8dee9', cursor: '#d8dee9', selectionBackground: '#3b4252' },
    })
    const fit = new FitAddon()
    term.loadAddon(fit)
    term.open(el)
    try { fit.fit() } catch { /* not laid out yet */ }

    const id = `t${Date.now().toString(36)}-${++counter}`
    let open = false
    let gone = false
    const offOut = EventsOn('term:' + id, (b64: string) => term.write(decode(b64)))
    const offExit = EventsOn('term-exit:' + id, () => {
      open = false
      if (!gone) onExit.current()
    })
    OpenTerminal(id, { host: props.host, feature: props.feature, session: props.session, window: '' }, term.cols, term.rows)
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
      offOut()
      offExit()
      if (open) CloseTerminal(id)
      term.dispose()
    }
  }, [props.host, props.feature, props.session, props.attempt])

  return <div className="terminal" ref={box} />
}
