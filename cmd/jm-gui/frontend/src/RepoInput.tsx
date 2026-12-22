import { lines, pickFolder } from './api'
import { Btn, Field, useNotices } from './ui'

// repoList reads one full repo path per line or comma. Not split on spaces:
// folder names may have them.
export const repoList = (text: string) => lines(text.replace(/,/g, '\n'))

// RepoInput takes repos by full path; on this machine folders can be picked.
export function RepoInput(props: { host: string; label: string; value: string; onChange: (change: (old: string) => string) => void; autoFocus?: boolean }) {
  const { run } = useNotices()
  return (
    <Field label={props.label} hint="Full paths, one per line: /Users/me/code/api, github.com/acme/web, or a git URL">
      <textarea rows={3} autoFocus={props.autoFocus} value={props.value} onChange={e => { const v = e.target.value; props.onChange(() => v) }}
        placeholder={'/Users/me/code/api\ngithub.com/acme/web'} />
      {props.host === 'local' ? (
        <div>
          <Btn small onClick={() => run(async () => {
            const dir = await pickFolder('Choose a repo folder')
            if (dir) props.onChange(old => lines(old).includes(dir) ? old : [...lines(old), dir].join('\n'))
          })}>Choose folder…</Btn>
        </div>
      ) : null}
    </Field>
  )
}
