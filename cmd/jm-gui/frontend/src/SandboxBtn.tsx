import { api } from './api'
import type { FeatureView } from './types'
import { Btn, confirmAction, useNotices } from './ui'

// SandboxBtn starts or stops the sandbox of a feature. It asks before
// stopping one with running sessions. A missing sandbox gets no button.
export function SandboxBtn(props: {
  feature: string
  state: string
  sessions: FeatureView['sessions']
  children?: string // after Start or Stop
  small?: boolean
  after?: () => unknown
}) {
  const { feature, state } = props
  const { run } = useNotices()
  if (state === 'missing') return null
  const label = (verb: string) => props.children ? `${verb} ${props.children}` : verb
  const stop = async () => {
    const running = (props.sessions ?? []).filter(x => x.running).map(x => x.name)
    if (running.length && !await confirmAction(
      `Stop the sandbox of ${feature}? Everything running in ${running.length === 1 ? 'session' : 'sessions'} ${running.join(', ')} ends. Files stay, and Resume reopens a session.`, 'Stop')) return
    await run(() => api.stopSandbox(feature), `sandbox of ${feature} stopped`)
    await props.after?.()
  }
  const start = async () => {
    await run(() => api.startSandbox(feature), `sandbox of ${feature} started`)
    await props.after?.()
  }
  return state === 'running'
    ? <Btn small={props.small} onClick={stop}>{label('Stop')}</Btn>
    : <Btn small={props.small} onClick={start}>{label('Start')}</Btn>
}
