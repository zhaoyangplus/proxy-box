//go:build windows

package tunservice

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func noteOwner(dir string) error {
	sid := currentSID()
	if sid == "" || strings.EqualFold(sid, "S-1-5-18") {
		return nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	return WriteTokenFile(filepath.Join(dir, "tun-owner"), []byte(sid))
}

func currentSID() string {
	token := windows.GetCurrentProcessToken()
	user, err := token.GetTokenUser()
	if err != nil || user.User.Sid == nil {
		return ""
	}
	return user.User.Sid.String()
}

func ownerSID(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, "tun-owner"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}
