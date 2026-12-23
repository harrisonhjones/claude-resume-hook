// Command claude-resume-hook is a Claude Code SessionStart/SessionEnd hook
// that reports how to resume the running Claude session with a signed
// OSC 7577 sequence, so a terminal that supports OSC 7577 (such as
// herdr-core) can relaunch it after the terminal is lost (reboot, crash).
//
// Usage (from Claude Code hooks): claude-resume-hook start|end
// The hook payload arrives as JSON on stdin. It always exits 0.
//
// claude-resume-hook options prints the start options it carries into the
// resume command, after any changes in options.json.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"
)

type payload struct {
	SessionID string `json:"session_id"`
	AgentID   string `json:"agent_id"`
	Cwd       string `json:"cwd"`
	Source    string `json:"source"`
	Reason    string `json:"reason"`
}

// End reasons that mean the person ended the session on purpose. "clear"
// (/clear) isn't one: the new session's start report replaces the record,
// and a clear sent alongside it could land second and delete that report.
var deliberateEnd = map[string]bool{"prompt_input_exit": true, "logout": true}

func main() {
	defer func() {
		if r := recover(); r != nil {
			logf("panic: %v", r)
		}
		os.Exit(0)
	}()
	event := ""
	if len(os.Args) > 1 {
		event = os.Args[1]
	}
	if event == "options" {
		printOptions(os.Stdout)
		return
	}
	run(event, os.Stdin)
}

