package clashscript

import (
	"runtime"

	"proxy-box/internal/brand"
)

// RestrictedRegionFilter is the mihomo exclude-filter shared by the AI groups.
const RestrictedRegionFilter = `(?i)香港|🇭🇰|Hong Kong|港\d|hktj|hkbn|hkt|澳门|🇲🇴|Macau|中国|大陆|🇨🇳|China|俄罗斯|🇷🇺|Russia|(^|[^a-z])(hk|mo|cn|ru)([^a-z]|$)|剩余|流量|到期|官网|套餐|重置|订阅|网址`

// InfoNodeExcludeFilter drops subscription info pseudo-nodes from everyday groups.
const InfoNodeExcludeFilter = `(?i)剩余|流量|到期|官网|套餐|重置|订阅|网址|失联|群|邀请|距离|下次|说明|过期|维护|故障|通知`

// Group and listener names come from the active build profile.
var (
	AIGroupName           = brand.Current().AIGroupName
	AIAutoName            = brand.Current().AIAutoName
	SpeedTestGroupName    = brand.Current().SpeedTestGroupName
	DedicatedListenerName = brand.Current().DedicatedListenerName
	SpeedTestListenerName = brand.Current().SpeedTestListenerName
)

// AppIDs is the stable order used when rendering rules and listing enabled apps.
var AppIDs = []string{"cursor", "antigravity", "claude_code", "codex"}

// AppRuleSet is the process and domain rules for one AI app.
type AppRuleSet struct {
	ID             string
	Processes      []string
	DomainSuffixes []string
}

// AppRules maps an app id to the rules that send it through 🤖 AI-IDE.
// Processes are filled for the current GOOS and GOARCH.
var AppRules = map[string]AppRuleSet{
	"cursor": {
		ID:             "cursor",
		DomainSuffixes: []string{"cursor.sh", "cursor.com", "cursorapi.com", "cursor-cdn.com"},
	},
	"antigravity": {
		ID: "antigravity",
		DomainSuffixes: []string{
			"antigravity.google", "antigravity-unleash.goog",
			"generativelanguage.googleapis.com", "cloudcode-pa.googleapis.com",
			"alkalimakersuite-pa.clients6.google.com", "aistudio.google.com",
			"ai.google.dev", "googleapis.com",
		},
	},
	"claude_code": {
		ID:             "claude_code",
		DomainSuffixes: []string{"anthropic.com", "claude.ai", "claude.com"},
	},
	"codex": {
		ID:             "codex",
		DomainSuffixes: []string{"openai.com", "chatgpt.com", "oaistatic.com", "oaiusercontent.com"},
	},
}

var processNamesByOS = map[string]map[string][]string{
	"windows": {
		"cursor":      {"Cursor.exe"},
		"antigravity": {"Antigravity.exe", "language_server_windows_x64.exe", "language_server_windows_arm64.exe", "agy.exe"},
		"claude_code": {"claude.exe"},
		"codex":       {"codex.exe", "Codex.exe", "codex-plus-plus.exe"},
	},
	"darwin": {
		"cursor":      {"Cursor", "Cursor Helper", "Cursor Helper (Plugin)"},
		"antigravity": {"Antigravity", "Antigravity Helper", "language_server_macos_arm", "language_server_macos_x64", "agy"},
		"claude_code": {"claude"},
		"codex":       {"codex", "Codex"},
	},
	"linux": {
		"cursor":      {"cursor"},
		"antigravity": {"antigravity", "language_server_linux_x64", "language_server_linux_arm", "agy"},
		"claude_code": {"claude"},
		"codex":       {"codex"},
	},
}

func init() {
	for _, id := range AppIDs {
		set := AppRules[id]
		set.Processes = ProcessNames(runtime.GOOS, runtime.GOARCH, id)
		AppRules[id] = set
	}
}

// ProcessNames returns the PROCESS-NAME values for one app on a target.
// goarch selects the six supported targets. The names themselves follow GOOS.
func ProcessNames(goos, goarch, id string) []string {
	if !knownTarget(goos, goarch) {
		return nil
	}
	src := processNamesByOS[goos][id]
	if len(src) == 0 {
		return nil
	}
	out := make([]string, len(src))
	copy(out, src)
	return out
}

// OwnProcess is the Proxy Box executable name on a target.
func OwnProcess(goos, goarch string) string {
	if !knownTarget(goos, goarch) {
		return ""
	}
	if brand.Stealth() {
		return brand.Current().HostBinaryName
	}
	return brand.OfficialFor(goos).HostBinaryName
}

func knownTarget(goos, goarch string) bool {
	switch goarch {
	case "amd64", "arm64":
	default:
		return false
	}
	switch goos {
	case "windows", "darwin", "linux":
		return true
	default:
		return false
	}
}
