import { api } from './api'
import { ListField, useList } from './ListField'
import type { WorkspaceView } from './types'
import { Btn, FormPage, useNotices } from './ui'

// RULES are the lists of masks a workspace has.
export const RULES = [
  { key: 'write', title: 'Auto-approve', hint: 'Added without asking, for writing or reading. Examples: team/api, team/lib-*, or team/** for everything below team.', example: 'team/lib-*' },
  { key: 'read', title: 'Auto-approve read-only', hint: 'Added without asking if the agent only wants to read. If it wants to write, you are asked.', example: 'team/**' },
  { key: 'deny', title: 'Auto-deny', hint: 'Refused without asking, even if a list above has it too. A name alone, like secrets-*, means repos of that name in every group.', example: 'team/secrets-*' },
] as const

// RulesForm edits which repo requests are answered without asking.
export function RulesForm(props: { ws: WorkspaceView; onCancel: () => void; onDone: () => void }) {
  const { ws } = props
  const lists = { write: useList(ws.rules.write), read: useList(ws.rules.read), deny: useList(ws.rules.deny) }
  const { run } = useNotices()
  return (
    <FormPage title={`Request rules of ${ws.name}`} intro="Repos that agents get or don't get without asking you. All others wait for your answer.">
      {RULES.map(r => <ListField key={r.key} label={r.title} hint={r.hint} placeholder={r.example} list={lists[r.key]} />)}
      <div className="form-actions">
        <Btn kind="primary" onClick={async () => {
          const rules = { write: lists.write.all(), read: lists.read.all(), deny: lists.deny.all() }
          if (await run(() => api.setRules(ws.name, rules), 'rules saved')) props.onDone()
        }}>Save</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
