package main

import "strings"

// The options carried from the top Claude's command line into the resume
// command, by how many words follow them. Only options that shape the
// session (model, settings, permissions, tools, folders) are listed.
//
// An option not listed here is dropped, with no attempt to find its value:
// the words after it are skipped like prompt words. So a stale list only
// drops an option, which is what happened before options were carried at
// all. Session-picking options (--resume, --continue, --session-id,
// --fork-session) and --worktree must never be added: the hook adds its own
// --resume, and the reported folder already points into any worktree.
var (
	// Options that never take a value.
	carryFlag = set("--dangerously-skip-permissions", "--allow-dangerously-skip-permissions",
		"--strict-mcp-config", "--bare", "--safe-mode", "--restricted", "--disable-slash-commands",
		"--chrome", "--no-chrome", "--ide", "--verbose")
	// Options that take exactly one value, as "--opt=v" or "--opt v".
	carryOne = set("--model", "--fallback-model", "--effort", "--permission-mode", "--settings",
		"--setting-sources", "--agent", "--agents", "--plugin-dir", "--name", "-n")
	// Options that take every following word up to the next option
	// (commander's variadic options), as Claude parses them.
	carryMany = set("--add-dir", "--mcp-config", "--tools", "--allowedTools", "--allowed-tools",
		"--disallowedTools", "--disallowed-tools")
	// Options that make the session non-interactive or leave no transcript.
	noReport = set("-p", "--print", "--no-session-persistence")
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// carriedArgs returns the allowlisted options from the top Claude's
// arguments (without the program), in order and with their values. ok is
// false when the session must not be reported (print mode, no persistence).
func carriedArgs(args []string) (out []string, ok bool) {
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
		case noReport[name]:
			return nil, false
		case carryFlag[name] && !hasEq:
			out = append(out, a)
		case carryOne[name] && hasEq:
			out = append(out, a)
		case carryOne[name] && i+1 < len(args):
			// A required value is the next word even if it starts with a dash.
			out = append(out, a, args[i+1])
			i++
		case carryMany[name]:
			out = append(out, a)
			for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
				i++
				out = append(out, args[i])
			}
		}
	}
	return out, true
}
