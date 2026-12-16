// Package appdiscover groups running processes into applications.
package appdiscover

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
)

var idRe = regexp.MustCompile(`[^a-z0-9_-]+`)
var winAppVer = regexp.MustCompile(`(?i)^app-\d+(?:\.\d+)*$`)

// RawProcess is one live process before grouping.
type RawProcess struct {
	PID  int
	Name string
	Path string
}

// DiscoveredApp is one application row.
type DiscoveredApp struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ExeName      string   `json:"exeName"`
	ExePath      string   `json:"exePath"`
	AppRoot      string   `json:"appRoot"`
	MatchMode    string   `json:"matchMode"`
	ProcessCount int      `json:"processCount"`
	Executables  []string `json:"executables,omitempty"`
	counts       map[string]int
	paths        map[string]string
	Running      bool   `json:"running"`
	BuiltinID    string `json:"builtinId,omitempty"`
}

// Aggregate groups processes for goos. goos is windows, darwin, or linux.
func Aggregate(goos string, procs []RawProcess) []DiscoveredApp {
	groups := map[string]*DiscoveredApp{}
	for _, proc := range procs {
		path := strings.TrimSpace(proc.Path)
		name := strings.TrimSpace(proc.Name)
		if name == "" && path != "" {
			name = filepath.Base(path)
		}
		if name == "" || dropped(goos, name, path) {
			continue
		}
		root, mode := classify(goos, path)
		exe := name
		if path != "" {
			exe = filepath.Base(path)
		}
		key := mode + "\x00" + strings.ToLower(root)
		if mode == "name" {
			key = "name\x00" + strings.ToLower(exe)
		}
		app := groups[key]
		if app == nil {
			id := stableID(exe, root, mode)
			app = &DiscoveredApp{
				counts:    make(map[string]int),
				paths:     make(map[string]string),
				ID:        id,
				Name:      displayName(exe),
				ExeName:   exe,
				ExePath:   path,
				AppRoot:   root,
				MatchMode: mode,
				Running:   true,
				BuiltinID: builtinID(goos, exe),
			}
			groups[key] = app
		}
		app.ProcessCount++
		member := strings.ToLower(exe)
		app.counts[member]++
		if app.paths[member] == "" {
			app.paths[member] = path
		}
		if app.counts[member] == 1 {
			app.Executables = append(app.Executables, exe)
		}
		if app.ExePath == "" || preferExecutable(root, exe, app.ExeName) {
			app.Name = displayName(exe)
			app.ExeName = exe
			app.ExePath = path
			app.BuiltinID = builtinID(goos, exe)
		}
	}
	out := make([]DiscoveredApp, 0, len(groups))
	for _, app := range groups {
		sort.Strings(app.Executables)
		out = append(out, *app)
	}
	sort.Slice(out, func(i, j int) bool {
		ni := strings.ToLower(out[i].Name)
		nj := strings.ToLower(out[j].Name)
		if ni != nj {
			return ni < nj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// Prefer the executable named after its installation folder to an updater or helper.
func preferExecutable(root, candidate, current string) bool {
	base := strings.TrimSuffix(strings.ToLower(filepath.Base(root)), ".app")
	matches := func(exe string) bool { return strings.ToLower(displayName(exe)) == base }
	if matches(candidate) != matches(current) {
		return matches(candidate)
	}
	if len(candidate) != len(current) {
		return len(candidate) < len(current)
	}
	return candidate < current
}

// FromPath classifies one executable the user picked.
func FromPath(goos, exePath string) (DiscoveredApp, error) {
	exePath = strings.TrimSpace(exePath)
	if exePath == "" {
		return DiscoveredApp{}, errors.New("路径为空")
	}
	name := filepath.Base(exePath)
	if name == "" || name == "." || name == string(filepath.Separator) {
		return DiscoveredApp{}, errors.New("不是可执行文件")
	}
	apps := Aggregate(goos, []RawProcess{{Name: name, Path: exePath}})
	if len(apps) == 0 {
		return DiscoveredApp{}, errors.New("这个文件不能加入应用分流")
	}
	apps[0].Running = false
	apps[0].ProcessCount = 0
	return apps[0], nil
}

// Merge uses the saved match scope even if process permissions have changed.
// A process previously known by name can now be part of a directory group.
func Merge(running []DiscoveredApp, saved []configstore.AppRouteRule) []DiscoveredApp {
	if len(saved) == 0 {
		return running
	}
	byName := map[string]*DiscoveredApp{}
	reserved := map[string]bool{}
	rows := make([]DiscoveredApp, len(saved))
	for i, rule := range saved {
		reserved[rule.ID] = true
		rows[i] = DiscoveredApp{ID: rule.ID, Name: rule.Name, ExeName: rule.ExeName, AppRoot: rule.AppRoot,
			MatchMode: rule.MatchMode, BuiltinID: builtinID(runtime.GOOS, rule.ExeName)}
		if rule.MatchMode == "name" {
			byName[strings.ToLower(rule.ExeName)] = &rows[i]
		}
	}
	var out []DiscoveredApp
	for _, live := range running {
		dirMatched := false
		for i, rule := range saved {
			if rule.MatchMode != "dir" || rule.AppRoot == "" {
				continue
			}
			root := strings.ToLower(filepath.Clean(rule.AppRoot))
			inDir := strings.HasPrefix(strings.ToLower(filepath.Clean(live.ExePath)), root+string(filepath.Separator))
			if !inDir && !(live.MatchMode == "dir" && strings.EqualFold(filepath.Clean(live.AppRoot), root)) {
				continue
			}
			row := &rows[i]
			row.Running = live.Running
			row.ProcessCount += live.ProcessCount
			row.Executables = append(row.Executables, live.Executables...)
			if row.ExePath == "" || strings.EqualFold(row.ExeName, live.ExeName) {
				row.ExePath = live.ExePath
			}
			if row.ExeName == "" {
				row.ExeName, row.BuiltinID = live.ExeName, live.BuiltinID
			}
			if row.Name == "" {
				row.Name = live.Name
			}
			dirMatched = true
		}
		members := live.Executables
		if len(members) == 0 {
			members = []string{live.ExeName}
		}
		var remaining []string
		for _, exe := range members {
			key := strings.ToLower(exe)
			row := byName[key]
			if row == nil {
				remaining = append(remaining, exe)
				continue
			}
			n := live.counts[key]
			if len(members) == 1 {
				n = live.ProcessCount
			}
			row.ProcessCount += n
			row.Running = row.Running || live.Running
			row.Executables = []string{row.ExeName}
			if row.Name == "" {
				row.Name = displayName(exe)
			}
			if row.ExePath == "" {
				row.ExePath = live.paths[key]
				if row.ExePath == "" && strings.EqualFold(exe, live.ExeName) {
					row.ExePath = live.ExePath
				}
			}
			live.ProcessCount -= n
		}
		if dirMatched || len(remaining) == 0 {
			continue
		}
		if len(remaining) != len(members) {
			live.Executables = remaining
			live.ExeName = remaining[0]
			for _, exe := range remaining[1:] {
				if preferExecutable(live.AppRoot, exe, live.ExeName) {
					live.ExeName = exe
				}
			}
			live.ExePath = live.paths[strings.ToLower(live.ExeName)]
			live.Name = displayName(live.ExeName)
			live.BuiltinID = builtinID(runtime.GOOS, live.ExeName)
		}
		if reserved[live.ID] {
			live.ID = hashedName(live.ExeName)
		}
		out = append(out, live)
	}
	return append(out, rows...)
}

func dropped(goos, name, path string) bool {
	base := strings.ToLower(strings.TrimSpace(name))
	lowPath := strings.ToLower(filepath.ToSlash(strings.TrimSpace(path)))
	if base == "" || strings.HasPrefix(base, "[") {
		return true
	}
	if strings.HasPrefix(base, "proxybox") || base == "mihomo" || base == "mihomo.exe" || base == "proxy-box" {
		return true
	}
	if strings.Contains(lowPath, "/proxybox.app/") || strings.Contains(lowPath, "proxybox.app/") {
		return true
	}
	switch goos {
	case "windows":
		return windowsDropped(base, lowPath)
	case "darwin":
		if lowPath == "" {
			return true
		}
		return strings.HasPrefix(lowPath, "/system/") ||
			strings.HasPrefix(lowPath, "/usr/libexec/") ||
			strings.HasPrefix(lowPath, "/sbin/") ||
			strings.HasPrefix(lowPath, "/library/apple/")
	default:
		if lowPath == "" {
			return true
		}
		if strings.HasPrefix(lowPath, "/lib/") ||
			strings.HasPrefix(lowPath, "/sbin/") ||
			strings.HasPrefix(lowPath, "/usr/sbin/") ||
			strings.Contains(base, "systemd") ||
			base == "dbus" || base == "dbus-daemon" || base == "xorg" {
			return true
		}
		return false
	}
}

func windowsDropped(base, lowPath string) bool {
	// A normal user may only have the executable name of an elevated app.
	if lowPath == "" && !strings.HasSuffix(base, ".exe") {
		return true
	}
	switch base {
	case "system", "secure system", "registry", "memory compression",
		"smss.exe", "csrss.exe", "wininit.exe", "services.exe", "winlogon.exe", "lsass.exe",
		"fontdrvhost.exe", "svchost.exe", "dwm.exe", "conhost.exe", "openconsole.exe",
		"sihost.exe", "taskhostw.exe", "ctfmon.exe", "audiodg.exe", "spoolsv.exe",
		"dllhost.exe", "wmiprvse.exe", "runtimebroker.exe", "searchhost.exe", "searchapp.exe",
		"searchindexer.exe", "explorer.exe", "shellexperiencehost.exe", "startmenuexperiencehost.exe",
		"textinputhost.exe", "applicationframehost.exe", "backgroundtaskhost.exe",
		"lockapp.exe", "widgets.exe", "widgetservice.exe", "phoneexperiencehost.exe",
		"msedgewebview2.exe", "crashpad_handler.exe", "smartscreen.exe", "msmpeng.exe",
		"securityhealthservice.exe", "securityhealthsystray.exe", "nissrv.exe",
		"googleupdate.exe", "microsoftedgeupdate.exe", "officeclicktorun.exe":
		return true
	}
	for _, part := range []string{
		"/programdata/microsoft/",
		"/microsoft/edgewebview/",
	} {
		if strings.Contains(lowPath, part) {
			return true
		}
	}
	return false
}

func classify(goos, path string) (root, mode string) {
	if path == "" {
		return "", "name"
	}
	clean := filepath.Clean(path)
	switch goos {
	case "windows":
		return classifyWindows(clean)
	case "darwin":
		return classifyDarwin(clean)
	default:
		return classifyLinux(clean)
	}
}

func classifyWindows(path string) (string, string) {
	if path == "" {
		return "", "name"
	}
	dir := filepath.Dir(path)
	low := strings.ToLower(filepath.ToSlash(dir))
	if strings.Contains(low+"/", "/windows/") {
		return dir, "name"
	}
	for {
		if clashscript.SharedAppRoot(dir) {
			return filepath.Dir(path), "name"
		}
		base := strings.ToLower(filepath.Base(dir))
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		if base == "bin" || base == "resources" || base == "app" || winAppVer.MatchString(base) {
			dir = parent
			continue
		}
		break
	}
	if dir == "" || dir == "." {
		return filepath.Dir(path), "name"
	}
	return dir, "dir"
}

func classifyDarwin(path string) (string, string) {
	slash := filepath.ToSlash(path)
	low := strings.ToLower(slash)
	if i := strings.Index(low, ".app/contents/"); i >= 0 {
		return slash[:i+4], "dir"
	}
	dir := filepath.ToSlash(filepath.Dir(path))
	lowDir := strings.ToLower(dir)
	for _, bin := range []string{"/opt/homebrew/bin", "/usr/local/bin"} {
		if lowDir == bin {
			return dir, "name"
		}
	}
	if strings.HasSuffix(lowDir, "/.local/bin") {
		return dir, "name"
	}
	if path == "" {
		return "", "name"
	}
	return dir, "dir"
}

func classifyLinux(path string) (string, string) {
	slash := filepath.ToSlash(path)
	low := strings.ToLower(slash)
	dir := filepath.ToSlash(filepath.Dir(path))
	lowDir := strings.ToLower(dir)
	for _, bin := range []string{"/usr/bin", "/usr/local/bin", "/bin", "/usr/lib", "/usr/local/lib", "/opt"} {
		if lowDir == bin {
			return dir, "name"
		}
	}
	if strings.HasSuffix(lowDir, "/.local/bin") {
		return dir, "name"
	}
	if strings.HasPrefix(low, "/opt/") {
		parts := strings.Split(strings.TrimPrefix(slash, "/"), "/")
		if len(parts) >= 2 {
			return "/" + parts[0] + "/" + parts[1], "dir"
		}
	}
	if path == "" {
		return "", "name"
	}
	return dir, "dir"
}

func displayName(exe string) string {
	base := exe
	ext := filepath.Ext(base)
	if ext != "" {
		base = strings.TrimSuffix(base, ext)
	}
	if base == "" {
		return exe
	}
	return base
}

func stableID(exe, root, mode string) string {
	if mode == "dir" && root != "" {
		sum := sha256.Sum256([]byte(strings.ToLower(filepath.Clean(root))))
		return "dir_" + hex.EncodeToString(sum[:12])
	}
	base := strings.ToLower(displayName(exe))
	id := strings.Trim(idRe.ReplaceAllString(base, "_"), "_")
	if id == "" || id != base || len(id) > 48 || (filepath.Ext(exe) != "" && !strings.EqualFold(filepath.Ext(exe), ".exe")) {
		return hashedName(exe)
	}
	return id
}

func hashedName(exe string) string {
	sum := sha256.Sum256([]byte(strings.ToLower(exe)))
	return "exe_" + hex.EncodeToString(sum[:12])
}

func builtinID(goos, exe string) string {
	if goos == "" {
		goos = runtime.GOOS
	}
	want := strings.ToLower(exe)
	for _, id := range clashscript.AppIDs {
		for _, name := range clashscript.ProcessNames(goos, "amd64", id) {
			if strings.ToLower(name) == want {
				return id
			}
		}
	}
	return ""
}
