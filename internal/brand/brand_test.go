package brand

import (
	"testing"
)

func TestCurrentProfileConsistency(t *testing.T) {
	p := Current()
	if p.AppName == "" || p.HostBinaryName == "" || p.CoreBinaryName == "" {
		t.Fatalf("empty core fields: %+v", p)
	}
	if Stealth() {
		if !p.DisableUpdate || !p.DisableGeoAutoUpdate || !p.RandomPorts || !p.SilentLogs || !p.RandomServerPort || p.StoreSelected {
			t.Fatalf("unexpected privacy defaults: %+v", p)
		}
		for _, goos := range []string{"windows", "darwin", "linux"} {
			privacy, standard := CurrentFor(goos), OfficialFor(goos)
			host := "ProxyBox-Privacy"
			if goos == "windows" {
				host += ".exe"
			}
			if privacy.AppName != "Proxy Box Privacy" || privacy.HostBinaryName != host || privacy.CoreBinaryName != standard.CoreBinaryName {
				t.Errorf("%s: unexpected product or core identity: %+v", goos, privacy)
			}
			if privacy.HomeEnvVar != "PROXYBOX_PRIVACY_HOME" || privacy.ConfigDirName == standard.ConfigDirName || privacy.DataDirName == standard.DataDirName || privacy.TunServiceName == standard.TunServiceName || privacy.TunLaunchdLabel == standard.TunLaunchdLabel {
				t.Errorf("%s: privacy and standard profile state must be isolated", goos)
			}
		}
	} else {
		if p.AppName != "Proxy Box" || p.HomeEnvVar != "PROXYBOX_HOME" {
			t.Fatalf("unexpected default profile: %+v", p)
		}
	}
}
