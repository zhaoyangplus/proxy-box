package tunservice

func coreStageBase(euid int) string {
	if euid == 0 {
		// Do not consult TMPDIR. /run and /tmp may be mounted noexec.
		return "/var/lib"
	}
	return "/tmp"
}

// On Linux the mode's group bits are the POSIX ACL mask. The ancestor mode
// check therefore also excludes writes granted by additional POSIX ACL entries.
func checkStageDirACL(string) error { return nil }
