//go:build windows

package tunservice

import (
	"strings"
	"testing"
	"unsafe"
)

func TestShellExecuteInfoMatchesWindows64(t *testing.T) {
	var info shellExecuteInfo
	if unsafe.Sizeof(info) != 112 {
		t.Fatalf("size %d", unsafe.Sizeof(info))
	}
	if unsafe.Offsetof(info.fMask) != 4 || unsafe.Offsetof(info.hwnd) != 8 || unsafe.Offsetof(info.lpParameters) != 32 || unsafe.Offsetof(info.nShow) != 48 || unsafe.Offsetof(info.hProcess) != 104 {
		t.Fatalf("layout mask %d hwnd %d params %d show %d process %d", unsafe.Offsetof(info.fMask), unsafe.Offsetof(info.hwnd), unsafe.Offsetof(info.lpParameters), unsafe.Offsetof(info.nShow), unsafe.Offsetof(info.hProcess))
	}
}

func TestServiceCommandQuotesPaths(t *testing.T) {
	got := serviceCommand(`C:\Program Files\ProxyBox\ProxyBox.exe`, `C:\Users\A B\core`)
	want := `"C:\Program Files\ProxyBox\ProxyBox.exe" --tun-service --service-core "C:\Users\A B\core"`
	if got != want {
		t.Fatalf("command %s", got)
	}
	args := elevationArgs("--service-install", `C:\Users\A B\core`)
	if args != `--service-install --service-core "C:\Users\A B\core"` {
		t.Fatalf("args %s", args)
	}
	if strings.Contains(elevationArgs("--service-uninstall", `C:\ProxyBox\core`), `"`) {
		t.Fatal("plain path was quoted")
	}
}
