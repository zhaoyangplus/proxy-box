package tunservice

import (
	"errors"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func checkPrivateStage(t *testing.T, path string) {
	t.Helper()
	sid := currentSID()
	privileged := sid == "S-1-5-18" || windows.GetCurrentProcessToken().IsElevated()
	for _, name := range []string{filepath.Dir(path), path} {
		got, err := windows.GetNamedSecurityInfo(name, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		want, err := windowsStageDescriptor(sid, privileged, name != path)
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != want.String() {
			t.Fatalf("unexpected owner/DACL for %s: %s want %s", name, got, want)
		}
	}
	// The active verification handle excludes writes even by the test's
	// own account, which the protected DACL itself permits to create the file.
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err == nil {
		_ = windows.CloseHandle(h)
	}
	if !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Fatalf("staged executable not locked against writers: %v", err)
	}
}