func run(event string, stdin io.Reader) {
	token := os.Getenv(tokenEnv)
	if token == "" && os.Getenv("HC_TERMINAL_ID") == "" {
		return // not in a terminal that supports OSC 7577
	}
	// An empty token in a terminal's process may be a token the user blanked
	// in settings.json; it's then read from the owner process (below).
	if event != "start" && event != "end" {
		logf("unknown event %q", event)
		return
	}
	if event == "start" {
		if err := hideToken(os.Getenv("CLAUDE_ENV_FILE")); err != nil {
			logf("start: hide token from tool shells: %v", err)
		}
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil {
		logf("%s: read stdin: %v", event, err)
		return
	}
	raw = bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf"))
	var in payload
	if err := json.Unmarshal(raw, &in); err != nil {
		logf("%s: parse payload: %v", event, err)
		return
	}
	if in.SessionID == "" {
		logf("%s: no session id", event)
		return
	}
	if in.AgentID != "" {
		return // a subagent's event; leave the main session's report alone
	}
	term := os.Getenv("HC_TERMINAL_ID")
	tag := fmt.Sprintf("session=%s terminal=%s", in.SessionID, term)

	if event == "end" && !deliberateEnd[in.Reason] {
		logf("end: %s reason=%s: kept record", tag, in.Reason)
		return
	}

	t, err := snapshot()
	if err != nil {
		logf("%s: %s: process snapshot: %v", event, tag, err)
		return
	}
	loc, err := findClaudes(t, os.Getpid())
	if err == nil {
		err = findOwner(t, loc)
	}
	if err != nil {
		logf("%s: %s: ignored: %v", event, tag, err)
		return
	}
	tag += fmt.Sprintf(" owner=%d(%s) top=%d", loc.Owner.PID, loc.Owner.Name, loc.Top.PID)
	token, err = resolveToken(token, loc, tag, event)
	if err != nil {
		return
	}
	now := time.Now().Unix()

	var seq, what string
	if event == "end" {
		seq, err = clearSeq(token, loc.Owner.PID, now)
		what = "clear (reason=" + in.Reason + ")"
	} else {
		opts, warn := loadOptions(optionsPath())
		for _, w := range warn {
			logf("start: %s: options.json: %s", tag, w)
		}
		argv, dropped, ok, berr := resumeArgv(t, loc, in.SessionID, opts)
		if berr != nil {
			logf("start: %s: %v", tag, berr)
			return
		}
		if !ok {
			logf("start: %s: not resumable (print mode or no persistence); no report", tag)
			return
		}
		if len(dropped) > 0 {
			logf("start: %s: dropped options not in the allowlist (add them to options.json to carry them): %s",
				tag, strings.Join(dropped, ", "))
		}
		cwd := ""
		if isAbsPath(in.Cwd) {
			cwd = in.Cwd
		}
		seq, err = reportSeq(token, loc.Owner.PID, now, argv, cwd)
		if bare := argv[:1:1]; err != nil && len(argv) > 3 {
			// The carried options don't fit (or have a control character):
			// a report the terminal rejects would remove the owner's records,
			// so resume without them rather than send nothing.
			bare = append(bare, "--resume", in.SessionID)
			if s, e := reportSeq(token, loc.Owner.PID, now, bare, cwd); e == nil {
				logf("start: %s: dropped carried options: %v", tag, err)
				seq, err, argv = s, nil, bare
			}
		}
		what = fmt.Sprintf("report (source=%s) argv=%q cwd=%q", in.Source, argv, cwd)
	}
	if err != nil {
		logf("%s: %s: build: %v", event, tag, err)
		return
	}
	targets := []int{loc.Owner.PID}
	if near := loc.Claudes[0].PID; near != loc.Owner.PID {
		targets = append(targets, near)
	}
	via, err := writeSeq(targets, []byte(seq))
	if err != nil {
		logf("%s: %s: write failed: %v", event, tag, err)
		return
	}
	logf("%s: %s via=%d: %s", event, tag, via, what)
}

// resumeArgv builds the resume command for the top Claude: its program path,
// the allowlisted options it was started with, then --resume and the
// session id.
func resumeArgv(t *Table, loc *Located, sessionID string, opts *optionSet) (argv, dropped []string, ok bool, err error) {
	args := t.argsOf(loc.Top.PID)
	if len(args) == 0 {
		return nil, nil, false, fmt.Errorf("could not read command line of pid %d", loc.Top.PID)
	}
	carried, dropped, ok := opts.carriedArgs(args[1:])
	if !ok {
		return nil, nil, false, nil
	}
	prog := programPath(runtime.GOOS, args[0], imagePath(loc.Top.PID), fileExists)
	argv = append([]string{prog}, carried...)
	return append(argv, "--resume", sessionID), dropped, true, nil
}

func fileExists(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

// hideToken appends `unset OSC7577_TOKEN` to Claude's SessionStart env file,
// which Claude sources before each Bash tool command. Programs started
// there then can't report in Claude's place, as OSC 7577 asks of a reporter's
// children. The hook keeps the token: hooks get Claude's own environment.
// PowerShell tool commands, MCP servers, and other hooks still inherit it.
func hideToken(envFile string) error {
	if envFile == "" {
		return nil // not a SessionStart hook, or an older Claude Code
	}
	f, err := os.OpenFile(envFile, os.O_WRONLY|os.O_APPEND|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	_, err = f.WriteString("\nunset OSC7577_TOKEN\n")
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

// resolveToken picks the signing token (see pickToken), checks it, and logs
// what it can without ever logging the token. A terminal that gave the
// shell no token (or one blanked and not recoverable) just gets no report.
func resolveToken(own string, loc *Located, tag, event string) (string, error) {
	token, src, err := pickToken(own, func() (string, error) { return ownerEnvToken(loc.Owner.PID) })
	if err != nil {
		logf("%s: %s: %v; no report", event, tag, err)
		return "", err
	}
	if !validToken(token) {
		if own == "" {
			hint := ""
			if isClaude(loc.Owner.Name) {
				// Windows rewrites the environment block when Claude blanks the
				// variable; there's nowhere left to read the token from.
				hint = " (Claude is the owner, so it blanked its own copy; see README, \"Hiding the token from every tool\")"
			}
			logf("%s: %s: %s is empty in the hook's environment and in the owner process (pid %d)%s; no report",
				event, tag, tokenEnv, loc.Owner.PID, hint)
		} else {
			logf("%s: %s: %s has control characters; no report", event, tag, tokenEnv)
		}
		return "", errors.New("invalid token")
	}
	if src != srcOwn {
		logf("%s: %s: token read from %s", event, tag, src)
	}
	return token, nil
}
