//go:build stealth

package core

import (
	"strings"
	"testing"
)

func TestPrivacyConfigDefaults(t *testing.T) {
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
		"fake-ip", "store-selected: true", "global-client-fingerprint:",
	} {
		if strings.Contains(raw, bad) {
			t.Errorf("privacy config includes unexpected setting %q", bad)
		}
	}
	for _, want := range []string{
		"allow-lan: false",
		"bind-address: '127.0.0.1'",
		"external-controller: '127.0.0.1:47891'",
		"enhanced-mode: redir-host",
		"store-selected: false",
		"log-level: silent",
		"geo-auto-update: false",
	} {
		if !strings.Contains(raw, want) {
			t.Errorf("privacy config missing %q", want)
		}
	}
	bootstrap := protectedBootstrapConfig(47891, "test-secret")
	for _, want := range []string{"external-controller: '127.0.0.1:47891'", "log-level: silent", "geo-auto-update: false"} {
		if !strings.Contains(bootstrap, want) {
			t.Errorf("protected bootstrap config missing %q", want)
		}
	}
	if strings.Contains(bootstrap, "mixed-port:") || strings.Contains(bootstrap, "listeners:") {
		t.Fatalf("protected bootstrap config should have no proxy listeners:\n%s", bootstrap)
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
