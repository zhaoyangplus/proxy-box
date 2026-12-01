//go:build windows

package appdiscover

import (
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
	for {
		name := syscall.UTF16ToString(entry.ExeFile[:])
		path := processPath(entry.ProcessID)
		out = append(out, RawProcess{PID: int(entry.ProcessID), Name: name, Path: path})
		if err := windows.Process32Next(snap, &entry); err != nil {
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
	buf := make([]uint16, 1024)
	n := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &n); err != nil || n == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:n])
}
