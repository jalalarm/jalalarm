// Serves the page to a normal browser with mock.js (sample data) in place of
// the Go side, reloading on every change. Nothing real is read or changed.
// Run with npm run preview:mock, or make gui-preview; PORT=5200 picks another port.
import { createServer } from 'vite'
import react from '@vitejs/plugin-react'
import fs from 'node:fs'
import { fileURLToPath } from 'node:url'

const mock = fileURLToPath(new URL('mock.js', import.meta.url))
const server = await createServer({
  configFile: false,
  root: fileURLToPath(new URL('..', import.meta.url)),
  plugins: [react(), {
    name: 'mock-backend',
    configureServer(s) {
      s.watcher.add(mock)
      s.watcher.on('change', f => { if (f === mock) s.ws.send({ type: 'full-reload' }) })
    },
    transformIndexHtml: () => [{ tag: 'script', children: fs.readFileSync(mock, 'utf8'), injectTo: 'head-prepend' }],
  }],
  server: { host: '127.0.0.1', port: Number(process.env.PORT) || 5199, strictPort: true },
})
await server.listen()
server.printUrls()
