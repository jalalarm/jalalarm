package jm

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

// Host is a remote server that runs jm, reached over ssh. Hosts are kept in
// <home>/hosts.yaml of the machine you work from; the server keeps its own
// jm home with its contexts and workspaces.
type Host struct {
	Name string `yaml:"-" json:"name"`
	SSH  string `yaml:"ssh" json:"ssh"`                       // ssh destination: user@server, or an alias from ~/.ssh/config
	JM   string `yaml:"jm,omitempty" json:"jm,omitempty"`     // jm on the server (default: jm on the login shell's PATH)
	Home string `yaml:"home,omitempty" json:"home,omitempty"` // jm home on the server (default: the server's default)
}

func (h *Home) hostsPath() string { return h.Path("hosts.yaml") }

// Hosts returns the configured remote hosts, sorted by name.
func (h *Home) Hosts() ([]*Host, error) {
	m := map[string]*Host{}
	if err := readYAML(h.hostsPath(), &m); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	var out []*Host
	for n, x := range m {
		x.Name = n
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// LookupHost returns the host with this name.
func (h *Home) LookupHost(name string) (*Host, error) {
	all, err := h.Hosts()
	if err != nil {
		return nil, err
	}
	for _, x := range all {
		if x.Name == name {
			return x, nil
		}
	}
	return nil, fmt.Errorf("host %q not found (list them: jm get host)", name)
}

// SaveHost adds or replaces a host.
func (h *Home) SaveHost(x *Host) error {
	if err := validName("host", x.Name); err != nil {
		return err
	}
	if x.SSH == "" || strings.HasPrefix(x.SSH, "-") || strings.ContainsAny(x.SSH, " \t\n'\"`$;|&") {
		return fmt.Errorf("invalid ssh destination %q (user@server or an ssh config alias)", x.SSH)
	}
	all, err := h.Hosts()
	if err != nil {
		return err
	}
	m := map[string]*Host{}
	for _, o := range all {
		m[o.Name] = o
	}
	m[x.Name] = x
	return writeYAML(h.hostsPath(), m)
}

// RemoveHost deletes a host from the list.
func (h *Home) RemoveHost(name string) error {
	all, err := h.Hosts()
	if err != nil {
		return err
	}
	m := map[string]*Host{}
	found := false
	for _, o := range all {
		if o.Name == name {
			found = true
			continue
		}
		m[o.Name] = o
	}
	if !found {
		return fmt.Errorf("host %q not found (list them: jm get host)", name)
	}
	return writeYAML(h.hostsPath(), m)
}

// SSHCommand is the host command that runs `jm <args>` on the server
// through ssh, in a login shell so PATH includes where jm is installed.
// tty asks ssh for a terminal (interactive commands such as attach).
// $JM_SSH replaces the ssh program (tests use a stand-in).
func (x *Host) SSHCommand(args []string, tty bool) []string {
	jmPath := x.JM
	if jmPath == "" {
		jmPath = "jm"
	}
	quoted := []string{ShellQuote(jmPath)}
	if x.Home != "" {
		quoted = append(quoted, "--home", ShellQuote(x.Home))
	}
	for _, a := range args {
		quoted = append(quoted, ShellQuote(a))
	}
	remote := "exec \"${SHELL:-sh}\" -lc " + ShellQuote(strings.Join(quoted, " "))
	ssh := os.Getenv("JM_SSH")
	if ssh == "" {
		ssh = ToolPath("ssh")
	}
	cmd := []string{ssh}
	if tty {
		cmd = append(cmd, "-t")
	} else {
		// No terminal to ask for a passphrase or host key: fail instead of hanging.
		cmd = append(cmd, "-o", "BatchMode=yes")
	}
	return append(cmd, "--", x.SSH, remote)
}

// ShellQuote quotes s for a POSIX shell.
func ShellQuote(s string) string {
	if s != "" && strings.IndexFunc(s, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("-_./=:@,+", r))
	}) < 0 {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
