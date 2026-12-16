//go:build windows

package appdiscover

import (
	"errors"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func Scan() ([]RawProcess, error) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err
	}
	defer windows.CloseHandle(snap)
	var entry windows.ProcessEntry32
	entry.Size = uint32(unsafe.Sizeof(entry))
	if err := windows.Process32First(snap, &entry); err != nil {
		return nil, err
	}
	var out []RawProcess
	var currentSession uint32
	haveSession := windows.ProcessIdToSessionId(windows.GetCurrentProcessId(), &currentSession) == nil
	for {
		name := syscall.UTF16ToString(entry.ExeFile[:])
		var session uint32
		if !haveSession || windows.ProcessIdToSessionId(entry.ProcessID, &session) != nil || session == currentSession {
			out = append(out, RawProcess{PID: int(entry.ProcessID), Name: name, Path: processPath(entry.ProcessID)})
		}
		if err := windows.Process32Next(snap, &entry); err != nil {
			if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return out, err
			}
			break
		}
	}
	return out, nil
}

func processPath(pid uint32) string {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	for size := 512; size <= 32768; size *= 2 {
		buf := make([]uint16, size)
		n := uint32(len(buf))
		err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n)
		if err == nil {
			return syscall.UTF16ToString(buf[:n])
		}
		if !errors.Is(err, windows.ERROR_INSUFFICIENT_BUFFER) {
			break
		}
	}
	return ""
}
