package main

import (
	"errors"
	"path/filepath"
	"strings"
)

// Proc is one row of the process table.
type Proc struct {
	PID  int
	PPID int
	SID  int    // session id (Linux only)
	Name string // image name, e.g. claude.exe or claude
}

// Table is a one-time snapshot of the process table. Args reads a process's
// command line on demand; it's only needed for a few processes per run.
type Table struct {
	Procs map[int]*Proc
	Args  func(pid int) ([]string, error)
	args  map[int][]string
}

func (t *Table) argsOf(pid int) []string {
	if a, ok := t.args[pid]; ok {
		return a
	}
	if t.args == nil {
		t.args = map[int][]string{}
	}
	var a []string
	if t.Args != nil {
		a, _ = t.Args(pid)
	}
	t.args[pid] = a
	return a
}

// Located is the result of the walk: the run of Claude processes (nearest
// first), the top of the run, and the process that owns the report.
type Located struct {
	Claudes []*Proc
	Top     *Proc
	Owner   *Proc
}

var errNotTopLevel = errors.New("claude is not the terminal's top-level program (nested or not in a terminal)")

func isClaude(name string) bool {
	n := strings.ToLower(name)
	return n == "claude" || n == "claude.exe"
}

func (t *Table) parent(p *Proc) *Proc {
	if p == nil || p.PPID == p.PID {
		return nil
	}
	return t.Procs[p.PPID]
}

// findClaudes walks up from self and finds the Claude this hook belongs to:
// it skips non-Claude processes (the hook, the shell that started it), then
// collects the first unbroken run of Claude processes. The owner is left for
// the OS-specific rules (findOwner).
func findClaudes(t *Table, self int) (*Located, error) {
	p := t.Procs[self]
	if p == nil {
		return nil, errors.New("own process not in table")
	}
	for i := 0; p != nil && !isClaude(p.Name); i++ {
		if i > 16 {
			return nil, errors.New("no claude ancestor")
		}
		p = t.parent(p)
	}
	if p == nil {
		return nil, errors.New("no claude ancestor")
	}
	loc := &Located{}
	for p != nil && isClaude(p.Name) && len(loc.Claudes) < 16 {
		loc.Claudes = append(loc.Claudes, p)
		p = t.parent(p)
	}
	loc.Top = loc.Claudes[len(loc.Claudes)-1]
	return loc, nil
}

// ownerFromSession (Linux): the terminal's first process is the session
// leader. The top Claude must be the leader or its child.
func ownerFromSession(t *Table, loc *Located) error {
	top := loc.Top
	switch {
	case top.SID <= 0:
		return errNotTopLevel
	case top.PID == top.SID:
		loc.Owner = top
	case top.PPID == top.SID && t.Procs[top.SID] != nil:
		loc.Owner = t.Procs[top.SID]
	default:
		return errNotTopLevel
	}
	return nil
}

// ownerFromConsole (Windows): Windows has no session leaders, so the
// terminal's first process is found from the processes attached to the top
// Claude's console. Walking up from Claude while the parent is still on that
// console ends at the first process, which owns the report; any wrapper in
// between (such as a terminal's resume launcher) is passed over.
//
// A nested Claude (claude -p run by a tool) is on the hidden console of
// Claude's tool shell: that console has no window, and its first process is
// a child of Claude. Either one rejects it.
func ownerFromConsole(t *Table, loc *Located, console []int, hasWindow bool) error {
	if !hasWindow {
		return errNotTopLevel
	}
	on := make(map[int]bool, len(console))
	for _, pid := range console {
		on[pid] = true
	}
	p := loc.Top
	if !on[p.PID] {
		return errNotTopLevel
	}
	for i := 0; i < 32; i++ {
		q := t.parent(p)
		if q == nil || !on[q.PID] {
			break
		}
		p = q
	}
	if q := t.parent(p); q != nil && isClaude(q.Name) {
		return errNotTopLevel
	}
	loc.Owner = p
	return nil
}

// programPath picks argv[0] for the resume command.
//
// Windows: an absolute path still named claude.exe that exists, from the
// command line first (auto-updaters rename the running image to .bak), then
// from the image path; otherwise plain claude.exe.
// Linux: the command line's first argument if absolute, otherwise claude.
func programPath(goos, cmdArg0, imagePath string, exists func(string) bool) string {
	if goos != "windows" {
		if isAbsPath(cmdArg0) {
			return cmdArg0
		}
		return "claude"
	}
	for _, c := range []string{cmdArg0, imagePath} {
		if isAbsPath(c) && strings.EqualFold(winBase(c), "claude.exe") && exists(c) {
			return c
		}
	}
	return "claude.exe"
}

func winBase(p string) string {
	p = strings.ReplaceAll(p, `\`, "/")
	return filepath.Base(p)
}
