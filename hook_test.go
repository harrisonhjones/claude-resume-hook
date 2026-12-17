package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const sid = "0b6f1c1e-9a43-4f7e-8d2a-3f0c5b7e9d11"

func TestCarriedArgs(t *testing.T) {
	no := []string(nil)
	cases := []struct {
		in     []string
		want   []string
		report bool
	}{
		{nil, no, true},
		{[]string{"fix the bug"}, no, true},
		// Both value forms; session pickers dropped with their values.
		{[]string{"--model", "opus", "-n", "slug", "-c"}, []string{"--model", "opus", "-n", "slug"}, true},
		{[]string{"--model=opus", "--settings=s.json", "hi"}, []string{"--model=opus", "--settings=s.json"}, true},
		{[]string{"--resume", sid, "--session-id", sid, "--fork-session", "--worktree", "w"}, no, true},
		{[]string{"-r", "--continue", "--from-pr=3", "--effort", "high"}, []string{"--effort", "high"}, true},
		// Unlisted options are dropped and their values skipped as prompt words.
		{[]string{"--append-system-prompt", "be terse", "--model", "x"}, []string{"--model", "x"}, true},
		{[]string{"--brand-new-flag=1", "--verbose"}, []string{"--verbose"}, true},
		// Variadic options take words up to the next option.
		{[]string{"--add-dir", "a", "b", "--ide", "c"}, []string{"--add-dir", "a", "b", "--ide"}, true},
		{[]string{"--mcp-config=m.json", "n.json"}, []string{"--mcp-config=m.json", "n.json"}, true},
		// A required value may start with a dash.
		{[]string{"--name", "-x", "--dangerously-skip-permissions"}, []string{"--name", "-x", "--dangerously-skip-permissions"}, true},
		// A flag given a value isn't carried; a dangling value option isn't either.
		{[]string{"--verbose=true", "--model"}, no, true},
		{[]string{"--", "--model", "x"}, no, true},
		{[]string{"-p", "hi"}, nil, false},
		{[]string{"--model", "x", "--print"}, nil, false},
		{[]string{"--print=true"}, nil, false},
		{[]string{"--no-session-persistence"}, nil, false},
		{[]string{"--", "-p"}, no, true},
	}
	for _, c := range cases {
		got, _, ok := defaultOptions().carriedArgs(c.in)
		if ok != c.report || strings.Join(got, "\x00") != strings.Join(c.want, "\x00") {
			t.Errorf("carriedArgs(%q) = %q, %v; want %q, %v", c.in, got, ok, c.want, c.report)
		}
	}
}

func TestCarriedArgsDropped(t *testing.T) {
	// Unknown options, and a flag given a value, are reported by name only (a
	// value may be a secret). Session pickers are expected drops: not reported.
	_, dropped, _ := defaultOptions().carriedArgs([]string{
		"--new-flag", "v", "--api-key=secret", "--resume", sid, "-c", "--model", "x", "--verbose=true", "prompt"})
	if got, want := strings.Join(dropped, ","), "--new-flag,--api-key,--verbose"; got != want {
		t.Errorf("dropped = %q, want %q", got, want)
	}
}

func TestLoadOptions(t *testing.T) {
	dir := t.TempDir()
	write := func(s string) string {
		p := filepath.Join(dir, "options.json")
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}

	// Missing file: the defaults, no warnings.
	o, warn := loadOptions(filepath.Join(dir, "missing.json"))
	if len(warn) != 0 || !o.One["--model"] {
		t.Fatalf("missing file: warn=%q", warn)
	}

	// Add, remove, and move between lists; refusals come back as warnings.
	o, warn = loadOptions(write("\xef\xbb\xbf" + `{
		"add": {"flag": ["--name", "--brand-new"], "many": ["--files"], "one": ["--resume", "bad name", "--x=1"], "noReport": ["--headless"]},
		"remove": {"one": ["--model"], "noReport": ["-p"]}
	}`))
	if !o.Flag["--name"] || o.One["--name"] || !o.Flag["--brand-new"] || !o.Many["--files"] {
		t.Error("additions not applied")
	}
	if o.One["--model"] || !o.NoReport["-p"] || !o.NoReport["--headless"] || o.One["--resume"] {
		t.Error("removals or refusals not applied")
	}
	if len(warn) != 4 {
		t.Errorf("want 4 warnings (--resume, bad name, --x=1, -p), got %q", warn)
	}
	if args, _, ok := o.carriedArgs([]string{"--name", "--model", "m", "--files", "a", "b"}); !ok ||
		strings.Join(args, " ") != "--name --files a b" {
		t.Errorf("carried with options.json = %q", args)
	}
	if _, _, ok := o.carriedArgs([]string{"--headless"}); ok {
		t.Error("added noReport entry still reported")
	}

	// Invalid files leave the defaults and say why.
	for _, bad := range []string{`{"add": {"flg": ["--x"]}}`, `{"add": `, `{} {}`, `[]`} {
		o, warn = loadOptions(write(bad))
		if len(warn) != 1 || !o.One["--model"] || o.Flag["--x"] {
			t.Errorf("%s: warn=%q", bad, warn)
		}
	}
}

