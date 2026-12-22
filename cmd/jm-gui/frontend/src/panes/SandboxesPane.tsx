import { useCallback, useEffect, useState } from 'react'
import type { ReactNode } from 'react'
import { age, api, errText } from '../api'
import type { FeatureView, SandboxList, SandboxView } from '../types'
import { Btn, Dot, Empty, confirmAction, useNotices } from '../ui'

const POLL_MS = 5000

export function bytes(n: number): string {
  if (n >= 1e9) return `${+(n / 1e9).toFixed(1)} GB`
  return n >= 1e6 ? `${Math.round(n / 1e6)} MB` : `${Math.round(n / 1e3)} kB`
}

// SandboxesPane lists every sandbox on this computer. Only those of features
// can be started and stopped, only leftovers deleted.
export function SandboxesPane(props: { features: FeatureView[]; openFeature: (name: string) => void; children?: ReactNode }) {
  const [list, setList] = useState<SandboxList | null>(null)
  const [error, setError] = useState('')
  const { run } = useNotices()
  const load = useCallback(async () => {
    try { setList(await api.sandboxes()); setError('') } catch (e) { setError(errText(e)) }
  }, [])
  useEffect(() => {
    load()
    const t = setInterval(load, POLL_MS)
    return () => clearInterval(t)
  }, [load])

  const stop = async (s: SandboxView) => {
    const running = (props.features.find(f => f.name === s.feature)?.sessions ?? []).filter(x => x.running).map(x => x.name)
    if (running.length && !await confirmAction(
      `Stop the sandbox of ${s.feature}? Everything running in ${running.length === 1 ? 'session' : 'sessions'} ${running.join(', ')} ends. Files stay, and Resume reopens a session.`, 'Stop')) return
    await run(() => api.stopSandbox(s.feature), `sandbox of ${s.feature} stopped`)
    await load()
  }
  const action = (s: SandboxView) => {
    if (s.owner === 'feature') {
      if (s.state === 'missing') return null
      return s.state === 'running'
        ? <Btn small onClick={() => stop(s)}>Stop</Btn>
        : <Btn small onClick={() => run(() => api.startSandbox(s.feature), `sandbox of ${s.feature} started`).then(load)}>Start</Btn>
    }
    if (s.owner !== 'leftover') return null
    return <Btn small kind="danger" onClick={async () => {
      if (!await confirmAction(`Delete the sandbox ${s.name}? Its feature is already gone; everything inside the sandbox is lost.`, 'Delete')) return
      await run(() => api.deleteSandbox(s.name), 'sandbox deleted')
      await load()
    }}>Delete</Btn>
  }

  const rows = list?.sandboxes ?? []
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>Sandboxes</h2>
          <div className="sub">Every sandbox on this computer. A feature has one, and it is deleted with the feature.</div>
        </div>
      </div>
      {error ? <div className="banner error">{error}</div> : null}
      {!list ? (error ? null : <Empty>Loading…</Empty>) : rows.length ? (
        <table>
          <thead><tr><th>FEATURE</th><th>STATE</th><th>AGENT</th><th>IMAGE</th><th>CPUS</th><th>MEMORY</th><th>DISK</th><th>PORTS</th><th>USED</th><th /></tr></thead>
          <tbody>
            {rows.map(s => (
              <tr key={s.name} title={s.name}>
                <td>{s.owner === 'feature'
                  ? <><button className="link" onClick={() => props.openFeature(s.feature)}>{s.feature}</button> <span className="dim">{s.workspace}</span></>
                  : <><span className="mono">{s.name}</span> <span className="dim">{s.owner === 'leftover' ? 'feature is gone' : 'not from this jm home'}</span></>}</td>
                <td className="nowrap"><Dot state={s.state === 'running' ? 'run' : s.state === 'missing' ? 'warn' : 'off'} /> {s.state}</td>
                <td>{s.agent}</td>
                <td>{s.image}</td>
                <td>{s.cpus || ''}</td>
                <td>{s.memory}</td>
                <td className="nowrap">{list.disk && s.state !== 'missing' ? bytes(s.disk) : ''}</td>
                <td>{(s.ports ?? []).map(p => <a key={p.sandbox} href={`http://localhost:${p.host}`} target="_blank" rel="noreferrer" title={`localhost:${p.host}`}>{p.sandbox} </a>)}</td>
                <td className="nowrap">{age(s.last_used) ? `${age(s.last_used)} ago` : ''}</td>
                <td>{action(s)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : <Empty>No sandboxes. Each new feature gets one.</Empty>}
      {list?.disk ? <p className="dim">Disk: {bytes(list.disk.total)} for all sandboxes and images, {bytes(list.disk.reclaimable)} of it container images no sandbox uses.</p> : null}
      {props.children}
    </div>
  )
}
