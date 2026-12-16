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

// Windows has no session leaders, so the terminal's first process is found
// through herdr-core's process layout: its holder (`herdr-core hold`) is the
// parent of every terminal's first process, and restored terminals add a
// launcher (`herdr-core __resume`). Other OSC 7577 terminals on Windows are
// not recognized yet.
func isHerdrCore(name string) bool {
	n := strings.ToLower(name)
	return n == "herdr-core" || n == "herdr-core.exe"
}

// firstArg returns the first argument after the program name.
func (t *Table) firstArg(p *Proc) string {
	a := t.argsOf(p.PID)
	if len(a) < 2 {
		return ""
	}
	return a[1]
}

func (t *Table) isHolder(p *Proc) bool {
	return p != nil && isHerdrCore(p.Name) && t.firstArg(p) == "hold"
}
func (t *Table) isLauncher(p *Proc) bool {
	return p != nil && isHerdrCore(p.Name) && t.firstArg(p) == "__resume"
}

func (t *Table) parent(p *Proc) *Proc {
	if p == nil || p.PPID == p.PID {
		return nil
	}
	return t.Procs[p.PPID]
}

// parentSkippingLaunchers walks up past herdr-core __resume launchers.
func (t *Table) parentSkippingLaunchers(p *Proc) *Proc {
	q := t.parent(p)
	for i := 0; q != nil && t.isLauncher(q) && i < 8; i++ {
		q = t.parent(q)
	}
	return q
}

// locate walks up from self and finds the Claude this hook belongs to and
// the report's owner. goos selects the rules for "first process of the
// terminal".
func locate(t *Table, self int, goos string) (*Located, error) {
	p := t.Procs[self]
	if p == nil {
		return nil, errors.New("own process not in table")
	}
	// Skip non-Claude processes (the hook, the shell that started it).
	for i := 0; p != nil && !isClaude(p.Name); i++ {
		if i > 16 || t.isHolder(p) {
			return nil, errors.New("no claude ancestor")
		}
		p = t.parent(p)
	}
	if p == nil {
		return nil, errors.New("no claude ancestor")
	}
	// Collect the first unbroken run of Claude processes.
	loc := &Located{}
	for p != nil && isClaude(p.Name) && len(loc.Claudes) < 16 {
		loc.Claudes = append(loc.Claudes, p)
		p = t.parent(p)
	}
	loc.Top = loc.Claudes[len(loc.Claudes)-1]

	switch goos {
	case "windows":
		par := t.parentSkippingLaunchers(loc.Top)
		switch {
		case par == nil:
			return nil, errNotTopLevel
		case t.isHolder(par):
			loc.Owner = loc.Top
		case t.isHolder(t.parentSkippingLaunchers(par)):
			loc.Owner = par
		default:
			return nil, errNotTopLevel
		}
	default: // linux: the session leader is the terminal's first process
		top := loc.Top
		if top.SID <= 0 {
			return nil, errNotTopLevel
		}
		switch {
		case top.PID == top.SID:
			loc.Owner = top
		case top.PPID == top.SID && t.Procs[top.SID] != nil:
			loc.Owner = t.Procs[top.SID]
		default:
			return nil, errNotTopLevel
		}
	}
	return loc, nil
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
