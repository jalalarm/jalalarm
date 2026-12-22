import { useState } from 'react'
import { api } from '../api'
import type { Image } from '../types'
import { Btn, CreateBtn, Empty, Field, FormPage, confirmAction, useNotices } from '../ui'

// KitPane is what sandboxes are made from: the user's own images.
export function KitPane(props: { images: Image[]; stock: string[]; open: (name: string) => void; create: () => void }) {
  const { run } = useNotices()
  return (
    <div className="pane scroll">
      <div className="pane-head">
        <div>
          <h2>sbx kit</h2>
          <div className="sub">What the sandboxes of new features are made from.</div>
        </div>
      </div>
      <section>
        <h3>Images</h3>
        <p className="dim">Your own come on top of the stock images: {props.stock.join(', ')}.</p>
        {props.images.length ? (
          <table>
            <thead><tr><th>NAME</th><th>AGENT</th><th>CONTAINER IMAGE</th><th /></tr></thead>
            <tbody>
              {props.images.map(i => (
                <tr key={i.name} className="click" onClick={() => props.open(i.name)}>
                  <td><b>{i.name}</b></td>
                  <td>{i.agent}</td>
                  <td className="mono">{i.template}</td>
                  <td onClick={e => e.stopPropagation()}><Btn small kind="danger" onClick={async () => {
                    if (!await confirmAction(`Delete the image ${i.name} from this list? Features made from it keep their sandbox.`, 'Delete')) return
                    await run(() => api.deleteImage(i.name), 'image deleted')
                  }}>Delete</Btn></td>
                </tr>
              ))}
            </tbody>
          </table>
        ) : <Empty>No images of your own yet.</Empty>}
        <CreateBtn onClick={props.create}>New image</CreateBtn>
      </section>
    </div>
  )
}

export function ImageForm(props: { initial?: Image; stock: string[]; onCancel: () => void; onDone: () => void }) {
  const { initial } = props
  const [name, setName] = useState(initial?.name ?? '')
  const [agent, setAgent] = useState(initial?.agent ?? props.stock[0] ?? 'claude')
  const [template, setTemplate] = useState(initial?.template ?? '')
  const { run } = useNotices()
  return (
    <FormPage title={initial ? `Image ${initial.name}` : 'New image'}
      intro={initial ? 'Changes apply to new features; existing ones keep their sandbox.' : 'A container image with your own tools, for the sandboxes of new features.'}>
      <Field label="Name">
        <input autoFocus={!initial} disabled={!!initial} value={name} onChange={e => setName(e.target.value)} placeholder="go" />
      </Field>
      <Field label="Agent" hint="The agent the container image has installed.">
        <select value={agent} onChange={e => setAgent(e.target.value)}>
          {props.stock.map(a => <option key={a} value={a}>{a}</option>)}
        </select>
      </Field>
      <Field label="Container image" hint="With its registry. Build it from docker/sandbox-templates, or save a sandbox with sbx template save.">
        <input className="mono" value={template} onChange={e => setTemplate(e.target.value)} placeholder="docker.io/acme/claude-go:1" />
      </Field>
      <div className="form-actions">
        <Btn kind="primary" disabled={!name.trim() || !template.trim()} onClick={async () => {
          const image = { name: name.trim(), agent, template: template.trim() }
          if (await run(() => api.saveImage(image, !initial), `image ${image.name} saved`)) props.onDone()
        }}>{initial ? 'Save' : 'Create'}</Btn>
        <Btn onClick={props.onCancel}>Cancel</Btn>
      </div>
    </FormPage>
  )
}
