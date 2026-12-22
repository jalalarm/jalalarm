package main

import (
	"errors"
	"os/exec"
	"runtime"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
)

// openInTerminal runs a command in the system's terminal app.
func openInTerminal(prog string, args []string) error {
	line := jm.ShellQuote(prog)
	for _, a := range args {
		line += " " + jm.ShellQuote(a)
	}
	switch runtime.GOOS {
	case "darwin":
		script := `on run argv
tell application "Terminal"
	activate
	do script (item 1 of argv)
end tell
end run`
		return exec.Command("osascript", "-e", script, line).Run()
	case "linux":
		for _, t := range linuxTerminals(line) {
			if p, err := exec.LookPath(t[0]); err == nil {
				return exec.Command(p, t[1:]...).Start()
			}
		}
		return errors.New("no terminal app found (tried x-terminal-emulator, gnome-terminal, konsole, xfce4-terminal, kitty, alacritty, xterm); run: " + line)
	}
	return errors.New("opening a terminal is not supported here; run: " + line)
}

// linuxTerminals are the commands that open a terminal running line, most
// common first.
func linuxTerminals(line string) [][]string {
	sh := []string{"sh", "-c", line + `; printf '\n[session detached; press Enter]'; read _`}
	q := strings.Join([]string{sh[0], sh[1], jm.ShellQuote(sh[2])}, " ")
	return [][]string{
		append([]string{"x-terminal-emulator", "-e"}, sh...),
		append([]string{"gnome-terminal", "--"}, sh...),
		append([]string{"konsole", "-e"}, sh...),
		{"xfce4-terminal", "-e", q},
		append([]string{"kitty"}, sh...),
		append([]string{"alacritty", "-e"}, sh...),
		append([]string{"xterm", "-e"}, sh...),
	}
}
