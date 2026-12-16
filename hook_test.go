package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strings"
	"testing"
)

const sid = "0b6f1c1e-9a43-4f7e-8d2a-3f0c5b7e9d11"

func TestResumable(t *testing.T) {
	cases := []struct {
		in   []string
		want bool
	}{
		{nil, true},
		{[]string{"fix the bug"}, true},
		{[]string{"--model", "opus", "-n", "slug", "-c"}, true},
		{[]string{"-p", "hi"}, false},
		{[]string{"--model", "x", "--print"}, false},
		{[]string{"--print=true"}, false},
		{[]string{"--no-session-persistence"}, false},
		{[]string{"--", "-p"}, true},
	}
	for _, c := range cases {
		if got := resumable(c.in); got != c.want {
			t.Errorf("resumable(%q) = %v, want %v", c.in, got, c.want)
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
	if _, err := reportSeq("short", 1, 1, []string{"claude"}, ""); err == nil {
		t.Error("bad token accepted")
	}
	if _, err := reportSeq(tok, 1, 1, []string{"claude", strings.Repeat("x", 2000)}, ""); err == nil {
		t.Error("oversize accepted")
	}
}

// winTable builds a fake Windows table from rows of pid, ppid, name, args.
type row struct {
	pid, ppid int
	name      string
	args      []string
}

func winTable(rows ...row) *Table {
	t := &Table{Procs: map[int]*Proc{}}
	args := map[int][]string{}
	for _, r := range rows {
		t.Procs[r.pid] = &Proc{PID: r.pid, PPID: r.ppid, Name: r.name}
		args[r.pid] = r.args
	}
	t.Args = func(pid int) ([]string, error) { return args[pid], nil }
	return t
}

var (
	holder = row{1, 0, "herdr-core.exe", []string{"herdr-core.exe", "hold", "--socket", "x"}}
	hook   = func(pid, ppid int) []row {
		return []row{{pid, pid + 1, "claude-resume-hook.exe", nil}, {pid + 1, ppid, "bash.exe", nil}}
	}
)

func TestLocateWindows(t *testing.T) {
	t.Run("shell owner", func(t *testing.T) {
		tb := winTable(append([]row{holder, {2, 1, "powershell.exe", nil}, {3, 2, "claude.exe", []string{"claude"}}}, hook(10, 3)...)...)
		loc, err := locate(tb, 10, "windows")
		if err != nil || loc.Owner.PID != 2 || loc.Top.PID != 3 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("claude first process", func(t *testing.T) {
		tb := winTable(append([]row{holder, {3, 1, "Claude.EXE", nil}}, hook(10, 3)...)...)
		loc, err := locate(tb, 10, "windows")
		if err != nil || loc.Owner.PID != 3 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("stacked claude", func(t *testing.T) {
		tb := winTable(append([]row{holder, {2, 1, "pwsh.exe", nil}, {3, 2, "claude.exe", nil}, {4, 3, "claude.exe", nil}}, hook(10, 4)...)...)
		loc, err := locate(tb, 10, "windows")
		if err != nil || loc.Owner.PID != 2 || loc.Top.PID != 3 || loc.Claudes[0].PID != 4 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("restored terminal launcher skipped", func(t *testing.T) {
		tb := winTable(append([]row{holder, {2, 1, "powershell.exe", nil},
			{5, 2, "herdr-core.exe", []string{"herdr-core.exe", "__resume", `C:\r.json`}},
			{3, 5, "claude.exe", nil}}, hook(10, 3)...)...)
		loc, err := locate(tb, 10, "windows")
		if err != nil || loc.Owner.PID != 2 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("nested claude -p ignored", func(t *testing.T) {
		tb := winTable(append([]row{holder, {2, 1, "powershell.exe", nil}, {3, 2, "claude.exe", nil},
			{6, 3, "cmd.exe", nil}, {7, 6, "powershell.exe", nil}, {8, 7, "claude.exe", nil}}, hook(10, 8)...)...)
		if _, err := locate(tb, 10, "windows"); err == nil {
			t.Fatal("nested claude accepted")
		}
	})
	t.Run("outside herdr", func(t *testing.T) {
		tb := winTable(append([]row{{2, 0, "explorer.exe", nil}, {3, 2, "claude.exe", nil}}, hook(10, 3)...)...)
		if _, err := locate(tb, 10, "windows"); err == nil {
			t.Fatal("accepted outside herdr")
		}
	})
	t.Run("no claude", func(t *testing.T) {
		tb := winTable(append([]row{holder, {2, 1, "powershell.exe", nil}}, hook(10, 2)...)...)
		if _, err := locate(tb, 10, "windows"); err == nil {
			t.Fatal("accepted without claude")
		}
	})
}

func TestLocateLinux(t *testing.T) {
	mk := func(procs ...*Proc) *Table {
		tb := &Table{Procs: map[int]*Proc{}}
		for _, p := range procs {
			tb.Procs[p.PID] = p
		}
		return tb
	}
	hookP := func(ppid, sid int) []*Proc {
		return []*Proc{{PID: 10, PPID: 11, SID: sid, Name: "claude-resume-h"}, {PID: 11, PPID: ppid, SID: sid, Name: "sh"}}
	}
	t.Run("shell leader", func(t *testing.T) {
		tb := mk(append([]*Proc{{PID: 2, PPID: 1, SID: 2, Name: "bash"}, {PID: 3, PPID: 2, SID: 2, Name: "claude"}}, hookP(3, 2)...)...)
		loc, err := locate(tb, 10, "linux")
		if err != nil || loc.Owner.PID != 2 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("claude leader", func(t *testing.T) {
		tb := mk(append([]*Proc{{PID: 3, PPID: 1, SID: 3, Name: "claude"}}, hookP(3, 3)...)...)
		loc, err := locate(tb, 10, "linux")
		if err != nil || loc.Owner.PID != 3 {
			t.Fatalf("loc=%+v err=%v", loc, err)
		}
	})
	t.Run("nested", func(t *testing.T) {
		tb := mk(append([]*Proc{{PID: 2, PPID: 1, SID: 2, Name: "bash"}, {PID: 3, PPID: 2, SID: 2, Name: "claude"},
			{PID: 4, PPID: 3, SID: 2, Name: "bash"}, {PID: 5, PPID: 4, SID: 2, Name: "claude"}}, hookP(5, 2)...)...)
		if _, err := locate(tb, 10, "linux"); err == nil {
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
