package main

import (
	"context"
	"os"
	"os/exec"
	"strings"
	"time"
)

// loginShellPath gives the app the PATH of a login shell. Apps started from
// Finder or a desktop launcher get a bare PATH without Homebrew or ~/go/bin,
// where sbx, git, gh and jm live.
func loginShellPath() {
	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/sh"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, shell, "-lc", `printf '%s' "$PATH"`).Output()
	if err != nil {
		return
	}
	path := strings.TrimSpace(string(out))
	if path == "" {
		return
	}
	seen := map[string]bool{}
	var dirs []string
	for _, d := range strings.Split(path+":"+os.Getenv("PATH"), ":") {
		if d != "" && !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	os.Setenv("PATH", strings.Join(dirs, ":"))
}
