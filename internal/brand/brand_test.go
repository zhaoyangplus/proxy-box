package brand

import (
	"strings"
	"testing"
)

func TestCurrentProfileConsistency(t *testing.T) {
	p := Current()
	if p.AppName == "" || p.HostBinaryName == "" || p.CoreBinaryName == "" {
		t.Fatalf("empty core fields: %+v", p)
	}
	if len(p.CoreCommName) > 15 {
		t.Fatalf("CoreCommName %q exceeds Linux 15-byte limit", p.CoreCommName)
	}
	if Stealth() {
		for _, field := range []string{
			p.AppName, p.HostBinaryName, p.CoreBinaryName, p.ConfigDirName,
			p.HomeEnvVar, p.DataDirName, p.TunServiceName, p.TunLaunchdLabel,
		} {
			low := strings.ToLower(field)
			if strings.Contains(low, "proxybox") || strings.Contains(low, "proxy-box") || strings.Contains(low, "mihomo") {
				t.Fatalf("stealth profile leaked fingerprint in %q", field)
			}
		}
		if !p.DisableUpdate || !p.RandomPorts || p.StoreSelected {
			t.Fatalf("stealth profile flags not hardened: %+v", p)
		}
	} else {
		if p.AppName != "Proxy Box" || p.HomeEnvVar != "PROXYBOX_HOME" {
			t.Fatalf("unexpected default profile: %+v", p)
		}
	}
}
