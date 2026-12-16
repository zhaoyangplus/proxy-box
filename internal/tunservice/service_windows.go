//go:build windows

package tunservice

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"

	"proxy-box/internal/brand"
)

// ServiceName is the Windows service name for the active build profile.
var ServiceName = brand.Current().TunServiceName

const (
	seeMaskNoCloseProcess        = 0x00000040
	serviceWait                  = 20 * time.Second
	stillActive           uint32 = 259
)

var procShellExecuteExW = windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")

type shellExecuteInfo struct {
	cbSize       uint32
	fMask        uint32
	hwnd         windows.HWND
	lpVerb       *uint16
	lpFile       *uint16
	lpParameters *uint16
	lpDirectory  *uint16
	nShow        int32
	hInstApp     windows.Handle
	lpIDList     uintptr
	lpClass      *uint16
	hkeyClass    windows.Handle
	dwHotKey     uint32
	hIcon        windows.Handle
	hProcess     windows.Handle
}

var (
	_ [112 - unsafe.Sizeof(shellExecuteInfo{})]byte
	_ [unsafe.Sizeof(shellExecuteInfo{}) - 112]byte
)

func InstallPlan(string) (string, error) { return "service", nil }

// Only query status. Opening the manager with full access fails for normal users.
func serviceStatus(_ context.Context) Status {
	st := Status{Mode: "service"}
	scm, err := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if err != nil {
		return st
	}
	defer windows.CloseServiceHandle(scm)
	name, err := windows.UTF16PtrFromString(ServiceName)
	if err != nil {
		return st
	}
	handle, err := windows.OpenService(scm, name, windows.SERVICE_QUERY_STATUS)
	if err != nil {
		st.Known = errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST)
		return st
	}
	service := mgr.Service{Name: ServiceName, Handle: handle}
	defer service.Close()
	st.Installed = true
	status, err := service.Query()
	st.Known = err == nil
	st.Running = err == nil && status.State == svc.Running
	return st
}

func Install(coreDir string) error {
	if err := os.MkdirAll(coreDir, 0o755); err != nil {
		return err
	}
	if err := noteOwner(coreDir); err != nil {
		return err
	}
	if _, err := loadOrCreateToken(filepath.Join(coreDir, "tun-token")); err != nil {
		return err
	}
	if !elevated() {
		if err := runElevated(elevationArgs("--service-install", coreDir), coreDir); err != nil {
			return err
		}
		return waitServiceReady(coreDir)
	}
	if err := installElevated(coreDir); err != nil {
		return err
	}
	return waitServiceReady(coreDir)
}

func elevationArgs(flag, coreDir string) string {
	if strings.TrimSpace(coreDir) == "" {
		return flag
	}
	return flag + " --service-core " + syscall.EscapeArg(coreDir)
}

func serviceCommand(exe, coreDir string) string {
	return syscall.EscapeArg(exe) + " " + syscall.EscapeArg("--tun-service") + " " + syscall.EscapeArg("--service-core") + " " + syscall.EscapeArg(coreDir)
}

func installElevated(coreDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, existed, err := openOrCreateService(m, exe, coreDir)
	if err != nil {
		return err
	}
	defer s.Close()
	if existed {
		if err := stopService(s); err != nil {
			return err
		}
		if err := updateServiceCommand(s, exe, coreDir); err != nil {
			created, rerr := recreateService(m, s, exe, coreDir)
			if rerr != nil {
				return err
			}
			defer created.Close()
			return startService(created)
		}
	}
	return startService(s)
}

func openOrCreateService(m *mgr.Mgr, exe, coreDir string) (*mgr.Service, bool, error) {
	s, err := m.OpenService(ServiceName)
	if err == nil {
		return s, true, nil
	}
	if !errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil, false, err
	}
	s, err = createService(m, exe, coreDir)
	if err == nil {
		return s, false, nil
	}
	if errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		if werr := waitServiceGone(m); werr != nil {
			return nil, false, werr
		}
		s, err = createService(m, exe, coreDir)
		return s, false, err
	}
	if errors.Is(err, windows.ERROR_SERVICE_EXISTS) {
		s, err = m.OpenService(ServiceName)
		return s, true, err
	}
	return nil, false, err
}

func createService(m *mgr.Mgr, exe, coreDir string) (*mgr.Service, error) {
	cfg := mgr.Config{
		DisplayName: brand.Current().TunDisplayName,
		StartType:   mgr.StartAutomatic,
	}
	return m.CreateService(ServiceName, exe, cfg, "--tun-service", "--service-core", coreDir)
}

func updateServiceCommand(s *mgr.Service, exe, coreDir string) error {
	cfg, err := s.Config()
	if err != nil {
		return err
	}
	cfg.DisplayName = brand.Current().TunDisplayName
	cfg.StartType = mgr.StartAutomatic
	cfg.BinaryPathName = serviceCommand(exe, coreDir)
	return s.UpdateConfig(cfg)
}

