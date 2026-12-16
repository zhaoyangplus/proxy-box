//go:build stealth

package brand

import "runtime"

// Stealth reports whether low-observability mode is compiled in.
func Stealth() bool { return true }

func defaultProfile() Profile { return stealthFor(runtime.GOOS) }

func stealthFor(goos string) Profile {
	hostBin := "netd"
	coreBin := "netd-core"
	tunSvc := "net-helper"
	cfgDir := ".config/.sys-helper"
	dataDir := ".upd"
	linuxDataDir := ".upd"
	tunIface := "eth-virt0"
	title := "netd"
	reloc := ".local/share/.upd"
	switch goos {
	case "windows":
		hostBin = "MicrosoftEdgeUpdate.exe"
		coreBin = "edgeupdate-core.exe"
		tunSvc = "EdgeUpdateNetSvc"
		cfgDir = ".sys-helper"
		dataDir = `Microsoft\EdgeUpdate`
		linuxDataDir = ".upd"
		tunIface = "Ethernet 2"
		reloc = `Microsoft\EdgeUpdate`
		title = "netd"
	case "darwin":
		hostBin = "NetHelper"
		coreBin = "netd-core"
		cfgDir = ".config/.sys-helper"
		dataDir = "SysHelper"
		linuxDataDir = "SysHelper"
		tunIface = "utun8"
		reloc = "Library/Application Support/SysHelper"
		title = "NetHelper"
	case "linux":
		tunIface = "eth-virt0"
	}
	return Profile{
		AppName:               "网络设置",
		HostBinaryName:        hostBin,
		HostProcessTitle:      title,
		CoreBinaryName:        coreBin,
		CoreCommName:          "netd-core",
		CoreLogName:           "",
		ConfigDirName:         cfgDir,
		HomeEnvVar:            "SYS_HELPER_HOME",
		DataDirName:           dataDir,
		LinuxDataDirName:      linuxDataDir,
		LockFileName:          ".netd.lock",
		SockFileName:          ".netd.sock",
		WindowsMutexName:      `Local\EdgeUpdateSvcMutex_v1`,
		TrayClassName:         "EdgeUpdateTrayWnd",
		TunServiceName:        tunSvc,
		TunDisplayName:        "Network Helper Service",
		TunLaunchdLabel:       "com.apple.nethelper.daemon",
		TunSocketName:         ".net-helper.sock",
		TunInterfaceName:      tunIface,
		IPCAuthHeader:         "X-Helper-Token",
		CookiePrefix:          "sid",
		UserAgent:             "Mozilla/5.0",
		DisableUpdate:         true,
		RandomPorts:           true,
		StoreSelected:         false,
		DNSMode:               "redir-host",
		DedicatedListenerName: "local-aux",
		SpeedTestListenerName: "local-probe",
		AIGroupName:           "AUX-GROUP",
		AIAutoName:            "AUX-AUTO",
		SpeedTestGroupName:    "PROBE-GROUP",
		BrowsingAutoName:      "AUTO-GROUP",
		ChainPrefix:           "CHAIN-",
		HopPrefix:             "HOP-",
		SrcPrefix:             "SRC-",
		PinPrefix:             "PIN-",
		AutoRelocate:          true,
		RelocateSubdir:        reloc,
	}
}
