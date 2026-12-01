//go:build windows

package tunservice

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func WriteTokenFile(path string, token []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, token, 0o600); err != nil {
		return err
	}
	return restrictACL(path)
}

func restrictACL(path string) error {
	sids := map[string]struct{}{"S-1-5-18": {}}
	if sid := currentSID(); sid != "" {
		sids[sid] = struct{}{}
	}
	if sid := ownerSID(filepath.Dir(path)); sid != "" {
		sids[sid] = struct{}{}
	}
	parts := make([]string, 0, len(sids))
	for sid := range sids {
		parts = append(parts, "(A;;FA;;;"+sid+")")
	}
	sd, err := windows.SecurityDescriptorFromString("D:P" + strings.Join(parts, ""))
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil || dacl == nil {
		return err
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
