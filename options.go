package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
)

// options.json holds a user's changes to the built-in allowlist (argv.go),
// so a Claude update that adds or removes an option needs no new release:
//
//	{
//	  "add":    { "flag": ["--new-flag"], "one": ["--new-value-opt"], "many": [], "noReport": [] },
//	  "remove": { "one": ["--name", "-n"] }
//	}
//
// It's read on every start event. Removals apply first, then additions;
// adding a name to one list takes it out of the others. Built-in noReport
// entries can't be removed, and session-picking options (neverCarry) can't
// be added to a carry list. A missing file changes nothing; an unreadable
// or invalid one leaves the built-in lists. Problems are logged, never fatal.
type optionLists struct {
	Flag     []string `json:"flag"`
	One      []string `json:"one"`
	Many     []string `json:"many"`
	NoReport []string `json:"noReport"`
}

type optionsFile struct {
	Add    optionLists `json:"add"`
	Remove optionLists `json:"remove"`
}

// optionsPath: %LOCALAPPDATA%\claude-resume-hook\options.json on Windows,
// $XDG_CONFIG_HOME/claude-resume-hook/options.json (or ~/.config/...)
// elsewhere. CLAUDE_RESUME_HOOK_OPTIONS overrides it.
func optionsPath() string {
	if p := os.Getenv("CLAUDE_RESUME_HOOK_OPTIONS"); p != "" {
		return p
	}
	var base string
	if runtime.GOOS == "windows" {
		base = os.Getenv("LOCALAPPDATA")
	} else if base = os.Getenv("XDG_CONFIG_HOME"); base == "" {
		if h, err := os.UserHomeDir(); err == nil {
			base = filepath.Join(h, ".config")
		}
	}
	if base == "" {
		return ""
	}
	return filepath.Join(base, "claude-resume-hook", "options.json")
}

// loadOptions returns the built-in lists with path's changes applied, and a
// warning for each problem.
func loadOptions(path string) (*optionSet, []string) {
	o := defaultOptions()
	if path == "" {
		return o, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return o, nil
	}
	if err == nil {
		var f optionsFile
		dec := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf"))))
		dec.DisallowUnknownFields()
		if err = dec.Decode(&f); err == nil {
			if _, extra := dec.Token(); extra != io.EOF {
				err = errors.New("unexpected data after the JSON object")
			}
		}
		if err == nil {
			return o, o.apply(f)
		}
	}
	return o, []string{fmt.Sprintf("%s: %v; using the built-in lists", path, err)}
}

var optionNameRE = regexp.MustCompile(`^--?[A-Za-z0-9][A-Za-z0-9-]*$`)

func (o *optionSet) apply(f optionsFile) (warn []string) {
	type list struct {
		name        string
		m           map[string]bool
		add, remove []string
	}
	lists := []list{
		{"flag", o.Flag, f.Add.Flag, f.Remove.Flag},
		{"one", o.One, f.Add.One, f.Remove.One},
		{"many", o.Many, f.Add.Many, f.Remove.Many},
		{"noReport", o.NoReport, f.Add.NoReport, f.Remove.NoReport},
	}
	for _, l := range lists {
		for _, n := range l.remove {
			if l.name == "noReport" && l.m[n] {
				warn = append(warn, fmt.Sprintf("remove.noReport %q: built-in entries can't be removed", n))
				continue
			}
			delete(l.m, n)
		}
	}
	for _, l := range lists {
		for _, n := range l.add {
			switch {
			case !optionNameRE.MatchString(n):
				warn = append(warn, fmt.Sprintf("add.%s %q: not an option name (like --model or -n, without a value)", l.name, n))
			case l.name != "noReport" && neverCarry[n]:
				warn = append(warn, fmt.Sprintf("add.%s %q: picks a session or worktree, so it's never carried", l.name, n))
			default:
				for _, other := range lists {
					delete(other.m, n)
				}
				l.m[n] = true
			}
		}
	}
	return warn
}

// printOptions writes the lists in effect, for `claude-resume-hook options`.
func printOptions(w io.Writer) {
	path := optionsPath()
	o, warn := loadOptions(path)
	fmt.Fprintf(w, "options file: %s\n", path)
	for _, s := range warn {
		fmt.Fprintf(w, "warning: %s\n", s)
	}
	keys := func(m map[string]bool) []string {
		out := make([]string, 0, len(m))
		for k := range m {
			out = append(out, k)
		}
		slices.Sort(out)
		return out
	}
	b, _ := json.MarshalIndent(optionLists{keys(o.Flag), keys(o.One), keys(o.Many), keys(o.NoReport)}, "", "  ")
	fmt.Fprintf(w, "%s\n", b)
}
