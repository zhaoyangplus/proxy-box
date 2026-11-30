//go:build darwin || linux

package detector

import (
	"os"

	"proxy-box/internal/configurator"
)

func readShellEnvProxy() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	vals := configurator.ReadManagedEnv(configurator.ShellRCFile(os.Getenv("SHELL"), home))
	if v := vals["HTTPS_PROXY"]; v != "" {
		return v
	}
	return vals["HTTP_PROXY"]
}
