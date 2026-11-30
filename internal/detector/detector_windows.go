//go:build windows

package detector

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func snapshotProcessesAndPorts() map[string]*procDetail {
	pidPorts := getListeningTCPPortsByPID()
	result := make(map[string]*procDetail)

	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return result
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return result
	}

	for {
		exeName := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if exeName != "" {
			noteProcess(result, exeName, pe.ProcessID, queryProcessPath(pe.ProcessID), pidPorts[pe.ProcessID])
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return result
}

func getListeningTCPPortsByPID() map[uint32][]int {
	res := make(map[uint32][]int)
	iphlpapi := windows.NewLazySystemDLL("iphlpapi.dll")
	getExtTcp := iphlpapi.NewProc("GetExtendedTcpTable")

	const (
		afInet                   = 2
		tcpTableOwnerPIDListener = 3
	)

	var size uint32
	_, _, _ = getExtTcp.Call(0, uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPIDListener, 0)
	if size == 0 {
		return res
	}
	buf := make([]byte, size+512)
	size = uint32(len(buf))
	ret, _, _ := getExtTcp.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)), 0, afInet, tcpTableOwnerPIDListener, 0)
	if ret != 0 || len(buf) < 4 {
		return res
	}

	numEntries := binary.LittleEndian.Uint32(buf[0:4])
	offset := 4
	for i := uint32(0); i < numEntries && offset+24 <= len(buf); i++ {
		localAddr := buf[offset+4 : offset+8]
		if localAddr[0] == 127 || (localAddr[0] == 0 && localAddr[1] == 0 && localAddr[2] == 0 && localAddr[3] == 0) {
			portNetOrder := binary.BigEndian.Uint16(buf[offset+8 : offset+10])
			pid := binary.LittleEndian.Uint32(buf[offset+20 : offset+24])
			port := int(portNetOrder)
			if port > 0 && !containsInt(res[pid], port) {
				res[pid] = append(res[pid], port)
			}
		}
		offset += 24
	}
	return res
}

func queryProcessPath(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)

	buf := make([]uint16, windows.MAX_PATH*2)
	size := uint32(len(buf))
	if err := windows.QueryFullProcessImageName(h, 0, &buf[0], &size); err != nil {
		return ""
	}
	return windows.UTF16ToString(buf[:size])
}

func findExecutable(regKeywords []string, directCandidates []string, driveRelativePaths []string) string {
	for _, p := range directCandidates {
		if fileExists(p) {
			return p
		}
	}

	for d := 'C'; d <= 'Z'; d++ {
		root := fmt.Sprintf("%c:\\", d)
		if _, err := os.Stat(root); err != nil {
			continue
		}
		for _, rel := range driveRelativePaths {
			cand := filepath.Join(root, rel)
			if fileExists(cand) {
				return cand
			}
		}
	}

	regRoots := []struct {
		root registry.Key
		path string
	}{
		{registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `Software\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
	}

	for _, rr := range regRoots {
		k, err := registry.OpenKey(rr.root, rr.path, registry.ENUMERATE_SUB_KEYS)
		if err != nil {
			continue
		}
		subkeys, _ := k.ReadSubKeyNames(-1)
		k.Close()

		for _, sub := range subkeys {
			sk, err := registry.OpenKey(rr.root, rr.path+`\`+sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			dispName, _, _ := sk.GetStringValue("DisplayName")
			matched := false
			for _, kw := range regKeywords {
				if strings.Contains(strings.ToLower(dispName), strings.ToLower(kw)) {
					matched = true
					break
				}
			}
			if matched {
				icon, _, _ := sk.GetStringValue("DisplayIcon")
				icon = strings.Trim(strings.Split(icon, ",")[0], `" `)
				if strings.HasSuffix(strings.ToLower(icon), ".exe") && fileExists(icon) {
					sk.Close()
					return icon
				}
				loc, _, _ := sk.GetStringValue("InstallLocation")
				loc = strings.Trim(loc, `" `)
				if loc != "" {
					for _, kw := range regKeywords {
						exeCand := filepath.Join(loc, strings.ReplaceAll(kw, " ", "")+".exe")
						if fileExists(exeCand) {
							sk.Close()
							return exeCand
						}
					}
				}
			}
			sk.Close()
		}
	}
	return ""
}

func readUserEnvProxy() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Environment`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	if v, _, err := k.GetStringValue("HTTPS_PROXY"); err == nil && v != "" {
		return v
	}
	if v, _, err := k.GetStringValue("HTTP_PROXY"); err == nil && v != "" {
		return v
	}
	return ""
}

func mihomoProcessKey() string { return "mihomo.exe" }

func mihomoBinaryName() string { return "mihomo.exe" }

func cursorProcessNames() []string { return []string{"cursor.exe"} }

func antigravityProcessNames() []string { return []string{"antigravity.exe"} }

func antigravityHelperNames() []string {
	return []string{"language_server_windows_x64.exe"}
}

func claudeProcessNames() []string { return []string{"claude.exe"} }

func codexProcessNames() []string {
	return []string{"codex-plus-plus.exe", "codex.exe"}
}

func locateApp(kind string) string {
	switch kind {
	case "cursor":
		return findExecutable(
			[]string{"Cursor"},
			[]string{
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "cursor", "Cursor.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "cursor", "Cursor.exe"),
			},
			[]string{`cursor\Cursor.exe`, `Programs\cursor\Cursor.exe`},
		)
	case "antigravity":
		return findExecutable(
			[]string{"Antigravity"},
			[]string{
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Antigravity", "Antigravity.exe"),
				filepath.Join(os.Getenv("ProgramFiles"), "Antigravity", "Antigravity.exe"),
			},
			[]string{`Antigravity\Antigravity.exe`, `Programs\Antigravity\Antigravity.exe`},
		)
	case "claude":
		npm := filepath.Join(os.Getenv("APPDATA"), "npm", "claude.cmd")
		if fileExists(npm) {
			return npm
		}
		return ""
	case "codex":
		if p := findExecutable(
			[]string{"Codex", "Codex++"},
			[]string{
				filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "Codex", "Codex.exe"),
				filepath.Join(os.Getenv("LOCALAPPDATA"), "OpenAI", "Codex", "Codex.exe"),
			},
			[]string{`Codex++\codex-plus-plus.exe`, `Codex\Codex.exe`},
		); p != "" {
			return p
		}
		npm := filepath.Join(os.Getenv("APPDATA"), "npm", "codex.cmd")
		if fileExists(npm) {
			return npm
		}
		return ""
	default:
		return ""
	}
}
