package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// OSC 7577 limits and validation rules for reports.
const (
	maxSeqBytes = 2048
	maxArgv     = 64
)

var (
	// Go regexps match runes, so \x80-\x9f is U+0080–U+009F (C1 controls).
	controlsRE = regexp.MustCompile(`[\x00-\x1f\x7f-\x9f]`)
	winDriveRE = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

// validToken accepts any non-empty token without control characters. The
// spec's format (22–64 characters of [A-Za-z0-9_-]) binds the terminal that
// makes the token, not programs; the token only goes into the mac and is
// never sent, so a stricter check adds no safety and would stop every
// report if a terminal changed its format.
func validToken(t string) bool { return t != "" && !hasControls(t) }

// hasControls reports C0 or C1 control characters, or invalid UTF-8; a
// terminal rejects a report with either.
func hasControls(s string) bool { return !utf8.ValidString(s) || controlsRE.MatchString(s) }

// isAbsPath: POSIX root, drive letter plus separator, or UNC; no controls.
func isAbsPath(p string) bool {
	if p == "" || hasControls(p) {
		return false
	}
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) || winDriveRE.MatchString(p)
}

// validArgv0: an absolute path, or a bare command name.
func validArgv0(a string) bool {
	if a == "" || hasControls(a) {
		return false
	}
	return isAbsPath(a) || (!strings.ContainsAny(a, `/\`) && !strings.HasPrefix(a, "-"))
}

// reportSeq builds a signed report: resume owner pid with argv in cwd.
// cwd is left out when empty.
func reportSeq(token string, pid int, now int64, argv []string, cwd string) (string, error) {
	if len(argv) < 1 || len(argv) > maxArgv {
		return "", errors.New("argv must have 1 to 64 elements")
	}
	if !validArgv0(argv[0]) {
		return "", errors.New("argv[0] must be an absolute path or bare command")
	}
	enc := make([]string, len(argv))
	for i, a := range argv {
		if hasControls(a) {
			return "", errors.New("argv element " + strconv.Itoa(i) + " contains control characters")
		}
		enc[i] = base64.StdEncoding.EncodeToString([]byte(a))
	}
	body := header(pid, now) + ":argv=" + strings.Join(enc, ",")
	if cwd != "" {
		if !isAbsPath(cwd) {
			return "", errors.New("cwd must be absolute")
		}
		body += ":cwd=" + base64.StdEncoding.EncodeToString([]byte(cwd))
	}
	return finalize(body, token)
}

// clearSeq builds a signed clear for owner pid.
func clearSeq(token string, pid int, now int64) (string, error) {
	return finalize(header(pid, now)+":clear=1", token)
}

func header(pid int, now int64) string {
	return "pid=" + strconv.Itoa(pid) + ":time=" + strconv.FormatInt(now, 10)
}

func finalize(body, token string) (string, error) {
	if !validToken(token) {
		return "", errors.New("invalid OSC7577_TOKEN")
	}
	sum := sha256.Sum256([]byte(body + ":" + token))
	seq := "\x1b]7577;" + body + ":mac=" + hex.EncodeToString(sum[:]) + "\x1b\\"
	if len(seq) > maxSeqBytes {
		return "", errors.New("sequence exceeds 2048 bytes")
	}
	return seq, nil
}
