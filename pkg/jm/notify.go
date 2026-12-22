package jm

import (
	"context"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// Notify tells the user about a pending request: a desktop notification on
// macOS or Linux, plus the webhooks (ntfy, Slack) set in the workspace's contexts.
func (m *Manager) Notify(ctx context.Context, w *Workspace, title, msg string) {
	switch runtime.GOOS {
	case "darwin":
		script := `on run argv
display notification (item 2 of argv) with title (item 1 of argv)
end run`
		_ = exec.CommandContext(ctx, "osascript", "-e", script, title, msg).Run()
	case "linux":
		// Desktop sessions only; on a server without one this fails quietly.
		if p, err := exec.LookPath("notify-send"); err == nil {
			_ = exec.CommandContext(ctx, p, "--app-name=jm", "--", title, msg).Run()
		}
	}
	ctxs, _ := m.Contexts(w)
	for _, c := range ctxs {
		if c.Notify == "" || !(strings.HasPrefix(c.Notify, "https://") || strings.HasPrefix(c.Notify, "http://")) {
			continue
		}
		body := title + ": " + msg
		ct := "text/plain"
		if strings.Contains(c.Notify, "hooks.slack.com") {
			body, ct = `{"text":`+jsonString(body)+`}`, "application/json"
		}
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		req, err := http.NewRequestWithContext(cctx, http.MethodPost, c.Notify, strings.NewReader(body))
		if err == nil {
			req.Header.Set("Content-Type", ct)
			if resp, err := http.DefaultClient.Do(req); err == nil {
				resp.Body.Close()
			}
		}
		cancel()
	}
}

func jsonString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"', '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case '\n':
			b.WriteString(`\n`)
		default:
			if r < 0x20 {
				continue
			}
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}
