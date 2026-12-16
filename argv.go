package main

import "strings"

// resumable reports whether the top Claude's arguments (without the
// program) describe a session worth reporting. Print mode isn't interactive,
// and a session without persistence has no transcript to resume.
//
// The resume command itself is always just `<claude> --resume <id>`: the
// user's original flags are not carried over. Carrying them would mean
// telling flag values apart from the prompt, which needs a copy of Claude's
// CLI definition that goes stale as the CLI changes.
func resumable(args []string) bool {
	for _, a := range args {
		if a == "--" {
			break // everything after is prompt text
		}
		name, _, _ := strings.Cut(a, "=")
		switch name {
		case "-p", "--print", "--no-session-persistence":
			return false
		}
	}
	return true
}
