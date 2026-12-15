package main

import "strings"

// Flags that take exactly one value.
var oneValue = map[string]bool{
	"--model": true, "--settings": true, "--permission-mode": true,
	"--append-system-prompt": true, "--append-system-prompt-file": true,
	"--system-prompt": true, "--system-prompt-file": true,
	"--agent": true, "--agents": true, "--fallback-model": true,
	"--setting-sources": true, "--plugin-dir": true, "--plugin-url": true,
	"--permission-prompt-tool": true, "--permission-prompts": true,
	"--debug-file": true, "--name": true, "-n": true,
	"--remote-control-session-name-prefix": true,
	"--autocompact":                        true, "--effort": true, "--environment": true,
	"--input-format": true, "--output-format": true, "--json-schema": true,
	"--max-budget-usd": true, "--system-prompt-snapshot": true,
	"--session-id": true,
}

// Flags that take every following word up to the next flag (commander's
// variadic options), as Claude parses them.
var manyValues = map[string]bool{
	"--add-dir": true, "--allowed-tools": true, "--allowedTools": true,
	"--disallowed-tools": true, "--disallowedTools": true, "--betas": true,
	"--tools": true, "--mcp-config": true, "--file": true,
}

// Flags whose value is optional: they take the next word unless it starts
// with a dash.
var optionalValue = map[string]bool{
	"--resume": true, "-r": true, "--debug": true, "-d": true,
	"--remote-control": true, "--prompt-suggestions": true,
	"--worktree": true, "-w": true, "--cloud": true, "--from-pr": true,
	"--teleport": true,
}

// Flags dropped from the resume command, with any value they took. They pick
// a session or a different way of running it; the hook adds its own
// --resume, and the reported folder already points into any worktree.
var dropped = map[string]bool{
	"--continue": true, "-c": true, "--fork-session": true,
	"--session-id": true, "--resume": true, "-r": true,
	"--worktree": true, "-w": true, "--tmux": true, "--from-pr": true,
	"--teleport": true, "--cloud": true, "--bg": true, "--background": true,
	"--desktop": true,
}

// Flags that make the session non-resumable or non-interactive.
var noReport = map[string]bool{
	"--print": true, "-p": true, "--no-session-persistence": true,
}

// rebuildArgs turns the top Claude's arguments (without the program) into
// the arguments of a resume command. ok is false when the session must not
// be reported (print mode, no persistence).
func rebuildArgs(args []string, sessionID string) (out []string, ok bool) {
	out = []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			break // everything after is prompt text
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			continue // a bare word is the first prompt
		}
		name, _, hasEq := strings.Cut(a, "=")
		if noReport[name] {
			return nil, false
		}
		// Collect the flag and the words it consumes.
		group := []string{a}
		if !hasEq {
			switch {
			case oneValue[name]:
				if i+1 < len(args) {
					i++
					group = append(group, args[i])
				}
			case manyValues[name]:
				for i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					group = append(group, args[i])
				}
			case optionalValue[name]:
				if i+1 < len(args) && !strings.HasPrefix(args[i+1], "-") {
					i++
					group = append(group, args[i])
				}
			}
		}
		if dropped[name] {
			continue
		}
		out = append(out, group...)
	}
	return append(out, "--resume", sessionID), true
}
