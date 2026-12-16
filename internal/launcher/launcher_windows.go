//go:build windows

package launcher

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"proxy-box/internal/brand"
)

const createNoWindow = 0x08000000

const swShowNormal = 1 // SW_SHOWNORMAL. SW_HIDE is 0.

var (
	shell32DLL        = windows.NewLazySystemDLL("shell32.dll")
	procShellExecuteW = shell32DLL.NewProc("ShellExecuteW")
	shellOpenFn       = callShellExecuteW
)

// LaunchTargetWithProxy launches Cursor or Antigravity with full proxy environment variables
// AND Chromium/Electron --proxy-server flags so both the main process and child sidecars
// (such as language_server_windows_x64.exe and integrated terminals) route through Clash Verge without TUN.
func LaunchTargetWithProxy(targetID, exePath, proxyURL string, restartIfRunning bool) error {
	proxyURL, err := prepareLaunch(targetID, exePath, proxyURL)
	if err != nil {
		return err
	}

	if restartIfRunning {
		switch targetID {
		case "antigravity":
			terminateProcessByName("antigravity.exe")
			terminateProcessByName("language_server_windows_x64.exe")
			time.Sleep(650 * time.Millisecond)
		case "cursor":
			terminateProcessByName("cursor.exe")
			time.Sleep(650 * time.Millisecond)
		case "codex":
			terminateProcessByName("codex-plus-plus.exe")
			terminateProcessByName("codex.exe")
			time.Sleep(650 * time.Millisecond)
		}
	}

	args := []string{
		"--proxy-server=" + proxyURL,
		"--proxy-bypass-list=<-loopback>;localhost;127.0.0.1;::1;*.local",
	}

	cmd := exec.Command(exePath, args...)
	cmd.Dir = filepath.Dir(exePath)
	cmd.Env = buildProxyEnviron(proxyURL)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}

	return cmd.Start()
}

func buildProxyEnviron(proxyURL string) []string {
	return mergeEnv(os.Environ(), map[string]string{
		"HTTP_PROXY":  proxyURL,
		"HTTPS_PROXY": proxyURL,
		"ALL_PROXY":   proxyURL,
		"NO_PROXY":    noProxyList,
		"http_proxy":  proxyURL,
		"https_proxy": proxyURL,
		"all_proxy":   proxyURL,
		"no_proxy":    noProxyList,
	})
}

func terminateProcessByName(targetExeLower string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return
	}
	defer windows.CloseHandle(snap)

	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return
	}
	for {
		name := strings.ToLower(windows.UTF16ToString(pe.ExeFile[:]))
		if name == targetExeLower && pe.ProcessID != 0 {
			if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, pe.ProcessID); err == nil {
				_ = windows.TerminateProcess(h, 0)
				_ = windows.CloseHandle(h)
			}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
}

// CreateProxyDesktopShortcut creates a Windows .lnk shortcut on Desktop that invokes
// `cursor-box.exe --launch <targetID>` so clicking it always reads Clash Verge's live port.
func CreateProxyDesktopShortcut(targetID, shortcutTitle, targetExePath string) (string, error) {
	selfExe, err := os.Executable()
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	desktopDir := filepath.Join(home, "Desktop")
	lnkPath := filepath.Join(desktopDir, shortcutTitle+".lnk")

	escapePS := func(s string) string {
		return strings.ReplaceAll(s, "'", "''")
	}

	_ = targetExePath
	iconLoc := selfExe + ",0"

	psScript := fmt.Sprintf(
		`$ws = New-Object -ComObject WScript.Shell; `+
			`$sc = $ws.CreateShortcut('%s'); `+
			`$sc.TargetPath = '%s'; `+
			`$sc.Arguments = '--launch %s'; `+
			`$sc.WorkingDirectory = '%s'; `+
			`$sc.IconLocation = '%s'; `+
			`$sc.Description = '通过 `+escapePS(brand.Current().AppName)+` 自动读取本地代理端口免 TUN 启动'; `+
			`$sc.Save()`,
		escapePS(lnkPath),
		escapePS(selfExe),
		escapePS(targetID),
		escapePS(filepath.Dir(selfExe)),
		escapePS(iconLoc),
	)

	cmd := exec.Command("powershell.exe", "-NoProfile", "-NonInteractive", "-Command", psScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: createNoWindow,
	}
	if out, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("创建桌面快捷方式失败: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	return lnkPath, nil
}

func openDirectory(path string) error {
	return shellExecuteOpen(path)
}

func openHTTPURL(rawURL string) error {
	return shellExecuteOpen(rawURL)
}

func openFile(path string) error {
	return startFile(path)
}

func startFile(path string) error {
	cmd := exec.Command(path)
	cmd.Dir = filepath.Dir(path)
	cmd.SysProcAttr = fileProcAttr()
	return cmd.Start()
}

func fileProcAttr() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP | windows.DETACHED_PROCESS,
	}
}

func shellExecuteOpen(target string) error {
	target = strings.TrimSpace(target)
	if target == "" {
		return fmt.Errorf("路径为空")
	}
	if !strings.HasPrefix(target, "https://") && !strings.HasPrefix(target, "http://") {
		target = filepath.Clean(target)
	}
	code, err := shellOpenFn(target, swShowNormal)
	if err != nil {
		return err
	}
	if code <= 32 {
		return shellExecuteErr(code)
	}
	return nil
}

func callShellExecuteW(target string, showCmd int) (uintptr, error) {
	verb, err := windows.UTF16PtrFromString("open")
	if err != nil {
		return 0, fmt.Errorf("打开失败: %v", err)
	}
	file, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return 0, fmt.Errorf("打开失败: %v", err)
	}
	// The return value is the result. Values <= 32 are error codes, not GetLastError.
	r, _, _ := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(verb)),
		uintptr(unsafe.Pointer(file)),
		0,
		0,
		uintptr(showCmd),
	)
	return r, nil
}

func shellExecuteErr(code uintptr) error {
	reason := "无法打开"
	switch code {
	case 2:
		reason = "找不到文件"
	case 3:
		reason = "找不到路径"
	case 5:
		reason = "拒绝访问"
	case 31:
		reason = "没有关联的程序"
	}
	return fmt.Errorf("打开失败(错误码 %d): %s", code, reason)
}
