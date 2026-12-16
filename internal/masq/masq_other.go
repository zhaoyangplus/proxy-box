//go:build !linux && !darwin && !windows

package masq

// Init is a no-op on unsupported platforms.
func Init(string) {}

// EnsureRelocated is a no-op on unsupported platforms.
func EnsureRelocated() error { return nil }

// KeepChildComm is a no-op on unsupported platforms.
func KeepChildComm(int, string, <-chan struct{}) {}
