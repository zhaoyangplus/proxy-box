package core

import (
	"fmt"
	"net"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"proxy-box/internal/brand"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

const (
	DefaultMixedPort       = 27890
	DefaultControllerPort  = 27891
	DefaultAIDedicatedPort = 27892
	DefaultSpeedTestPort   = 27893

	ModeRule   = "rule"
	ModeGlobal = "global"
	ModeDirect = "direct"

	ProxyGroupName = "PROXY"
	DirectName     = "DIRECT"

	healthURL = mihomo.TestURL
)

// BrowsingAutoName is the everyday auto-selector group name for the active profile.
var BrowsingAutoName = brand.Current().BrowsingAutoName

var providerIDRe = regexp.MustCompile(`^[a-z0-9_-]+$`)

// ConfigParams is the input Render and Manager accept.
// GeoReady is true only when geoip.metadb and GeoSite.dat are already in the core directory.
type ConfigParams struct {
	MixedPort       int
	ControllerPort  int
	AIDedicatedPort int
	SpeedTestPort   int
	FixedPorts      bool
	Secret          string
	Mode            string
	BypassCN        bool
	GeoReady        bool
	EnabledAIApps   []string
	HostProcessName string // actual app basename, if it was launched under a non-default name
	TunEnabled      bool
	TunStack        string
	DNSMode         string
	StoreSelected   *bool // nil uses the application default
	AppRoutes       []AppRoute
	SiteRoutes      []clashscript.SiteRoute
	Chains          []clashscript.Chain
}

// AppRoute is one custom process policy rendered into mihomo rules.
type AppRoute struct {
	ID        string
	Name      string
	ExeName   string
	AppRoot   string
	MatchMode string
	Policy    string
	Node      string
	Provider  string
	ChainID   string
	Enabled   bool
}

// ProviderSpec is one subscription file the core should load.
// Filter is copied into the mihomo proxy-provider filter.
type ProviderSpec struct {
	ID      string
	Name    string
	Filter  string
	Enabled bool
}

// NodePrefix is part of the controller's node name only when multiple feeds are enabled.
func (p ProviderSpec) NodePrefix(enabled int) string {
	if enabled < 2 {
		return ""
	}
	name := p.Name
	if name == "" {
		name = p.ID
	}
	return "[" + name + "] "
}

// Ports are the listeners a running core actually bound.
type Ports struct {
	Mixed       int
	Controller  int
	AIDedicated int
	SpeedTest   int
}

// Render writes a mihomo config. Ports of 0 become the defaults.
// Geo rules are emitted only when BypassCN and GeoReady are both true.
func Render(params ConfigParams, providers []ProviderSpec) (string, error) {
	return renderConfig(params, providers, "")
}

// Only controller requests may supply a provider key. Render is always disk-safe.
func renderConfig(params ConfigParams, providers []ProviderSpec, providerKey string) (string, error) {
	params, err := normalizeParams(params)
	if err != nil {
		return "", err
	}
	enabled, err := enabledProviders(providers)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	fmt.Fprintf(&b, "mixed-port: %d\n", params.MixedPort)
	b.WriteString("allow-lan: false\n")
	fmt.Fprintf(&b, "bind-address: %s\n", yamlSingle("127.0.0.1"))
	fmt.Fprintf(&b, "mode: %s\n", params.Mode)
	b.WriteString("find-process-mode: always\n")
	b.WriteString("unified-delay: true\n")
	b.WriteString("tcp-concurrent: true\n")
	b.WriteString("keep-alive-interval: 30\n")
	writeCoreActivityDefaults(&b)
	fmt.Fprintf(&b, "external-controller: %s\n", yamlSingle(fmt.Sprintf("127.0.0.1:%d", params.ControllerPort)))
	fmt.Fprintf(&b, "secret: %s\n", yamlSingle(params.Secret))
	writeDNSAndTUN(&b, params)
	storeSelected := brand.Current().StoreSelected
	if params.StoreSelected != nil {
		storeSelected = *params.StoreSelected
	}
	fmt.Fprintf(&b, "profile:\n  store-selected: %t\n", storeSelected)
	b.WriteString("listeners:\n")
	custom, err := customRouting(params)
	if err != nil {
		return "", err
	}
	var dedicatedRule, speedTestRule string
	hasProtected := len(custom.protected) > 0
	if params.Mode == ModeRule && (hasProtected || len(custom.ordinary) > 0) {
		dedicatedRule = "pb-dedicated"
	}
	if hasProtected {
		speedTestRule = "pb-speedtest"
	}
	writeListener(&b, clashscript.DedicatedListenerName, params.AIDedicatedPort, true, mihomo.AIGroupName, dedicatedRule)
	writeListener(&b, clashscript.SpeedTestListenerName, params.SpeedTestPort, false, clashscript.SpeedTestGroupName, speedTestRule)
	writeProviders(&b, enabled, providerKey)
	plans, err := planChains(params.Chains, enabled)
	if err != nil {
		return "", err
	}
	for _, plan := range plans {
		plan.writeProviders(&b, providerKey)
	}
	writeGroups(&b, enabled, plans, hasProtected)
	for _, plan := range plans {
		plan.writeGroups(&b)
	}
	for _, pin := range custom.pins {
		pin.write(&b, enabled)
	}
	writeRule := func(indent, rule string) {
		fmt.Fprintf(&b, "%s- %s\n", indent, yamlSingle(rule))
		// A selector that cannot forward UDP is skipped by mihomo. Never let
		// those packets fall through a proxy-only or chained route to another exit.
		i := strings.LastIndexByte(rule, ',')
		if i < 0 {
			return
		}
		target := rule[i+1:]
		if target == proxyOnlyGroupName || (len(plans) > 0 && (target == ProxyGroupName || target == mihomo.AIGroupName || strings.HasPrefix(target, clashscript.ChainPrefix))) {
			fmt.Fprintf(&b, "%s- %s\n", indent, yamlSingle(rule[:i+1]+"REJECT"))
		}
	}
	if dedicatedRule != "" {
		b.WriteString("sub-rules:\n  " + dedicatedRule + ":\n")
		for _, line := range custom.protected {
			writeRule("    ", line)
		}
		for _, line := range custom.ordinary {
			writeRule("    ", line)
		}
		writeRule("    ", "MATCH,"+mihomo.AIGroupName)
	}
	if speedTestRule != "" {
		b.WriteString("  " + speedTestRule + ":\n")
		for _, line := range custom.protected {
			writeRule("    ", line)
		}
		writeRule("    ", "MATCH,"+clashscript.SpeedTestGroupName)
	}
	b.WriteString("rules:\n")
	for _, rule := range rulesWithCustom(params.EnabledAIApps, custom, params.BypassCN, params.GeoReady, params.HostProcessName) {
		writeRule("  ", rule)
	}
	return b.String(), nil
}

func writeCoreActivityDefaults(b *strings.Builder) {
	p := brand.Current()
	if p.SilentLogs {
		b.WriteString("log-level: silent\n")
	}
	if p.DisableGeoAutoUpdate {
		b.WriteString("geo-auto-update: false\n")
	}
}

func protectedBootstrapConfig(port int, secret string) string {
	var b strings.Builder
	writeCoreActivityDefaults(&b)
	fmt.Fprintf(&b, "external-controller: '127.0.0.1:%d'\nsecret: %s\n", port, yamlSingle(secret))
	return b.String()
}

func normalizeParams(p ConfigParams) (ConfigParams, error) {
	if p.MixedPort == 0 {
		p.MixedPort = DefaultMixedPort
	}
	if p.ControllerPort == 0 {
		p.ControllerPort = DefaultControllerPort
	}
	if p.AIDedicatedPort == 0 {
		p.AIDedicatedPort = DefaultAIDedicatedPort
	}
	if p.SpeedTestPort == 0 {
		p.SpeedTestPort = DefaultSpeedTestPort
	}
	ports := []int{p.MixedPort, p.ControllerPort, p.AIDedicatedPort, p.SpeedTestPort}
	for _, port := range ports {
		if port < 1 || port > 65535 {
			return p, fmt.Errorf("port %d out of range", port)
		}
	}
	seenPort := map[int]bool{}
	for _, port := range ports {
		if seenPort[port] {
			return p, fmt.Errorf("mixed, controller, ai, and speedtest ports must differ")
		}
		seenPort[port] = true
	}
	if strings.ContainsAny(p.Secret, "\r\n") {
		return p, fmt.Errorf("secret contains a newline")
	}
	mode, err := normalizeMode(p.Mode, true)
	if err != nil {
		return p, err
	}
	p.Mode = mode
	if mode != ModeRule && p.HasProxyOnlyRoutes() {
		return p, ErrProxyOnlyRequiresRule
	}
	switch strings.ToLower(strings.TrimSpace(p.TunStack)) {
	case "", "mixed":
		p.TunStack = "mixed"
	case "system", "gvisor":
		p.TunStack = strings.ToLower(strings.TrimSpace(p.TunStack))
	default:
		return p, fmt.Errorf("tun stack %q", p.TunStack)
	}
	dnsMode := strings.ToLower(strings.TrimSpace(p.DNSMode))
	switch dnsMode {
	case "":
		p.DNSMode = brand.Current().DNSMode
	case "fake-ip", "redir-host":
		p.DNSMode = dnsMode
	default:
		return p, fmt.Errorf("unsupported TUN DNS mode %q", p.DNSMode)
	}
	return p, nil
}

func writeDNSAndTUN(b *strings.Builder, p ConfigParams) {
	if !p.TunEnabled {
		b.WriteString("dns:\n  enable: false\n")
		return
	}
	b.WriteString("dns:\n")
	b.WriteString("  enable: true\n")
	fmt.Fprintf(b, "  enhanced-mode: %s\n", p.DNSMode)
	if p.DNSMode == "fake-ip" {
		b.WriteString("  fake-ip-range: 198.18.0.1/16\n")
		b.WriteString("  fake-ip-filter:\n")
		for _, item := range []string{"*.lan", "*.local", "+.msftconnecttest.com", "+.msftncsi.com", "localhost.ptlogin2.qq.com", "time.*.com", "ntp.*.com", "+.stun.*.*", "+.stun.*.*.*"} {
			fmt.Fprintf(b, "    - %s\n", yamlSingle(item))
		}
	}
	b.WriteString("  default-nameserver:\n    - 223.5.5.5\n    - 119.29.29.29\n")
	b.WriteString("  nameserver:\n    - https://doh.pub/dns-query\n    - https://dns.alidns.com/dns-query\n")
	b.WriteString("tun:\n")
	b.WriteString("  enable: true\n")
	fmt.Fprintf(b, "  stack: %s\n", p.TunStack)
	if name := brand.Current().TunInterfaceName; name != "" {
		if runtime.GOOS == "linux" {
			fmt.Fprintf(b, "  device: %s\n", yamlSingle(name))
		} else {
			fmt.Fprintf(b, "  interface-name: %s\n", yamlSingle(name))
		}
	}
	b.WriteString("  auto-route: true\n")
	b.WriteString("  auto-detect-interface: true\n")
	b.WriteString("  dns-hijack:\n    - any:53\n    - tcp://any:53\n")
	b.WriteString("  strict-route: false\n")
	b.WriteString("  route-exclude-address:\n")
	for _, cidr := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16"} {
		fmt.Fprintf(b, "    - %s\n", cidr)
	}
}

