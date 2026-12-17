package brand

import "runtime"

const (
	ProductName = "Proxy Box"
	ProductID   = "ProxyBox"
	ProductSlug = "proxy-box"

	MihomoBinaryName        = "mihomo"
	MihomoWindowsBinaryName = MihomoBinaryName + ".exe"
	CoreLogName             = MihomoBinaryName + ".log"
	WindowsTunServiceName   = "ProxyBoxTunService"
	CookiePrefix            = "pb"

	AIGroupName           = "🤖 AI-IDE"
	AIAutoName            = "⚡ AI-Auto"
	SpeedTestGroupName    = "🧪 SPEEDTEST"
	DedicatedListenerName = "proxybox-ai-dedicated"
	SpeedTestListenerName = "proxybox-speedtest"
	BrowsingAutoName      = "⚡ AUTO"
	ChainPrefix           = "PB-CHAIN-"
)

// Official returns the identifiers used by the released application on this OS.
func Official() Profile { return OfficialFor(runtime.GOOS) }

// OfficialFor returns the released application's profile for a target OS.
func OfficialFor(goos string) Profile {
	hostBin := ProductSlug
	coreBin := MihomoBinaryName
	tunSvc := "proxybox-tun"
	switch goos {
	case "windows":
		hostBin = ProductID + ".exe"
		coreBin = MihomoWindowsBinaryName
		tunSvc = WindowsTunServiceName
	case "darwin":
		hostBin = ProductID
	}
	return Profile{
		AppName:               ProductName,
		HostBinaryName:        hostBin,
		CoreBinaryName:        coreBin,
		CoreLogName:           CoreLogName,
		CorePIDFileName:       "mihomo.pid",
		ConfigDirName:         ".proxy-box",
		HomeEnvVar:            "PROXYBOX_HOME",
		DataDirName:           ProductID,
		LinuxDataDirName:      ProductSlug,
		LockFileName:          "proxy-box.lock",
		SockFileName:          "proxy-box.sock",
		WindowsMutexName:      `Local\ProxyBoxSingleInstanceMutex_v1`,
		TrayClassName:         "ProxyBoxTrayClass",
		TunServiceName:        tunSvc,
		TunDisplayName:        "Proxy Box TUN",
		TunLaunchdLabel:       "app.proxybox.tun",
		TunSocketName:         "proxybox-tun.sock",
		TunInterfaceName:      "",
		IPCAuthHeader:         "X-ProxyBox-Service-Token",
		CookiePrefix:          CookiePrefix,
		UserAgent:             ProductSlug,
		DisableUpdate:         false,
		RandomPorts:           false,
		StoreSelected:         true,
		DNSMode:               "fake-ip",
		DedicatedListenerName: DedicatedListenerName,
		SpeedTestListenerName: SpeedTestListenerName,
		AIGroupName:           AIGroupName,
		AIAutoName:            AIAutoName,
		SpeedTestGroupName:    SpeedTestGroupName,
		BrowsingAutoName:      BrowsingAutoName,
		ChainPrefix:           ChainPrefix,
		HopPrefix:             "PB-HOP-",
		SrcPrefix:             "PB-SRC-",
		PinPrefix:             "PB-PIN-",
		ConfigBackupSuffix:    ".proxy-box.bak",
		SysProxyBackupName:    "sysproxy-backup.json",
		EnvBlockStart:         "# >>> proxy-box managed env >>>",
		EnvBlockEnd:           "# <<< proxy-box managed env <<<",
		DisableGeoAutoUpdate:  false,
		SilentLogs:            false,
		RandomServerPort:      false,
	}
}
