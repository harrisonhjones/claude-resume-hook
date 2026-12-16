//go:build windows

package main

import (
	"errors"
	"fmt"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	kernel32          = windows.NewLazySystemDLL("kernel32.dll")
	procAttachConsole = kernel32.NewProc("AttachConsole")
	procFreeConsole   = kernel32.NewProc("FreeConsole")
	procConsoleList   = kernel32.NewProc("GetConsoleProcessList")
	procConsoleWindow = kernel32.NewProc("GetConsoleWindow")
)

// findOwner finds the terminal's first process from the processes attached
// to the top Claude's console (see ownerFromConsole).
func findOwner(t *Table, loc *Located) error {
	pids, hasWindow, err := consoleOf(loc.Top.PID)
	if err != nil {
		return fmt.Errorf("console of claude %d: %w", loc.Top.PID, err)
	}
	return ownerFromConsole(t, loc, pids, hasWindow)
}

// consoleOf attaches to pid's console and returns the processes attached to
// it and whether it has a window (a terminal's ConPTY has a pseudo-window; the
// hidden consoles Claude gives tool shells and hooks don't). It detaches again
// before returning.
func consoleOf(pid int) ([]int, bool, error) {
	procFreeConsole.Call()
	if r, _, err := procAttachConsole.Call(uintptr(uint32(pid))); r == 0 {
		return nil, false, fmt.Errorf("AttachConsole: %w", err)
	}
	defer procFreeConsole.Call()
	buf := make([]uint32, 64)
	for {
		n, _, err := procConsoleList.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)))
		if n == 0 {
			return nil, false, fmt.Errorf("GetConsoleProcessList: %w", err)
		}
		if int(n) > len(buf) {
			buf = make([]uint32, n+16)
			continue
		}
		pids := make([]int, n)
		for i, p := range buf[:n] {
			pids[i] = int(p)
		}
		w, _, _ := procConsoleWindow.Call()
		return pids, w != 0, nil
	}
}

// snapshot reads the process table once with a Toolhelp snapshot.
func snapshot() (*Table, error) {
	h, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	t := &Table{Procs: map[int]*Proc{}, Args: cmdline}
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	for err = windows.Process32First(h, &e); err == nil; err = windows.Process32Next(h, &e) {
		t.Procs[int(e.ProcessID)] = &Proc{
			PID:  int(e.ProcessID),
			PPID: int(e.ParentProcessID),
			Name: windows.UTF16ToString(e.ExeFile[:]),
		}
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return nil, err
	}
	return t, nil
}

// cmdline reads another process's command line natively and splits it the
// way CommandLineToArgvW does.
func cmdline(pid int) ([]string, error) {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(h)
	buf := make([]uint64, 70000/8) // command lines are at most 32767 UTF-16 units
	var n uint32
	if err := windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation,
		unsafe.Pointer(&buf[0]), uint32(len(buf)*8), &n); err != nil {
		return nil, err
	}
	us := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
	if us.Buffer == nil || us.Length == 0 {
		return nil, errors.New("empty command line")
	}
	s := windows.UTF16ToString(unsafe.Slice(us.Buffer, us.Length/2))
	return windows.DecomposeCommandLine(s)
}

// imagePath returns the process's image path, or "".
func imagePath(pid int) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	buf := make([]uint16, 32768)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

// writeSeq writes seq to the terminal's console. Claude Code starts hooks
// with a hidden console of their own, so the hook detaches from it, attaches
// to the console of the first target that works (the terminal's ConPTY),
// writes in one call, and detaches again so nothing started later inherits
// the terminal's console.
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
	procFreeConsole.Call()
	if r, _, err := procAttachConsole.Call(uintptr(uint32(pid))); r == 0 {
		return fmt.Errorf("AttachConsole: %w", err)
	}
	defer procFreeConsole.Call()
	name, _ := windows.UTF16PtrFromString("CONOUT$")
	h, err := windows.CreateFile(name, windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return fmt.Errorf("open CONOUT$: %w", err)
	}
	defer windows.CloseHandle(h)
	var n uint32
	if err := windows.WriteFile(h, seq, &n, nil); err != nil {
		return fmt.Errorf("write: %w", err)
	}
	if int(n) != len(seq) {
		return fmt.Errorf("short write: %d of %d", n, len(seq))
	}
	return nil
}