// InvalidModeError is an empty mode or a mode other than rule, global, or direct.
type InvalidModeError struct {
	Mode string
}

func (e *InvalidModeError) Error() string {
	if e == nil || e.Mode == "" {
		return "mode is empty"
	}
	return fmt.Sprintf("mode %q", e.Mode)
}

func normalizeMode(mode string, emptyMeansRule bool) (string, error) {
	mode = strings.TrimSpace(mode)
	if mode == "" {
		if emptyMeansRule {
			return ModeRule, nil
		}
		return "", &InvalidModeError{}
	}
	switch mode {
	case ModeRule, ModeGlobal, ModeDirect:
		return mode, nil
	default:
		return "", &InvalidModeError{Mode: mode}
	}
}

func enabledProviders(in []ProviderSpec) ([]ProviderSpec, error) {
	seen := map[string]bool{}
	var out []ProviderSpec
	for _, p := range in {
		if !p.Enabled {
			continue
		}
		if !providerIDRe.MatchString(p.ID) {
			return nil, fmt.Errorf("provider id %q", p.ID)
		}
		if seen[p.ID] {
			return nil, fmt.Errorf("duplicate provider id %q", p.ID)
		}
		seen[p.ID] = true
		out = append(out, p)
	}
	return out, nil
}

func writeProviderFile(b *strings.Builder, name, id, key string) {
	fmt.Fprintf(b, "  %s:\n    type: file\n    path: providers/%s.txt\n", yamlSingle(name), id)
	if key != "" {
		fmt.Fprintf(b, "    age-secret-key: %s\n", yamlSingle(key))
	}
}

