//go:build stealth

package configstore

import (
	"testing"

	"proxy-box/internal/brand"
)

func TestStealthFirstLoadPicksRandomHighPorts(t *testing.T) {
	SetBaseDir(t.TempDir())
	t.Cleanup(func() { SetBaseDir("") })

	cfg, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	ports := []int{cfg.MixedPort, cfg.ControllerPort, cfg.AIDedicatedPort, cfg.SpeedTestPort}
	official := map[int]bool{27890: true, 27891: true, 27892: true, 27893: true}
	seen := map[int]bool{}
	for _, p := range ports {
		if p < 35000 || p >= 58000 {
			t.Fatalf("port %d outside stealth range 35000-58000; ports=%v", p, ports)
		}
		if official[p] || seen[p] {
			t.Fatalf("port %d duplicated or official; ports=%v", p, ports)
		}
		seen[p] = true
	}
	if brand.Current().DNSMode != "redir-host" || brand.Current().StoreSelected {
		t.Fatalf("defaults not hardened: dns=%q storeSelected=%v", brand.Current().DNSMode, brand.Current().StoreSelected)
	}

	again, err := LoadCoreSettings()
	if err != nil {
		t.Fatal(err)
	}
	if again.MixedPort != cfg.MixedPort || again.ControllerPort != cfg.ControllerPort || again.AIDedicatedPort != cfg.AIDedicatedPort || again.SpeedTestPort != cfg.SpeedTestPort {
		t.Fatalf("random ports were not persisted: %+v -> %+v", cfg, again)
	}
}
