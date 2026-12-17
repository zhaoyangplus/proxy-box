//go:build stealth

package brand

import "runtime"

// Stealth reports whether the privacy profile is compiled in. The tag name is
// retained for compatibility with existing build invocations.
func Stealth() bool { return true }

func defaultProfile() Profile { return stealthFor(runtime.GOOS) }

func stealthFor(goos string) Profile {
	p := OfficialFor(goos)
	p.AppName = "Proxy Box Privacy"
	p.HostBinaryName = "ProxyBox-Privacy"
	p.TunServiceName = "proxybox-privacy-tun"
	if goos == "windows" {
		p.HostBinaryName += ".exe"
		p.TunServiceName = "ProxyBoxPrivacyTunService"
	}
	p.CoreLogName = ""
	p.ConfigDirName = ".proxy-box-privacy"
	p.HomeEnvVar = "PROXYBOX_PRIVACY_HOME"
	p.DataDirName = "ProxyBoxPrivacy"
	p.LinuxDataDirName = "proxy-box-privacy"
	p.LockFileName = "proxy-box-privacy.lock"
	p.SockFileName = "proxy-box-privacy.sock"
	p.WindowsMutexName = `Local\ProxyBoxPrivacySingleInstanceMutex_v1`
	p.TrayClassName = "ProxyBoxPrivacyTrayClass"
	p.TunDisplayName = "Proxy Box Privacy TUN"
	p.TunLaunchdLabel = "app.proxybox.privacy.tun"
	p.TunSocketName = "proxybox-privacy-tun.sock"
	p.CookiePrefix = "pb_privacy"
	p.UserAgent = "proxy-box-privacy"
	p.DisableUpdate = true
	p.DisableGeoAutoUpdate = true
	p.RandomPorts = true
	p.RandomServerPort = true
	p.SilentLogs = true
	p.StoreSelected = false
	p.DNSMode = "redir-host"
	p.ConfigBackupSuffix = ".proxy-box-privacy.bak"
	p.EnvBlockStart = "# >>> proxy-box-privacy managed env >>>"
	p.EnvBlockEnd = "# <<< proxy-box-privacy managed env <<<"
	return p
}
