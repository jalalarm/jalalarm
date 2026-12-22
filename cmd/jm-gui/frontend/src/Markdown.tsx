import ReactMarkdown from 'react-markdown'
import remarkGfm from 'remark-gfm'

// Markdown shows a description. HTML in it stays text, and images are only
// named: the page loads nothing from outside.
export function Markdown({ text }: { text: string }) {
  return (
    <div className="markdown">
      <ReactMarkdown remarkPlugins={[remarkGfm]} components={{
        img: ({ alt }) => <span className="dim">[image{alt ? `: ${alt}` : ''}]</span>,
        a: ({ href, children }) => <a href={href} target="_blank" rel="noreferrer">{children}</a>,
      }}>{text}</ReactMarkdown>
    </div>
  )
}
