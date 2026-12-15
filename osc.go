package main

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"strconv"
	"strings"
)

// Limits and validation rules herdr-core applies to OSC 7577 reports.
const (
	maxSeqBytes = 2048
	maxArgv     = 64
)

var (
	tokenRE    = regexp.MustCompile(`^[A-Za-z0-9_-]{22,64}$`)
	controlsRE = regexp.MustCompile(`[\x00-\x1f\x7f]|\xc2[\x80-\x9f]`)
	winDriveRE = regexp.MustCompile(`^[A-Za-z]:[\\/]`)
)

func validToken(t string) bool { return tokenRE.MatchString(t) }

func hasControls(s string) bool { return controlsRE.MatchString(s) }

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
