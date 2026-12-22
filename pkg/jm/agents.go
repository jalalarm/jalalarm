package jm

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

// Agent is an agent the app offers, with the command that starts it.
type Agent struct {
	Name    string `yaml:"name" json:"name"`
	Command string `yaml:"command" json:"command"`
}

// defaultAgents are offered until the user changes them. Claude does not ask
// before it acts, because the sandbox is what limits it.
func defaultAgents() []Agent {
	return []Agent{{"Claude", "claude --dangerously-skip-permissions"}, {"Codex", "codex"}}
}

// Agents are the agents set in home.yaml, or the default ones.
func (h *Home) Agents() ([]Agent, error) {
	c, err := h.Config()
	if err != nil {
		return nil, err
	}
	if len(c.Agents) == 0 {
		return defaultAgents(), nil
	}
	return c.Agents, nil
}

// SaveAgents sets the agents; none brings back the default ones.
func (h *Home) SaveAgents(agents []Agent) error {
	var out []Agent
	for _, a := range agents {
		a.Name, a.Command = oneLine(a.Name), oneLine(a.Command)
		switch {
		case a.Name == "" && a.Command == "":
			continue
		case a.Name == "":
			return fmt.Errorf("the agent with command %q needs a name", a.Command)
		case a.Command == "":
			return fmt.Errorf("agent %s needs a command", a.Name)
		case slices.ContainsFunc(out, func(o Agent) bool { return strings.EqualFold(o.Name, a.Name) }):
			return errors.New("two agents are called " + a.Name)
		}
		out = append(out, a)
	}
	unlock, err := h.Lock("config")
	if err != nil {
		return err
	}
	defer unlock()
	c, err := h.Config()
	if err != nil {
		return err
	}
	c.Agents = out
	return h.SaveConfig(c)
}

// claudePermissions are the options that say what claude asks, as set for the
// first claude among the agents. Commands without such an option get them.
func (h *Home) claudePermissions() ([]string, error) {
	agents, err := h.Agents()
	if err != nil {
		return nil, err
	}
	for _, a := range append(agents, defaultAgents()...) {
		if argv := strings.Fields(a.Command); isClaude(argv) {
			return permissionArgs(argv[1:]), nil
		}
	}
	return nil, nil
}

// permissionArgs picks the options that set what claude asks.
func permissionArgs(args []string) []string {
	var out []string
	for i, a := range args {
		switch {
		case a == "--permission-mode" && i+1 < len(args):
			out = append(out, a, args[i+1])
		case strings.HasPrefix(a, "--permission-mode="), a == "--dangerously-skip-permissions", a == "--allow-dangerously-skip-permissions":
			out = append(out, a)
		}
	}
	return out
}

// sandboxAgent is the kind of sandbox that has a program: each has only its
// own agent. Other programs get claude's.
func sandboxAgent(program string) string {
	switch p := filepath.Base(program); p {
	case "codex", "copilot", "devin", "droid", "kiro", "opencode":
		return p
	case "cursor", "cursor-agent":
		return "cursor"
	}
	return "claude"
}
