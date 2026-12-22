import type { ITheme } from '@xterm/xterm'

// The app's colors: light, dark, or what the system uses. Kept per user of
// the app, like the page shown last. style.css has the colors of both.

export type Theme = 'system' | 'light' | 'dark'
export const THEMES: { value: Theme; label: string }[] = [
  { value: 'system', label: 'System' },
  { value: 'light', label: 'Light' },
  { value: 'dark', label: 'Dark' },
]

const KEY = 'jm.theme'
const system = window.matchMedia('(prefers-color-scheme: light)')
const listeners = new Set<() => void>()

export function savedTheme(): Theme {
  const t = localStorage.getItem(KEY)
  return THEMES.find(x => x.value === t)?.value ?? 'system'
}

export function isLight(): boolean {
  const t = savedTheme()
  return t === 'light' || (t === 'system' && system.matches)
}

function apply() {
  document.documentElement.dataset.theme = isLight() ? 'light' : 'dark'
  listeners.forEach(fn => fn())
}

export function setTheme(t: Theme) {
  localStorage.setItem(KEY, t)
  apply()
}

// startTheme colors the page and follows the system from then on.
export function startTheme() {
  apply()
  system.addEventListener('change', apply)
}

// onTheme calls fn after each change until the returned function is called.
export function onTheme(fn: () => void): () => void {
  listeners.add(fn)
  return () => { listeners.delete(fn) }
}

const darkTerminal: ITheme = { background: '#121417', foreground: '#d8dee9', cursor: '#d8dee9', selectionBackground: '#3b4252' }
const lightTerminal: ITheme = { background: '#ffffff', foreground: '#1f2530', cursor: '#1f2530', selectionBackground: '#c5d8f5' }

// terminalColors are the xterm options for the current colors. Programs that
// expect a dark terminal print white text; the contrast ratio keeps it
// readable on the light one.
export const terminalColors = () => isLight()
  ? { theme: lightTerminal, minimumContrastRatio: 4.5 }
  : { theme: darkTerminal, minimumContrastRatio: 1 }
