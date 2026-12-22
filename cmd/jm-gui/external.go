package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/jalalarm/jalalarm/pkg/jm"
)

// TerminalApp is a terminal app of this computer that can show a session.
type TerminalApp struct {
	ID   string `json:"id"`
	Name string `json:"name"`

	argv func(line string) []string // the command that opens it running line
}

// terminalApps are the installed ones, the default first.
func terminalApps() []TerminalApp {
	var out []TerminalApp
	switch runtime.GOOS {
	case "darwin":
		for _, t := range macTerminals() {
			if macAppInstalled(t.Name) {
				out = append(out, t)
			}
		}
	case "linux":
		for _, t := range linuxTerminals() {
			if _, err := exec.LookPath(t.ID); err == nil {
				out = append(out, t)
			}
		}
	}
	return out
}

func macAppInstalled(name string) bool {
	home, _ := os.UserHomeDir()
	for _, d := range []string{"/Applications", "/System/Applications/Utilities", "/Applications/Utilities", filepath.Join(home, "Applications")} {
		if _, err := os.Stat(filepath.Join(d, name+".app")); err == nil {
			return true
		}
	}
	return false
}

// pickTerminal is the app with this id, or the default when none is chosen or
// the chosen one is gone.
func pickTerminal(apps []TerminalApp, id string) (TerminalApp, bool) {
	for _, t := range apps {
		if t.ID == id {
			return t, true
		}
	}
	if len(apps) == 0 {
		return TerminalApp{}, false
	}
	return apps[0], true
}

// openInTerminal runs a command in a terminal app.
func openInTerminal(app, prog string, args []string) error {
	line := jm.ShellQuote(prog)
	for _, a := range args {
		line += " " + jm.ShellQuote(a)
	}
	t, ok := pickTerminal(terminalApps(), app)
	if !ok {
		return errors.New("no terminal app found; run: " + line)
	}
	argv := t.argv(line)
	c := exec.Command(argv[0], argv[1:]...)
	if runtime.GOOS != "darwin" {
		return c.Start() // the terminal itself, which stays open
	}
	if out, err := c.CombinedOutput(); err != nil {
		return errors.New(t.Name + " did not open: " + strings.TrimSpace(string(out)))
	}
	return nil
}

// shell runs line and then waits, so the reason a session ended stays visible.
func shell(line string) []string {
	return []string{"/bin/sh", "-c", line + `; printf '\n[session detached; press Enter]'; read _`}
}

func shellLine(line string) string {
	sh := shell(line)
	return sh[0] + " " + sh[1] + " " + jm.ShellQuote(sh[2])
}

func macTerminals() []TerminalApp {
	script := func(app, body string, arg func(string) string) func(string) []string {
		s := "on run argv\ntell application \"" + app + "\"\nactivate\n" + body + "\nend tell\nend run"
		return func(line string) []string { return []string{"osascript", "-e", s, arg(line)} }
	}
	// These are started anew with the command as arguments.
	open := func(app string, before ...string) func(string) []string {
		return func(line string) []string {
			return append(append([]string{"open", "-na", app, "--args"}, before...), shell(line)...)
		}
	}
	plain := func(line string) string { return line }
	return []TerminalApp{
		{"terminal", "Terminal", script("Terminal", "do script (item 1 of argv)", plain)},
		{"iterm", "iTerm", script("iTerm", "set w to (create window with default profile)\ntell current session of w to write text (item 1 of argv)", plain)},
		// Not "open -na": a second Ghostty opens the windows of the first again.
		{"ghostty", "Ghostty", script("Ghostty", "set c to new surface configuration\nset command of c to (item 1 of argv)\nnew window with configuration c", shellLine)},
		{"kitty", "kitty", open("kitty")},
		{"alacritty", "Alacritty", open("Alacritty", "-e")},
		{"wezterm", "WezTerm", open("WezTerm", "start", "--")},
	}
}

// linuxTerminals have the program as id, the system's choice first.
func linuxTerminals() []TerminalApp {
	run := func(prog string, before ...string) func(string) []string {
		return func(line string) []string { return append(append([]string{prog}, before...), shell(line)...) }
	}
	return []TerminalApp{
		{"x-terminal-emulator", "System default", run("x-terminal-emulator", "-e")},
		{"gnome-terminal", "GNOME Terminal", run("gnome-terminal", "--")},
		{"konsole", "Konsole", run("konsole", "-e")},
		{"xfce4-terminal", "Xfce Terminal", func(line string) []string { return []string{"xfce4-terminal", "-e", shellLine(line)} }},
		{"ghostty", "Ghostty", run("ghostty", "-e")},
		{"kitty", "kitty", run("kitty")},
		{"alacritty", "Alacritty", run("alacritty", "-e")},
		{"wezterm", "WezTerm", run("wezterm", "start", "--")},
		{"xterm", "xterm", run("xterm", "-e")},
	}
}
