//go:build !windows && !darwin && !linux

package tunservice

import "errors"

func Install(coreDir string) error { return errors.New("不支持的系统") }
func Uninstall() error             { return errors.New("不支持的系统") }
func InstallPlan(coreDir string) (string, error) {
	return "", errors.New("不支持的系统")
}
