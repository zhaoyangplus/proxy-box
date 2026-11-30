package configurator

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSettingsPathsFollowGOOS(t *testing.T) {
	home := filepath.Join("home", "u")
	appData := filepath.Join("app", "roaming")
	cases := []struct {
		goos string
		got  string
		want string
	}{
		{"windows", CursorSettingsPathFor("windows", appData, home), filepath.Join(appData, "Cursor", "User", "settings.json")},
		{"darwin", CursorSettingsPathFor("darwin", appData, home), filepath.Join(home, "Library", "Application Support", "Cursor", "User", "settings.json")},
		{"linux", CursorSettingsPathFor("linux", appData, home), filepath.Join(home, ".config", "Cursor", "User", "settings.json")},
		{"windows", AntigravitySettingsPathFor("windows", appData, home), filepath.Join(appData, "Antigravity", "User", "settings.json")},
		{"darwin", AntigravitySettingsPathFor("darwin", appData, home), filepath.Join(home, "Library", "Application Support", "Antigravity", "User", "settings.json")},
		{"linux", AntigravitySettingsPathFor("linux", appData, home), filepath.Join(home, ".config", "Antigravity", "User", "settings.json")},
		{"windows", ClaudeCodeSettingsPathFor("windows", home), filepath.Join(home, ".claude", "settings.json")},
		{"darwin", ClaudeCodeSettingsPathFor("darwin", home), filepath.Join(home, ".claude", "settings.json")},
		{"linux", ClaudeCodeSettingsPathFor("linux", home), filepath.Join(home, ".claude", "settings.json")},
		{"windows", CodexSettingsPathFor("windows", home), filepath.Join(home, ".codex", ".env")},
		{"darwin", CodexSettingsPathFor("darwin", home), filepath.Join(home, ".codex", "config.toml")},
		{"linux", CodexSettingsPathFor("linux", home), filepath.Join(home, ".codex", "config.toml")},
	}
	for _, tc := range cases {
		if tc.got != tc.want {
			t.Fatalf("%s path %s want %s", tc.goos, tc.got, tc.want)
		}
	}
}

func TestWindowsEntryPathsMatchPureFunctions(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("windows path entries")
	}
	root := t.TempDir()
	appData := filepath.Join(root, "roaming")
	home := filepath.Join(root, "home")
	t.Setenv("APPDATA", appData)
	t.Setenv("USERPROFILE", home)
	t.Setenv("HOME", home)
	if got, want := CursorSettingsPath(), CursorSettingsPathFor("windows", appData, home); got != want {
		t.Fatalf("cursor %s want %s", got, want)
	}
	if got, want := AntigravitySettingsPath(), AntigravitySettingsPathFor("windows", appData, home); got != want {
		t.Fatalf("antigravity %s want %s", got, want)
	}
	if got, want := ClaudeCodeSettingsPath(), ClaudeCodeSettingsPathFor("windows", home); got != want {
		t.Fatalf("claude %s want %s", got, want)
	}
	if got, want := CodexEnvPath(), filepath.Join(home, ".codex", ".env"); got != want {
		t.Fatalf("codex %s want %s", got, want)
	}
}

func TestShellRCFileFollowsShell(t *testing.T) {
	home := filepath.Join("home", "u")
	if got, want := ShellRCFile("/bin/zsh", home), filepath.Join(home, ".zshrc"); got != want {
		t.Fatalf("zsh %s", got)
	}
	if got, want := ShellRCFile("/usr/bin/bash", home), filepath.Join(home, ".bashrc"); got != want {
		t.Fatalf("bash %s", got)
	}
	if got, want := ShellRCFile("", home), filepath.Join(home, ".profile"); got != want {
		t.Fatalf("empty %s", got)
	}
	if got, want := ShellRCFile("/bin/fish", home), filepath.Join(home, ".profile"); got != want {
		t.Fatalf("fish %s", got)
	}
}

