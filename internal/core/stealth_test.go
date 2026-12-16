//go:build stealth

package core

import (
	"strings"
	"testing"

	"proxy-box/internal/brand"
)

func TestStealthRenderHasNoOfficialFingerprint(t *testing.T) {
	prof := brand.Current()
	ports := Ports{Mixed: 41234, Controller: 47891, AIDedicated: 52344, SpeedTest: 55901}
	raw, err := Render(ConfigParams{
		MixedPort:       ports.Mixed,
		ControllerPort:  ports.Controller,
		AIDedicatedPort: ports.AIDedicated,
		SpeedTestPort:   ports.SpeedTest,
		Secret:          "s",
		Mode:            ModeRule,
		TunEnabled:      true,
		EnabledAIApps:   []string{"cursor"},
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{
		"27890", "27891", "27892", "27893",
		"proxybox-ai-dedicated", "proxybox-speedtest",
		"AI-IDE", "AI-Auto", "SPEEDTEST",
		"⚡ AUTO", "🤖", "fake-ip", "store-selected: true",
		"PB-HOP", "PB-SRC", "PB-PIN", "PB-CHAIN",
	} {
		if strings.Contains(raw, bad) {
			t.Errorf("stealth config still contains official token %q", bad)
		}
	}
	for _, want := range []string{
		"enhanced-mode: redir-host",
		"store-selected: false",
		prof.DedicatedListenerName,
		prof.SpeedTestListenerName,
		prof.AIGroupName,
		prof.AIAutoName,
		prof.SpeedTestGroupName,
		prof.BrowsingAutoName,
		prof.TunInterfaceName,
		prof.HostBinaryName,
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("stealth config missing %q", want)
		}
	}
}

func TestStealthLogOutputIsDisabled(t *testing.T) {
	if LogFileName != "" {
		t.Fatalf("stealth LogFileName = %q, want empty", LogFileName)
	}
	f, err := openLog("")
	if err != nil || f != nil {
		t.Fatalf("openLog(\"\") = %v, %v; want nil, nil", f, err)
	}
}