const tok = "abcdefghijklmnopqrstuvwxyz012345"

func TestReportSeq(t *testing.T) {
	seq, err := reportSeq(tok, 42, 1700000000, []string{`C:\x\claude.exe`, "--resume", sid}, `C:\proj`)
	if err != nil {
		t.Fatal(err)
	}
	b64 := func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) }
	body := "pid=42:time=1700000000:argv=" + b64(`C:\x\claude.exe`) + "," + b64("--resume") + "," + b64(sid) + ":cwd=" + b64(`C:\proj`)
	sum := sha256.Sum256([]byte(body + ":" + tok))
	want := "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"
	if seq != want {
		t.Fatalf("got  %q\nwant %q", seq, want)
	}
}

func TestClearSeq(t *testing.T) {
	seq, err := clearSeq(tok, 7, 5)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("pid=7:time=5:clear=1:" + tok))
	if want := "\x1b]7577;pid=7:time=5:clear=1:mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"; seq != want {
		t.Fatalf("got %q", seq)
	}
}

func TestReportSeqRejects(t *testing.T) {
	if _, err := reportSeq(tok, 1, 1, []string{"rel/claude"}, ""); err == nil {
		t.Error("relative argv0 accepted")
	}
	if _, err := reportSeq(tok, 1, 1, []string{"claude", "a\nb"}, ""); err == nil {
		t.Error("control char accepted")
	}
	if _, err := reportSeq(tok, 1, 1, []string{"claude"}, "relative"); err == nil {
		t.Error("relative cwd accepted")
	}
	if _, err := reportSeq("tok\nen", 1, 1, []string{"claude"}, ""); err == nil {
		t.Error("token with control char accepted")
	}
	if _, err := reportSeq(tok, 1, 1, []string{"claude", strings.Repeat("x", 2000)}, ""); err == nil {
		t.Error("oversize accepted")
	}
}

// table builds a fake process table from rows of pid, ppid, sid, name.
type row struct {
	pid, ppid, sid int
	name           string
}

func table(rows ...row) *Table {
	t := &Table{Procs: map[int]*Proc{}}
	for _, r := range rows {
		t.Procs[r.pid] = &Proc{PID: r.pid, PPID: r.ppid, SID: r.sid, Name: r.name}
	}
	return t
}

// hookRows: the hook (pid 10) under a shell (11) started by Claude pid ppid.
func hookRows(ppid, sid int) []row {
	return []row{{10, 11, sid, "claude-resume-hook.exe"}, {11, ppid, sid, "bash.exe"}}
}

func TestFindClaudes(t *testing.T) {
	tb := table(append([]row{{1, 0, 0, "terminal.exe"}, {2, 1, 0, "pwsh.exe"}, {3, 2, 0, "claude.exe"}, {4, 3, 0, "Claude.EXE"}}, hookRows(4, 0)...)...)
	loc, err := findClaudes(tb, 10)
	if err != nil || loc.Top.PID != 3 || loc.Claudes[0].PID != 4 || len(loc.Claudes) != 2 {
		t.Fatalf("loc=%+v err=%v", loc, err)
	}
	if _, err := findClaudes(table(append([]row{{2, 0, 0, "pwsh.exe"}}, hookRows(2, 0)...)...), 10); err == nil {
		t.Fatal("found claude where there is none")
	}
}