func TestManagedEnvBlockUpsertAndRemove(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".zshrc")
	original := "export FOO=bar\n# user comment\n"
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	proxy := "http://127.0.0.1:27892"
	if err := UpsertManagedEnv(path, proxy, proxy, DefaultNoProxy); err != nil {
		t.Fatal(err)
	}
	body := string(readTestFile(t, path))
	if !strings.Contains(body, "export FOO=bar") || !strings.Contains(body, "# user comment") {
		t.Fatalf("user lines lost: %s", body)
	}
	if strings.Count(body, "# >>> proxy-box managed env >>>") != 1 || strings.Count(body, "# <<< proxy-box managed env <<<") != 1 {
		t.Fatalf("markers = %s", body)
	}
	if !strings.Contains(body, `export HTTP_PROXY="http://127.0.0.1:27892"`) {
		t.Fatalf("proxy line missing: %s", body)
	}
	bak := string(readTestFile(t, path+".proxy-box.bak"))
	if bak != original {
		t.Fatalf("backup = %q", bak)
	}
	got := ReadManagedEnv(path)
	if got["HTTP_PROXY"] != proxy || got["HTTPS_PROXY"] != proxy || got["NO_PROXY"] != DefaultNoProxy {
		t.Fatalf("managed = %#v", got)
	}
	if err := UpsertManagedEnv(path, proxy, proxy, DefaultNoProxy); err != nil {
		t.Fatal(err)
	}
	again := string(readTestFile(t, path))
	if again != body || strings.Count(again, envBlockStart) != 1 {
		t.Fatal("second upsert duplicated the block")
	}
	if bak := string(readTestFile(t, path+".proxy-box.bak")); bak != original {
		t.Fatalf("unchanged upsert rewrote backup: %q", bak)
	}

	other := "http://127.0.0.1:9"
	if err := UpsertManagedEnv(path, other, other, DefaultNoProxy); err != nil {
		t.Fatal(err)
	}
	if got := ReadManagedEnv(path); got["HTTP_PROXY"] != other {
		t.Fatalf("updated = %#v", got)
	}
	if strings.Count(string(readTestFile(t, path)), envBlockStart) != 1 {
		t.Fatal("update left two blocks")
	}

	if err := RemoveManagedEnv(path); err != nil {
		t.Fatal(err)
	}
	left := string(readTestFile(t, path))
	if strings.Contains(left, "proxy-box managed env") || strings.Contains(left, "HTTP_PROXY") {
		t.Fatalf("block remained: %s", left)
	}
	if !strings.Contains(left, "export FOO=bar") || !strings.Contains(left, "# user comment") {
		t.Fatalf("user lines lost on remove: %s", left)
	}
	if err := RemoveManagedEnv(path); err != nil {
		t.Fatal(err)
	}
	if string(readTestFile(t, path)) != left {
		t.Fatal("second remove changed the file")
	}
}

func TestCommentedManagedBlockKeepsToml(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.toml")
	original := "model = \"gpt\"\n"
	if err := os.WriteFile(path, []byte(original), 0644); err != nil {
		t.Fatal(err)
	}
	proxy := "http://127.0.0.1:27892"
	if err := upsertManagedBlock(path, commentedProxyLines(proxy, proxy, DefaultNoProxy)); err != nil {
		t.Fatal(err)
	}
	body := string(readTestFile(t, path))
	if !strings.Contains(body, "model = \"gpt\"") || strings.Count(body, envBlockStart) != 1 {
		t.Fatalf("toml = %s", body)
	}
	got := ReadManagedEnv(path)
	if got["HTTPS_PROXY"] != proxy || got["NO_PROXY"] != DefaultNoProxy {
		t.Fatalf("commented env = %#v", got)
	}
	if err := RemoveManagedEnv(path); err != nil {
		t.Fatal(err)
	}
	left := string(readTestFile(t, path))
	if !strings.Contains(left, "model = \"gpt\"") || strings.Contains(left, "proxy-box managed env") {
		t.Fatalf("after remove = %s", left)
	}
}

func readTestFile(t *testing.T, path string) []byte {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return body
}
