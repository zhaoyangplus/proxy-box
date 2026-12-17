package brand

import (
	"strings"
)

// Profile defines all externally visible names, paths, and protocol identifiers.
// Default builds use the standard profile; `-tags stealth` selects the privacy profile.
type Profile struct {
	AppName               string
	HostBinaryName        string
	CoreBinaryName        string
	CoreLogName           string
	CorePIDFileName       string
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
	ConfigBackupSuffix    string
	SysProxyBackupName    string
	EnvBlockStart         string
	EnvBlockEnd           string
	DisableGeoAutoUpdate  bool
	SilentLogs            bool
	RandomServerPort      bool
}

// Optional linker overrides via -ldflags "-X proxy-box/internal/brand.override...=..."
var (
	overrideAppName      string
	overrideHostBinary   string
	overrideCoreBinary   string
	overrideConfigDir    string
	overrideHomeEnv      string
	overrideDataDir      string
	overrideTunService   string
	overrideTunInterface string
)

// Current returns the active Profile for this build with any linker overrides applied.
func Current() Profile {
	p := defaultProfile()
	if v := strings.TrimSpace(overrideAppName); v != "" {
		p.AppName = v
	}
	if v := strings.TrimSpace(overrideHostBinary); v != "" {
		p.HostBinaryName = v
	}
	if v := strings.TrimSpace(overrideCoreBinary); v != "" {
		p.CoreBinaryName = v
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
	return p
}

// CurrentFor returns the active profile for a target OS. Default builds return
// the standard profile; builds with -tags stealth return the privacy profile.
func CurrentFor(goos string) Profile {
	if Stealth() {
		return stealthFor(goos)
	}
	return OfficialFor(goos)
}