func writeProviders(b *strings.Builder, providers []ProviderSpec, providerKey string) {
	if len(providers) == 0 {
		return
	}
	b.WriteString("proxy-providers:\n")
	for _, p := range providers {
		writeProviderFile(b, p.ID, p.ID, providerKey)
		if p.Filter != "" {
			fmt.Fprintf(b, "    filter: %s\n", yamlSingle(p.Filter))
		}
		if prefix := p.NodePrefix(len(providers)); prefix != "" {
			fmt.Fprintf(b, "    override:\n      additional-prefix: %s\n", yamlSingle(prefix))
		}
	}
}

func writeListener(b *strings.Builder, name string, port int, udp bool, proxy, rule string) {
	key, target := "proxy", proxy
	if rule != "" {
		key, target = "rule", rule
	}
	fmt.Fprintf(b, "  - name: %s\n    type: mixed\n    port: %d\n    listen: '127.0.0.1'\n    udp: %t\n    %s: %s\n",
		yamlSingle(name), port, udp, key, yamlSingle(target))
}

func writeGroups(b *strings.Builder, providers []ProviderSpec, chains []chainPlan, hasProtected bool) {
	ids := make([]string, len(providers))
	for i, p := range providers {
		ids[i] = p.ID
	}
	fallback := len(providers) == 0
	b.WriteString("proxy-groups:\n")
	var allChains []string
	var dedicated []string
	for _, p := range chains {
		allChains = append(allChains, p.chain.Group())
		if !mihomo.IsRestrictedNodeName(p.chain.Hops[len(p.chain.Hops)-1].Node) {
			dedicated = append(dedicated, p.chain.Group())
		}
	}
	writeGroup(b, ProxyGroupName, "select", append([]string{BrowsingAutoName, DirectName}, allChains...), ids, "", clashscript.InfoNodeExcludeFilter)
	autoProxies := []string(nil)
	if fallback {
		autoProxies = []string{DirectName}
	}
	autoType, autoURL := "url-test", healthURL
	if brand.Stealth() {
		// mihomo turns interval: 0 into 300s for url-test's static proxies.
		// In Privacy, node probes are exclusively initiated by the app.
		autoType, autoURL = "select", ""
	}
	writeGroup(b, BrowsingAutoName, autoType, autoProxies, ids, autoURL, clashscript.InfoNodeExcludeFilter)
	aiProxies := []string{mihomo.AIAutoName}
	if fallback {
		aiProxies = append(aiProxies, DirectName)
	}
	writeGroup(b, mihomo.AIGroupName, "select", append(aiProxies, dedicated...), ids, "", clashscript.RestrictedRegionFilter)
	aiAutoProxies := []string(nil)
	if fallback {
		aiAutoProxies = []string{DirectName}
	}
	writeGroup(b, mihomo.AIAutoName, autoType, aiAutoProxies, ids, autoURL, clashscript.RestrictedRegionFilter)
	writeGroup(b, clashscript.SpeedTestGroupName, "select", append([]string{DirectName}, allChains...), ids, "", clashscript.InfoNodeExcludeFilter)
	if hasProtected {
		var rejectOnly []string
		if fallback {
			rejectOnly = []string{"REJECT"}
		}
		// Only provider nodes may be selected here, not the ordinary groups
		// (which can select DIRECT) or any pass-through adapter from a provider.
		writeGroup(b, proxyOnlyGroupName, "select", rejectOnly, ids, "", clashscript.InfoNodeExcludeFilter)
		fmt.Fprintf(b, "    exclude-type: %s\n    empty-fallback: REJECT\n    hidden: true\n", yamlSingle(proxyOnlyExcludeType))
	}
}

