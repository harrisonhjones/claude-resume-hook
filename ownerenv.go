package main

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf16"
)

const tokenEnv = "OSC7577_TOKEN"

// Where the signing token came from, for the log. Never the token itself.
const (
	srcOwn   = "own environment"
	srcOwner = "owner process environment"
)

// pickToken chooses the signing token. A non-empty token in the hook's own
// environment always wins (the default setup). When it is empty, the user has
// blanked it for Claude's tools with `"env": {"OSC7577_TOKEN": ""}` in
// settings.json, so the hook reads it from the owner process instead, which
// the terminal started before Claude could blank anything for it.
// fromOwner is only called in that case.
func pickToken(own string, fromOwner func() (string, error)) (token, source string, err error) {
	if own != "" {
		return own, srcOwn, nil
	}
	tok, err := fromOwner()
	if err != nil {
		return "", "", fmt.Errorf("read %s from owner process: %w", tokenEnv, err)
	}
	return tok, srcOwner, nil
}

// lookupEntries returns the value of name in "KEY=value" entries (the first
// match). Windows names are case-insensitive.
func lookupEntries(entries []string, name string, fold bool) (string, bool) {
	for _, e := range entries {
		k, v, ok := strings.Cut(e, "=")
		if !ok || k == "" { // Windows keeps entries like "=C:=C:\dir"; their key is empty here
			continue
		}
		if k == name || (fold && strings.EqualFold(k, name)) {
			return v, true
		}
	}
	return "", false
}

// parseEnvBlock splits a Windows environment block: UTF-16 "K=V" strings, each
// ended by NUL, the whole ended by an empty string (double NUL). A final
// entry with no NUL (a block cut off by a size limit) is dropped, since it
// could hold a cut-off token.
func parseEnvBlock(u []uint16) []string {
	var out []string
	start := 0
	for i, c := range u {
		if c != 0 {
			continue
		}
		if i == start {
			break // empty string: end of block
		}
		out = append(out, string(utf16.Decode(u[start:i])))
		start = i + 1
	}
	return out
}

// parseEnviron splits /proc/<pid>/environ: "K=V" strings each ended by NUL.
// A final entry with no NUL is dropped, as above.
func parseEnviron(b []byte) []string {
	var out []string
	for {
		i := bytes.IndexByte(b, 0)
		if i < 0 {
			return out
		}
		if i > 0 {
			out = append(out, string(b[:i]))
		}
		b = b[i+1:]
	}
}