// Windows layouts below are the ones measured on a herdr-core terminal:
// holder (no console) -> shell -> [resume launcher] -> claude, with Claude's
// tool shells on a hidden console of their own.
func TestOwnerFromConsole(t *testing.T) {
	base := []row{{1, 0, 0, "holder.exe"}, {2, 1, 0, "powershell.exe"}}
	run := func(rows []row, console []int, window bool) (*Located, error) {
		tb := table(append(append(append([]row{}, base...), rows...), hookRows(rows[len(rows)-1].pid, 0)...)...)
		loc, err := findClaudes(tb, 10)
		if err != nil {
			return nil, err
		}
		return loc, ownerFromConsole(tb, loc, console, window)
	}
	t.Run("shell owner", func(t *testing.T) {
		loc, err := run([]row{{3, 2, 0, "claude.exe"}}, []int{2, 3, 10}, true)
		if err != nil || loc.Owner.PID != 2 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("launcher passed over", func(t *testing.T) {
		loc, err := run([]row{{5, 2, 0, "herdr-core.exe"}, {3, 5, 0, "claude.exe"}}, []int{2, 5, 3}, true)
		if err != nil || loc.Owner.PID != 2 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("claude first process", func(t *testing.T) {
		loc, err := run([]row{{3, 1, 0, "claude.exe"}}, []int{3}, true)
		if err != nil || loc.Owner.PID != 3 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("parent off the console stops the walk", func(t *testing.T) {
		// The holder isn't attached, so the shell is the first process even
		// though the holder is its parent.
		loc, err := run([]row{{3, 2, 0, "claude.exe"}}, []int{3, 2}, true)
		if err != nil || loc.Owner.PID != 2 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("nested claude -p on hidden tool console", func(t *testing.T) {
		rows := []row{{3, 2, 0, "claude.exe"}, {6, 3, 0, "cmd.exe"}, {7, 6, 0, "powershell.exe"}, {8, 7, 0, "claude.exe"}}
		if _, err := run(rows, []int{6, 7, 8}, false); err == nil {
			t.Fatal("hidden console accepted")
		}
		// Even if the tool console had a window, its first process is a
		// child of Claude.
		if _, err := run(rows, []int{6, 7, 8}, true); err == nil {
			t.Fatal("tool console accepted")
		}
	})
	t.Run("claude not on the console", func(t *testing.T) {
		if _, err := run([]row{{3, 2, 0, "claude.exe"}}, []int{2}, true); err == nil {
			t.Fatal("accepted")
		}
	})
}

func TestOwnerFromSession(t *testing.T) {
	run := func(rows []row, sid int) (*Located, error) {
		tb := table(append(rows, hookRows(rows[len(rows)-1].pid, sid)...)...)
		loc, err := findClaudes(tb, 10)
		if err != nil {
			return nil, err
		}
		return loc, ownerFromSession(tb, loc)
	}
	t.Run("shell leader", func(t *testing.T) {
		loc, err := run([]row{{2, 1, 2, "bash"}, {3, 2, 2, "claude"}}, 2)
		if err != nil || loc.Owner.PID != 2 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("claude leader", func(t *testing.T) {
		loc, err := run([]row{{3, 1, 3, "claude"}}, 3)
		if err != nil || loc.Owner.PID != 3 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("nested", func(t *testing.T) {
		if _, err := run([]row{{2, 1, 2, "bash"}, {3, 2, 2, "claude"}, {4, 3, 2, "bash"}, {5, 4, 2, "claude"}}, 2); err == nil {
			t.Fatal("nested accepted")
		}
	})
}

func TestProgramPath(t *testing.T) {
	exists := func(m ...string) func(string) bool {
		return func(p string) bool {
			for _, x := range m {
				if x == p {
					return true
				}
			}
			return false
		}
	}
	link := `C:\Users\u\AppData\Local\Microsoft\WinGet\Links\claude.exe`
	bak := `C:\Users\u\.local\bin\claude.exe.bak`
	if got := programPath("windows", link, bak, exists(link)); got != link {
		t.Errorf("cmdline arg0: got %q", got)
	}
	if got := programPath("windows", "claude", `C:\b\claude.exe`, exists(`C:\b\claude.exe`)); got != `C:\b\claude.exe` {
		t.Errorf("image fallback: got %q", got)
	}
	if got := programPath("windows", "claude", bak, exists(bak)); got != "claude.exe" {
		t.Errorf(".bak not rejected: got %q", got)
	}
	if got := programPath("windows", link, "", exists()); got != "claude.exe" {
		t.Errorf("missing file: got %q", got)
	}
	if got := programPath("linux", "/usr/bin/claude", "", nil); got != "/usr/bin/claude" {
		t.Errorf("linux abs: got %q", got)
	}
	if got := programPath("linux", "claude", "", nil); got != "claude" {
		t.Errorf("linux bare: got %q", got)
	}
}

func TestDeliberateEnd(t *testing.T) {
	for reason, want := range map[string]bool{
		"prompt_input_exit": true, "logout": true,
		"clear": false, "other": false, "": false,
	} {
		if deliberateEnd[reason] != want {
			t.Errorf("deliberateEnd[%q] = %v, want %v", reason, !want, want)
		}
	}
}

func TestValidToken(t *testing.T) {
	for tk, want := range map[string]bool{
		tok: true, "short": true, "a.b+c/d=": true, strings.Repeat("x", 100): true,
		"": false, "a\x1bb": false, "a\x7f": false,
	} {
		if got := validToken(tk); got != want {
			t.Errorf("validToken(%q) = %v, want %v", tk, got, want)
		}
	}
}

func TestHasControls(t *testing.T) {
	for s, want := range map[string]bool{
		`C:\proj`: false, "héllo ✋": false, "Â": false,
		"a\tb": true, "a\x7f": true, "a\u0085": true, "a\u009b": true, "a\xffb": true,
	} {
		if got := hasControls(s); got != want {
			t.Errorf("hasControls(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestHideToken(t *testing.T) {
	if err := hideToken(""); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "env.sh")
	if err := os.WriteFile(p, []byte("export A=1"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := hideToken(p); err != nil {
		t.Fatal(err)
	}
	b, _ := os.ReadFile(p)
	if want := "export A=1\nunset OSC7577_TOKEN\n"; string(b) != want {
		t.Fatalf("env file = %q, want %q", b, want)
	}
}
