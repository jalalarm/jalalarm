// Builds the page as one classic script (jsdom cannot run ES modules)
// into test/.out for run.mjs.
import { build } from 'vite'
import react from '@vitejs/plugin-react'
import { fileURLToPath } from 'node:url'

const here = fileURLToPath(new URL('.', import.meta.url))
await build({
  configFile: false,
  root: here + '..',
  plugins: [react()],
  logLevel: 'error',
  build: {
    outDir: here + '.out', emptyOutDir: true, cssCodeSplit: false, chunkSizeWarningLimit: 4000,
    rollupOptions: { output: { format: 'iife', inlineDynamicImports: true, entryFileNames: 'app.js', assetFileNames: '[name][extname]' } },
  },
})
