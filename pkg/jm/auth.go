package jm

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

// The Claude subscription token (from `claude setup-token`) lives in
// <home>/secret/claude-oauth-token, mode 0600, outside every mount. jm run
// passes it to claude as CLAUDE_CODE_OAUTH_TOKEN.

func (m *Manager) claudeTokenPath() string { return m.Home.Path("secret", "claude-oauth-token") }

// SetClaudeToken stores a setup-token.
func (m *Manager) SetClaudeToken(tok string) error {
	tok = strings.TrimSpace(tok)
	if tok == "" || strings.ContainsAny(tok, " \t\r\n") {
		return errors.New("empty or malformed token")
	}
	if !strings.HasPrefix(tok, "sk-ant-oat") {
		return errors.New("this is not a `claude setup-token` token (it starts with sk-ant-oat); for an API key use `jm auth claude --api-key`")
	}
	return writeFileAtomic(m.claudeTokenPath(), []byte(tok+"\n"), 0o600)
}

// ClaudeToken returns the stored token, or "" if none.
func (m *Manager) ClaudeToken() (string, error) {
	b, err := os.ReadFile(m.claudeTokenPath())
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("read Claude token: %w", err)
	}
	return strings.TrimSpace(string(b)), nil
}

// RemoveClaudeToken deletes the stored token.
func (m *Manager) RemoveClaudeToken() error {
	err := os.Remove(m.claudeTokenPath())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}
