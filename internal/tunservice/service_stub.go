//go:build !windows && !darwin && !linux

package tunservice

import (
	"context"
	"errors"
)

func serviceStatus(context.Context) Status { return Status{Mode: "unsupported"} }

func Install(coreDir string) error { return errors.New("不支持的系统") }
func Uninstall(string) error       { return errors.New("不支持的系统") }
func CapsReady(string) bool        { return false }
func InstallPlan(string) (string, error) {
	return "", errors.New("不支持的系统")
}