func writeGroup(b *strings.Builder, name, typ string, proxies, use []string, url, excludeFilter string) {
	fmt.Fprintf(b, "  - name: %s\n    type: %s\n", yamlSingle(name), typ)
	if len(proxies) > 0 {
		b.WriteString("    proxies:\n")
		for _, p := range proxies {
			fmt.Fprintf(b, "      - %s\n", yamlSingle(p))
		}
	}
	if len(use) > 0 {
		b.WriteString("    use:\n")
		for _, id := range use {
			fmt.Fprintf(b, "      - %s\n", yamlSingle(id))
		}
	}
	if url != "" {
		// Keep the standard profile's existing URL-test configuration.
		fmt.Fprintf(b, "    url: %s\n    interval: 0\n    lazy: true\n", yamlSingle(url))
	}
	if excludeFilter != "" {
		fmt.Fprintf(b, "    exclude-filter: %s\n", yamlSingle(excludeFilter))
	}
}

func renderRules(enabled []string, routes []AppRoute, bypassCN, geoReady bool) []string {
	custom, _ := customRouting(ConfigParams{AppRoutes: routes})
	return rulesWithCustom(enabled, custom, bypassCN, geoReady, "")
}

func rulesWithCustom(enabled []string, custom customRules, bypassCN, geoReady bool, hostProcessName string) []string {
	self := clashscript.OwnProcess(runtime.GOOS, runtime.GOARCH)
	rules := append([]string(nil), custom.protected...)
	rules = append(rules,
		"IP-CIDR,127.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR6,::1/128,DIRECT,no-resolve",
		"IP-CIDR,10.0.0.0/8,DIRECT,no-resolve",
		"IP-CIDR,172.16.0.0/12,DIRECT,no-resolve",
		"IP-CIDR,192.168.0.0/16,DIRECT,no-resolve",
		"PROCESS-NAME,"+self+","+mihomo.AIGroupName,
	)
	seenProc := map[string]bool{self: true}
	if name := strings.TrimSpace(hostProcessName); name != "" && !seenProc[name] && !strings.ContainsAny(name, ",\r\n/\\") {
		rules = append(rules, "PROCESS-NAME,"+name+","+mihomo.AIGroupName)
		seenProc[name] = true
	}
	rules = append(rules, custom.ordinary...)
	managed := orderedEnabledApps(enabled)
	for _, id := range managed {
		set := clashscript.AppRules[id]
		for _, name := range set.Processes {
			if seenProc[name] {
				continue
			}
			seenProc[name] = true
			rules = append(rules, "PROCESS-NAME,"+name+","+mihomo.AIGroupName)
		}
	}
	// Domain routing also applies to browsers with no managed IDEs.
	seenDomain := map[string]bool{}
	for _, id := range clashscript.AppIDs {
		for _, domain := range clashscript.AppRules[id].DomainSuffixes {
			// Keep the broad Google API fallback scoped to managed Antigravity.
			if domain == "googleapis.com" && !slices.Contains(managed, "antigravity") {
				continue
			}
			if seenDomain[domain] {
				continue
			}
			seenDomain[domain] = true
			rules = append(rules, "DOMAIN-SUFFIX,"+domain+","+mihomo.AIGroupName)
		}
	}
	if bypassCN && geoReady {
		rules = append(rules,
			"GEOSITE,cn,DIRECT",
			"GEOSITE,geolocation-!cn,PROXY",
			"GEOIP,CN,DIRECT",
		)
	}
	rules = append(rules, "MATCH,"+ProxyGroupName)
	return rules
}

