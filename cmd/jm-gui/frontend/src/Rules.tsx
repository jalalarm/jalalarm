import { ListField, useList } from './ListField'
import type { RequestRules } from './types'
import { Btn, FormPage, useNotices } from './ui'

// RULES are the lists of masks a workspace or context has.
const RULES = [
  { key: 'write', title: 'Auto-approve', hint: 'Added without asking, for writing or reading.', example: 'team/lib-*' },
  { key: 'read', title: 'Auto-approve read-only', hint: 'Added without asking if the agent only wants to read. If it wants to write, you are asked.', example: 'team/**' },
  { key: 'deny', title: 'Auto-deny', hint: 'Refused without asking, even if a list above or another rule has it too.', example: 'team/secrets-*' },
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

// RulesSection shows the rules on the page of their workspace or context.
export function RulesSection(props: { rules: RequestRules; edit: () => void }) {
  return (
    <section>
      <h3>Request rules</h3>
      <table className="rules">
        <tbody>
          {RULES.map(r => (
            <tr key={r.key}>
              <td className="nowrap">{r.title}</td>
              <td>{props.rules[r.key].length ? <span className="mono">{props.rules[r.key].join(', ')}</span> : <span className="dim">None</span>}</td>
            </tr>
          ))}
        </tbody>
      </table>
      <div className="create"><Btn onClick={props.edit}>Edit rules</Btn></div>
    </section>
  )
}

// RulesForm edits which repo requests are answered without asking.
export function RulesForm(props: {
  name: string
  rules: RequestRules
  scope: string // where the rules hold
  save: (rules: RequestRules) => Promise<unknown>
  onCancel: () => void
  onDone: () => void
}) {
  const lists = { write: useList(props.rules.write), read: useList(props.rules.read), deny: useList(props.rules.deny) }
  const { run } = useNotices()
  return (
    <FormPage title={`Request rules of ${props.name}`} intro={`Repos that agents get or don't get without asking you. All others wait for your answer. ${props.scope}`}>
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
          if (await run(() => props.save(rules), 'rules saved')) props.onDone()
        }}>Save</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
