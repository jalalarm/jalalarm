import { api } from './api'
import { ListField, useList } from './ListField'
import type { WorkspaceView } from './types'
import { Btn, FormPage, useNotices } from './ui'

// RULES are the lists of masks a workspace has.
export const RULES = [
  { key: 'write', title: 'Auto-approve', hint: 'Added without asking, for writing or reading.', example: 'team/lib-*' },
  { key: 'read', title: 'Auto-approve read-only', hint: 'Added without asking if the agent only wants to read. If it wants to write, you are asked.', example: 'team/**' },
  { key: 'deny', title: 'Auto-deny', hint: 'Refused without asking, even if a list above has it too.', example: 'team/secrets-*' },
] as const

// EXAMPLES are masks and what they cover; TestRuleExamples in pkg/jm checks them.
const EXAMPLES: [mask: string, covers: string][] = [
  ['*', 'every repo'],
  ['team/api', 'only this repo'],
  ['team/lib-*', 'repos directly in team whose name starts with lib-'],
  ['team/**', 'everything in team and its subgroups'],
  ['gl.company.com/team/**', 'the same, but only on this server'],
  ['devops', 'repos named devops in any group, but not the repos inside a group called devops'],
  ['*devops*', 'repos with devops in their name, in any group'],
  ['**/devops/**', 'everything inside a group called devops, at any level'],
  ['~/work/**', 'every local repo below this folder'],
]

// RulesForm edits which repo requests are answered without asking.
export function RulesForm(props: { ws: WorkspaceView; onCancel: () => void; onDone: () => void }) {
  const { ws } = props
  const lists = { write: useList(ws.rules.write), read: useList(ws.rules.read), deny: useList(ws.rules.deny) }
  const { run } = useNotices()
  return (
    <FormPage title={`Request rules of ${ws.name}`} intro="Repos that agents get or don't get without asking you. All others wait for your answer.">
      {RULES.map(r => <ListField key={r.key} label={r.title} hint={r.hint} placeholder={r.example} list={lists[r.key]} />)}
      <section>
        <h3>Examples</h3>
        <p className="dim">They work the same in every list. One exception: local repos in nested folders are auto-approved only by a mask with their path, like the last one.</p>
        <table>
          <tbody>
            {EXAMPLES.map(([mask, covers]) => <tr key={mask}><td className="mono nowrap">{mask}</td><td>{covers}</td></tr>)}
          </tbody>
        </table>
      </section>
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