func appRouteRule(route AppRoute, chains []clashscript.Chain) (string, bool) {
	if !route.Enabled {
		return "", false
	}
	target := policyTarget(route.Policy, route.Node, route.Provider, route.ChainID, chains)
	if target == "" {
		return "", false
	}
	if strings.ContainsAny(route.AppRoot, "\r\n,") || strings.ContainsAny(route.ExeName, "\r\n,") {
		return "", false
	}
	if route.MatchMode == "dir" && strings.TrimSpace(route.AppRoot) != "" && !clashscript.SharedAppRoot(route.AppRoot) {
		root := strings.TrimRight(route.AppRoot, `/\`)
		pat := "(?i)^" + regexp.QuoteMeta(root) + `[\\/].*`
		return "PROCESS-PATH-REGEX," + pat + "," + target, true
	}
	name := strings.TrimSpace(route.ExeName)
	if name == "" {
		return "", false
	}
	return "PROCESS-NAME," + name + "," + target, true
}

// orderedEnabledApps returns known app ids in AppIDs order, once each.
func orderedEnabledApps(ids []string) []string {
	on := map[string]bool{}
	for _, id := range ids {
		on[id] = true
	}
	var out []string
	for _, id := range clashscript.AppIDs {
		if on[id] {
			out = append(out, id)
		}
	}
	return out
}

func yamlSingle(s string) string {
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// AllocatePorts returns four distinct free TCP ports, starting at the requested values.
// Automatic allocation moves upward when a port is taken. Fixed ports
// must all be specified and available.
func AllocatePorts(p ConfigParams) (Ports, error) {
	if p.FixedPorts {
		ports := Ports{Mixed: p.MixedPort, Controller: p.ControllerPort, AIDedicated: p.AIDedicatedPort, SpeedTest: p.SpeedTestPort}
		return ports, ports.CheckAvailable(Ports{})
	}
	mixedStart := p.MixedPort
	if mixedStart == 0 {
		mixedStart = DefaultMixedPort
	}
	ctrlStart := p.ControllerPort
	if ctrlStart == 0 {
		ctrlStart = DefaultControllerPort
	}
	aiStart := p.AIDedicatedPort
	if aiStart == 0 {
		aiStart = DefaultAIDedicatedPort
	}
	speedStart := p.SpeedTestPort
	if speedStart == 0 {
		speedStart = DefaultSpeedTestPort
	}
	mixed, err := firstFree(mixedStart, nil)
	if err != nil {
		return Ports{}, err
	}
	ctrl, err := firstFree(ctrlStart, map[int]bool{mixed: true})
	if err != nil {
		return Ports{}, err
	}
	ai, err := firstFree(aiStart, map[int]bool{mixed: true, ctrl: true})
	if err != nil {
		return Ports{}, err
	}
	speed, err := firstFree(speedStart, map[int]bool{mixed: true, ctrl: true, ai: true})
	if err != nil {
		return Ports{}, err
	}
	return Ports{Mixed: mixed, Controller: ctrl, AIDedicated: ai, SpeedTest: speed}, nil
}

func firstFree(start int, skip map[int]bool) (int, error) {
	if start < 1 || start > 65535 {
		return 0, fmt.Errorf("port %d out of range", start)
	}
	for i := 0; i < 200; i++ {
		port := start + i
		if port > 65535 {
			break
		}
		if skip[port] {
			continue
		}
		if portFree(port) {
			return port, nil
		}
	}
	return 0, fmt.Errorf("no free port from %d", start)
}

func portFree(port int) bool {
	ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
	if err != nil {
		return false
	}
	_ = ln.Close()
	return true
}
