package main

import (
	"errors"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestPickToken(t *testing.T) {
	called := false
	owner := func(tok string, err error) func() (string, error) {
		return func() (string, error) { called = true; return tok, err }
	}
	// The hook's own token wins and the owner isn't read.
	tk, src, err := pickToken(tok, owner("other", nil))
	if tk != tok || src != srcOwn || err != nil || called {
		t.Errorf("own: %q %q %v called=%v", tk, src, err, called)
	}
	// Empty own token: use the owner's.
	tk, src, err = pickToken("", owner(tok, nil))
	if tk != tok || src != srcOwner || err != nil || !called {
		t.Errorf("owner: %q %q %v", tk, src, err)
	}
	// Owner holds nothing: an empty token comes back (validToken rejects it).
	if tk, _, err = pickToken("", owner("", nil)); tk != "" || err != nil || validToken(tk) {
		t.Errorf("empty owner: %q %v", tk, err)
	}
	// Owner unreadable: an error that doesn't hide the cause.
	boom := errors.New("access denied")
	if _, _, err = pickToken("", owner("", boom)); !errors.Is(err, boom) {
		t.Errorf("error not wrapped: %v", err)
	}
}

func TestLookupEntries(t *testing.T) {
	e := []string{"=C:=C:\\x", "PATH=a=b", "OSC7577_TOKEN=" + tok, "EMPTY=", "noequals"}
	for _, c := range []struct {
		name string
		fold bool
		want string
		ok   bool
	}{
		{"OSC7577_TOKEN", false, tok, true},
		{"osc7577_token", false, "", false},
		{"osc7577_token", true, tok, true}, // Windows
		{"PATH", false, "a=b", true},       // value keeps later '='
		{"EMPTY", false, "", true},
		{"C:", true, "", false}, // "=C:=..." entries aren't variables
		{"noequals", false, "", false},
		{"MISSING", true, "", false},
	} {
		if v, ok := lookupEntries(e, c.name, c.fold); v != c.want || ok != c.ok {
			t.Errorf("lookup(%q, fold=%v) = %q, %v; want %q, %v", c.name, c.fold, v, ok, c.want, c.ok)
		}
	}
	// First match wins.
	if v, _ := lookupEntries([]string{"A=1", "A=2"}, "A", false); v != "1" {
		t.Errorf("first match: %q", v)
	}
}

func utf16Block(entries ...string) []uint16 {
	var u []uint16
	for _, e := range entries {
		u = append(u, utf16.Encode([]rune(e))...)
		u = append(u, 0)
	}
	return append(u, 0)
}

func TestParseEnvBlock(t *testing.T) {
	got := parseEnvBlock(append(utf16Block("A=1", "=C:=C:\\", "OSC7577_TOKEN=ünï✓"), 'j', 'u', 'n', 'k')) // junk after the double NUL
	if want := "A=1|=C:=C:\\|OSC7577_TOKEN=ünï✓"; strings.Join(got, "|") != want {
		t.Errorf("got %q", got)
	}
	if got := parseEnvBlock(utf16Block()); len(got) != 0 {
		t.Errorf("empty block: %q", got)
	}
	// Cut off before the terminator: the partial last entry is dropped.
	cut := utf16Block("A=1", "OSC7577_TOKEN=abcdef")
	if got := parseEnvBlock(cut[:len(cut)-4]); strings.Join(got, "|") != "A=1" {
		t.Errorf("truncated: %q", got)
	}
	// Surrogate pairs decode.
	if got := parseEnvBlock(utf16Block("X=😀")); len(got) != 1 || got[0] != "X=😀" {
		t.Errorf("surrogates: %q", got)
	}
}

func TestParseEnviron(t *testing.T) {
	got := parseEnviron([]byte("A=1\x00\x00OSC7577_TOKEN=" + tok + "\x00B=cut"))
	if want := "A=1|OSC7577_TOKEN=" + tok; strings.Join(got, "|") != want {
		t.Errorf("got %q", got)
	}
	if len(parseEnviron(nil)) != 0 {
		t.Error("nil input")
	}
}

// sleeper starts a process that lives until the test ends, with exactly the
// given extra environment entries on top of this process's own (minus any
// OSC7577_TOKEN).
func sleeper(t *testing.T, extra ...string) int {
	t.Helper()
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", "Start-Sleep 60")
	} else {
		cmd = exec.Command("sleep", "60")
	}
	for _, e := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(e), tokenEnv+"=") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, extra...)
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start helper process: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	// Start returns before a Linux exec has finished publishing the new
	// environment in /proc; a real owner has run for far longer than this.
	time.Sleep(300 * time.Millisecond)
	return cmd.Process.Pid
}

// Reads the token from another live process's real environment, on whichever
// OS the tests run on.
func TestOwnerEnvToken(t *testing.T) {
	if got, err := ownerEnvToken(sleeper(t, tokenEnv+"="+tok)); err != nil || got != tok {
		t.Errorf("with token: %q, %v", got, err)
	}
	if got, err := ownerEnvToken(sleeper(t, tokenEnv+"=")); err != nil || got != "" {
		t.Errorf("blank token: %q, %v", got, err)
	}
	if got, err := ownerEnvToken(sleeper(t)); err != nil || got != "" {
		t.Errorf("no token: %q, %v", got, err)
	}
	if _, err := ownerEnvToken(1 << 30); err == nil {
		t.Error("nonexistent pid read without error")
	}
}
