//go:build windows

package tunservice

import (
	"os"

	"golang.org/x/sys/windows"
)

func WriteTokenFile(path string, token []byte) error {
	if err := os.WriteFile(path, token, 0o600); err != nil {
		return err
	}
	proc := windows.GetCurrentProcessToken()
	user, err := proc.GetTokenUser()
	if err != nil || user.User.Sid == nil {
		return nil
	}
	sddl := "D:P(A;;FA;;;SY)(A;;FA;;;" + user.User.Sid.String() + ")"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return nil
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return nil
	}
	return windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil)
}
