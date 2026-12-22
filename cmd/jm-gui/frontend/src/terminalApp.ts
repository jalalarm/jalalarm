// The terminal app that shows a session outside this one. Kept per user of
// the app, like its colors. Empty: the default, the first one found.

const KEY = 'jm.terminal'

export const savedTerminal = () => localStorage.getItem(KEY) ?? ''
export const setTerminal = (id: string) => localStorage.setItem(KEY, id)
