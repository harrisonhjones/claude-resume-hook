package main

import "strings"

// optionSet is the allowlist that decides which of the top Claude's start
// options go into the resume command, by how many words follow them.
//
// An option not listed is dropped, with no attempt to find its value: the
// words after it are skipped like prompt words. So a stale list only drops
// an option, and the hook logs which ones it dropped. Users can add and
// remove entries in options.json (options.go) without a new release.
type optionSet struct {
	Flag     map[string]bool // never take a value
	One      map[string]bool // take exactly one value, as "--opt=v" or "--opt v"
	Many     map[string]bool // take every following word up to the next option (commander's variadic options)
	NoReport map[string]bool // make the session non-interactive or leave no transcript: don't report
}

// defaultOptions lists the options that shape the session: model,
// permissions, settings, tools, and folders.
func defaultOptions() *optionSet {
	return &optionSet{
		Flag: set("--dangerously-skip-permissions", "--allow-dangerously-skip-permissions",
			"--strict-mcp-config", "--bare", "--safe-mode", "--restricted", "--disable-slash-commands",
			"--chrome", "--no-chrome", "--ide", "--verbose"),
		One: set("--model", "--fallback-model", "--effort", "--permission-mode", "--settings",
			"--setting-sources", "--agent", "--agents", "--plugin-dir", "--name", "-n"),
		Many: set("--add-dir", "--mcp-config", "--tools", "--allowedTools", "--allowed-tools",
			"--disallowedTools", "--disallowed-tools"),
		NoReport: set("-p", "--print", "--no-session-persistence"),
	}
}

// neverCarry are options that pick a session or a worktree. The hook adds
// its own --resume, and the reported folder already points into any
// worktree, so options.json can't add these to a carry list. Dropping them
// isn't logged: it's expected.
var neverCarry = set("--resume", "-r", "--continue", "-c", "--session-id", "--fork-session",
	"--worktree", "-w", "--from-pr", "--teleport", "--cloud")

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// carriedArgs returns the allowlisted options from the top Claude's
// arguments (without the program), in order and with their values, and the
// names of the options it dropped. ok is false when the session must not be
// reported (print mode, no persistence).
func (o *optionSet) carriedArgs(args []string) (out, dropped []string, ok bool) {
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break // everything after is prompt text
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue // a prompt word, or the value of an option that isn't carried
		}
		name, _, hasEq := strings.Cut(a, "=")
		switch {
		case o.NoReport[name]:
			return nil, nil, false
		case o.Flag[name] && !hasEq:
			out = append(out, a)
		case o.One[name] && hasEq:
			out = append(out, a)
		case o.One[name] && i+1 < len(args):
			// A required value is the next word even if it starts with a dash.
			out = append(out, a, args[i+1])
			i++
		case o.Many[name]:
			out = append(out, a)
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				out = append(out, args[i])
			}
		case !neverCarry[name]:
			// Only the name: a value after "=" may be a secret.
			dropped = append(dropped, name)
		}
	}
	return out, dropped, true
}