func recreateService(m *mgr.Mgr, old *mgr.Service, exe, coreDir string) (*mgr.Service, error) {
	if err := old.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return nil, err
	}
	if err := waitServiceGone(m); err != nil {
		return nil, err
	}
	return createService(m, exe, coreDir)
}

func startService(s *mgr.Service) error {
	err := s.Start()
	if errors.Is(err, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return nil
	}
	return err
}

func stopService(s *mgr.Service) error {
	deadline := time.Now().Add(serviceWait)
	for {
		st, err := s.Query()
		if err != nil {
			return err
		}
		if st.State == svc.Stopped {
			return nil
		}
		if st.State != svc.StopPending {
			_, err = s.Control(svc.Stop)
			if err != nil && !errors.Is(err, windows.ERROR_SERVICE_NOT_ACTIVE) && !errors.Is(err, windows.ERROR_SERVICE_CANNOT_ACCEPT_CTRL) {
				return err
			}
		}
		if time.Now().After(deadline) {
			return errors.New("停止 TUN 服务超时")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func waitServiceGone(m *mgr.Mgr) error {
	deadline := time.Now().Add(serviceWait)
	for {
		s, err := m.OpenService(ServiceName)
		if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
			return nil
		}
		if err != nil {
			return err
		}
		_ = s.Close()
		if time.Now().After(deadline) {
			return errors.New("旧的 TUN 服务还没有删除完成")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func waitServiceReady(coreDir string) error {
	deadline := time.Now().Add(serviceWait)
	for {
		if Ready(coreDir) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("TUN 服务没有在预期时间内就绪")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func waitServiceStopped(coreDir string) error {
	deadline := time.Now().Add(serviceWait)
	for {
		if !Ready(coreDir) {
			return nil
		}
		if time.Now().After(deadline) {
			return errors.New("TUN 服务没有在预期时间内退出")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func Uninstall(coreDir string) error {
	if !elevated() {
		if err := runElevated(elevationArgs("--service-uninstall", coreDir), coreDir); err != nil {
			return err
		}
		return waitServiceStopped(coreDir)
	}
	if err := uninstallElevated(); err != nil {
		return err
	}
	return waitServiceStopped(coreDir)
}

func uninstallElevated() error {
	m, err := mgr.Connect()
	if err != nil {
		return err
	}
	defer m.Disconnect()
	s, err := m.OpenService(ServiceName)
	if errors.Is(err, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return nil
	}
	if err != nil {
		return err
	}
	defer s.Close()
	if err := stopService(s); err != nil {
		return err
	}
	if err := s.Delete(); err != nil && !errors.Is(err, windows.ERROR_SERVICE_MARKED_FOR_DELETE) {
		return err
	}
	return waitServiceGone(m)
}

func runElevated(args, coreDir string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	verb, err := windows.UTF16PtrFromString("runas")
	if err != nil {
		return err
	}
	file, err := windows.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	params, err := windows.UTF16PtrFromString(args)
	if err != nil {
		return err
	}
	info := shellExecuteInfo{
		fMask:        seeMaskNoCloseProcess,
		lpVerb:       verb,
		lpFile:       file,
		lpParameters: params,
		nShow:        windows.SW_HIDE,
	}
	info.cbSize = uint32(unsafe.Sizeof(info))
	r, _, callErr := procShellExecuteExW.Call(uintptr(unsafe.Pointer(&info)))
	if r == 0 {
		if errors.Is(callErr, windows.ERROR_CANCELLED) {
			return errors.New("已取消系统授权")
		}
		if callErr != nil && !errors.Is(callErr, syscall.Errno(0)) {
			return callErr
		}
		return errors.New("提权失败")
	}
	if info.hProcess == 0 {
		return errors.New("没有拿到提权进程")
	}
	defer windows.CloseHandle(info.hProcess)
	event, err := windows.WaitForSingleObject(info.hProcess, windows.INFINITE)
	if err != nil {
		return err
	}
	if event != windows.WAIT_OBJECT_0 {
		return errors.New("等待提权进程失败")
	}
	var code uint32
	if err := windows.GetExitCodeProcess(info.hProcess, &code); err != nil {
		return err
	}
	if code == 0 {
		return nil
	}
	if msg := consumeServiceErr(coreDir); msg != "" {
		return errors.New(msg)
	}
	if code == stillActive {
		return errors.New("提权进程没有退出")
	}
	return fmt.Errorf("TUN 服务操作失败（退出码 %d）", code)
}

func consumeServiceErr(coreDir string) string {
	if strings.TrimSpace(coreDir) == "" {
		return ""
	}
	path := filepath.Join(coreDir, ServiceErrFile)
	body, err := os.ReadFile(path)
	_ = os.Remove(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(body))
}

func CapsReady(string) bool { return false }

func elevated() bool {
	var token windows.Token
	err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY, &token)
	if err != nil {
		return false
	}
	defer token.Close()
	return token.IsElevated()
}
