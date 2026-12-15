package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"
)

const maxLogBytes = 1 << 20

// logPath: %LOCALAPPDATA%\claude-resume-hook\hook.log on Windows,
// $XDG_STATE_HOME/claude-resume-hook/hook.log (or ~/.local/state/...) elsewhere.
// CLAUDE_RESUME_HOOK_LOG overrides it.
func logPath() string {
	if p := os.Getenv("CLAUDE_RESUME_HOOK_LOG"); p != "" {
		return p
	}
	var base string
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	} else if base = os.Getenv("XDG_STATE_HOME"); base == "" {
		if h, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(h, ".local", "state")
		}
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "claude-resume-hook", "hook.log")
}

// logf appends one line to the log. It never fails loudly and never logs
// the token.
func logf(format string, a ...any) {
	p := logPath()
	if p == "" {
		return
	}
	_ = os.MkdirAll(filepath.Dir(p), 0o700)
	if st, err := os.Stat(p); err == nil && st.Size() > maxLogBytes {
		_ = os.Rename(p, p+".old")
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "%s pid=%d %s\n", time.Now().Format(time.RFC3339), os.Getpid(), fmt.Sprintf(format, a...))
}
