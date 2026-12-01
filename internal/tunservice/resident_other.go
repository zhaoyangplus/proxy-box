//go:build !windows

package tunservice

func RunResident(coreDir string) error {
	return RunForeground(coreDir)
}
