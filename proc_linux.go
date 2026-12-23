//go:build linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// findOwner: the terminal's first process is the session leader.
func findOwner(t *Table, loc *Located) error { return ownerFromSession(t, loc) }

// snapshot reads the process table once from /proc.
func snapshot() (*Table, error) {
	ents, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	t := &Table{Procs: map[int]*Proc{}, Args: cmdline}
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		if p := readStat(pid); p != nil {
			t.Procs[pid] = p
		}
	}
	return t, nil
}

// readStat parses /proc/<pid>/stat: pid (comm) state ppid pgrp session ...
func readStat(pid int) *Proc {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return nil
	}
	open, end := bytes.IndexByte(b, '('), bytes.LastIndexByte(b, ')')
	if open < 0 || end < open {
		return nil
	}
	f := strings.Fields(string(b[end+1:]))
	if len(f) < 4 {
		return nil
	}
	ppid, _ := strconv.Atoi(f[1])
	sid, _ := strconv.Atoi(f[3])
	return &Proc{PID: pid, PPID: ppid, SID: sid, Name: string(b[open+1 : end])}
}

func cmdline(pid int) ([]string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/cmdline")
	if err != nil {
		return nil, err
	}
	b = bytes.TrimSuffix(b, []byte{0})
	if len(b) == 0 {
		return nil, errors.New("empty command line")
	}
	return strings.Split(string(b), "\x00"), nil
}

func imagePath(pid int) string {
	p, _ := os.Readlink("/proc/" + strconv.Itoa(pid) + "/exe")
	return p
}

// writeSeq writes seq to the terminal's pty through a target's stdin. Hooks
// have no controlling terminal, so /dev/tty fails. The fd link is opened
// directly (after a recovery the pty shows as "(deleted)") and checked to be
// a terminal before writing.
func writeSeq(pids []int, seq []byte) (int, error) {
	var errs []error
	for _, pid := range pids {
		if err := writeVia(pid, seq); err != nil {
			errs = append(errs, fmt.Errorf("pid %d: %w", pid, err))
			continue
		}
		return pid, nil
	}
	return 0, errors.Join(errs...)
}

func writeVia(pid int, seq []byte) error {
	f, err := os.OpenFile("/proc/"+strconv.Itoa(pid)+"/fd/0", os.O_WRONLY|unix.O_NOCTTY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := unix.IoctlGetTermios(int(f.Fd()), unix.TCGETS); err != nil {
		return fmt.Errorf("stdin is not a pty: %w", err)
	}
	n, err := f.Write(seq)
	if err != nil {
		return err
	}
	if n != len(seq) {
		return fmt.Errorf("short write: %d of %d", n, len(seq))
	}
	return nil
}

// ownerEnvToken reads OSC7577_TOKEN from /proc/<pid>/environ. That file is the
// environment the process started with (the kernel's copy of the initial
// stack), so a variable the process later blanked or removed with setenv
// still shows its original value. Reading needs the same user and
// ptrace access, which a same-user process normally has.
func ownerEnvToken(pid int) (string, error) {
	b, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/environ")
	if err != nil {
		return "", err
	}
	v, _ := lookupEntries(parseEnviron(b), tokenEnv, false)
	return v, nil
}
