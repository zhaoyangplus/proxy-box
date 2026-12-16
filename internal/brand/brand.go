package brand

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Profile defines all externally visible names, paths, and protocol identifiers.
// Default builds keep the official Proxy Box values; `-tags stealth` selects the low-observability profile.
type Profile struct {
	AppName               string
	HostBinaryName        string
	HostProcessTitle      string
	CoreBinaryName        string
	CoreCommName          string
	CoreLogName           string
	ConfigDirName         string
	HomeEnvVar            string
	DataDirName           string
	LinuxDataDirName      string
	LockFileName          string
	SockFileName          string
	WindowsMutexName      string
	TrayClassName         string
	TunServiceName        string
	TunDisplayName        string
	TunLaunchdLabel       string
	TunSocketName         string
	TunInterfaceName      string
	IPCAuthHeader         string
	CookiePrefix          string
	UserAgent             string
	DisableUpdate         bool
	RandomPorts           bool
	StoreSelected         bool
	DNSMode               string
	DedicatedListenerName string
	SpeedTestListenerName string
	AIGroupName           string
	AIAutoName            string
	SpeedTestGroupName    string
	BrowsingAutoName      string
	ChainPrefix           string
	HopPrefix             string
	SrcPrefix             string
	PinPrefix             string
	AutoRelocate          bool
	RelocateSubdir        string
}

// Optional linker overrides via -ldflags "-X proxy-box/internal/brand.override...=..."
var (
	overrideAppName        string
	overrideHostBinary     string
	overrideCoreBinary     string
	overrideConfigDir      string
	overrideHomeEnv        string
	overrideDataDir        string
	overrideTunService     string
	overrideTunInterface   string
	overrideRelocateSubdir string
)

// Current returns the active Profile for this build with any linker overrides applied.
func Current() Profile {
	p := defaultProfile()
	if v := strings.TrimSpace(overrideAppName); v != "" {
		p.AppName = v
	}
	if v := strings.TrimSpace(overrideHostBinary); v != "" {
		p.HostBinaryName = v
		if runtime.GOOS != "windows" {
			p.HostProcessTitle = v
		}
	}
	if v := strings.TrimSpace(overrideCoreBinary); v != "" {
		p.CoreBinaryName = v
		base := strings.TrimSuffix(v, ".exe")
		if len(base) > 15 {
			base = base[:15]
		}
		p.CoreCommName = base
	}
	if v := strings.TrimSpace(overrideConfigDir); v != "" {
		p.ConfigDirName = v
	}
	if v := strings.TrimSpace(overrideHomeEnv); v != "" {
		p.HomeEnvVar = v
	}
	if v := strings.TrimSpace(overrideDataDir); v != "" {
		p.DataDirName = v
		p.LinuxDataDirName = strings.ToLower(v)
	}
	if v := strings.TrimSpace(overrideTunService); v != "" {
		p.TunServiceName = v
	}
	if v := strings.TrimSpace(overrideTunInterface); v != "" {
		p.TunInterfaceName = v
	}
	if v := strings.TrimSpace(overrideRelocateSubdir); v != "" {
		p.RelocateSubdir = v
	}
	return p
}

// CurrentFor returns the active profile for a target OS. Default builds return
// the official profile; builds with -tags stealth return the low-observability profile.
func CurrentFor(goos string) Profile {
	if Stealth() {
		return stealthFor(goos)
	}
	return OfficialFor(goos)
}

// TargetExecutablePath returns the canonical destination path when AutoRelocate is enabled.
func (p Profile) TargetExecutablePath() (string, error) {
	if p.RelocateSubdir == "" || p.HostBinaryName == "" {
		return "", nil
	}
	switch runtime.GOOS {
	case "windows":
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			base = filepath.Join(home, "AppData", "Local")
		}
		return filepath.Join(base, filepath.FromSlash(p.RelocateSubdir), p.HostBinaryName), nil
	default:
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, filepath.FromSlash(p.RelocateSubdir), p.HostBinaryName), nil
	}
}
