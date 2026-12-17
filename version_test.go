package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestEmbeddedVersionMatchesActiveVersionFile(t *testing.T) {
	disk, err := os.ReadFile(activeVersionFile)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.TrimSpace(string(disk))
	if strings.TrimSpace(embeddedVersion) != want {
		t.Fatalf("embedded %q file %q", embeddedVersion, want)
	}
	if appVersion != want {
		t.Fatalf("appVersion %q want %q", appVersion, want)
	}
	if !versionPattern.MatchString(want) {
		t.Fatalf("%s %q", activeVersionFile, want)
	}
}

func TestVersionFlagPrintsEmbeddedVersion(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		args       []string
	}{
		{name: "Proxy Box", file: "VERSION", args: []string{"run", ".", "--version"}},
		{name: "Proxy Box Privacy", file: "PRIVACY_VERSION", args: []string{"run", "-tags", "stealth", ".", "--version"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			disk, err := os.ReadFile(tc.file)
			if err != nil {
				t.Fatal(err)
			}
			want := tc.name + " " + strings.TrimSpace(string(disk))
			output, err := exec.Command("go", tc.args...).CombinedOutput()
			if err != nil || strings.TrimSpace(string(output)) != want {
				t.Fatalf("--version printed %q, want %q (%v)", output, want, err)
			}
		})
	}
}

func TestParseEmbeddedVersion(t *testing.T) {
	if parseEmbeddedVersion("  v2.3.0\n") != "v2.3.0" {
		t.Fatal("trim")
	}
	if parseEmbeddedVersion("v3.0.3.1\n") != "v3.0.3.1" || parseEmbeddedVersion("v3.0.3.1.2") != fallbackVersion {
		t.Fatal("revision")
	}
	if parseEmbeddedVersion("v1.2") != fallbackVersion || parseEmbeddedVersion("1.2.3") != fallbackVersion || parseEmbeddedVersion("v1.2.3-rc.1") != fallbackVersion {
		t.Fatal("fallback")
	}
}

func TestResolveAppVersionPrefersLinker(t *testing.T) {
	if resolveAppVersion(" v9.9.9 ", "v0.0.1") != "v9.9.9" {
		t.Fatal("linker value")
	}
	if resolveAppVersion("   ", "v2.3.0\n") != "v2.3.0" {
		t.Fatal("embedded value")
	}
	if resolveAppVersion("", "nope") != fallbackVersion {
		t.Fatal("bad embedded value")
	}
}
