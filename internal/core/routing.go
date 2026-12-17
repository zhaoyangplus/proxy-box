package core

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"proxy-box/internal/brand"
	"proxy-box/internal/clashscript"
	"proxy-box/internal/mihomo"
)

const (
	proxyOnlyGroupName   = "PB-PROXY-ONLY"
	proxyOnlyExcludeType = "direct|dns|reject|rejectdrop|pass|passrule|compatible|rematch"
)

// ErrProxyOnlyRequiresRule is returned before a mode change can bypass protected routes.
var ErrProxyOnlyRequiresRule = errors.New("启用「仅走代理（失败即拒绝）」规则时必须使用规则分流")

// HasProxyOnlyRoutes reports whether a configured rule requires fail-closed routing.
func (p ConfigParams) HasProxyOnlyRoutes() bool {
	for _, route := range p.AppRoutes {
		if route.Enabled && route.Policy == clashscript.PolicyProxyOnly {
			return true
		}
	}
	for _, route := range p.SiteRoutes {
		if route.Enabled && route.Policy == clashscript.PolicyProxyOnly {
			return true
		}
	}
	return false
}

type nodePin struct{ node, provider string }

func (p nodePin) group() string {
	sum := sha256.Sum256([]byte(p.provider + "\x00" + p.node))
	return fmt.Sprintf("%s%x", brand.Current().PinPrefix, sum[:10])
}

func policyTarget(policy, node, provider, chainID string, chains []clashscript.Chain) string {
	switch policy {
	case "chain":
		if c, ok := clashscript.FindChain(chains, chainID); ok {
			return c.Group()
		}
		return "REJECT"
	case "direct":
		return DirectName
	case "proxy":
		return ProxyGroupName
	case clashscript.PolicyProxyOnly:
		return proxyOnlyGroupName
	case "dedicated":
		return mihomo.AIGroupName
	case "node":
		if clashscript.ValidNode(node) && providerIDRe.MatchString(provider) {
			return (nodePin{node, provider}).group()
		}
	}
	return ""
}

type customRules struct {
	protected, ordinary []string
	pins                []nodePin
}

func customRouting(params ConfigParams) (customRules, error) {
	var rules customRules
	seen := map[nodePin]bool{}
	add := func(rule, policy, node, provider string) {
		if policy == clashscript.PolicyProxyOnly {
			rules.protected = append(rules.protected, rule)
			return
		}
		rules.ordinary = append(rules.ordinary, rule)
		pin := nodePin{node, provider}
		if policy == "node" && !seen[pin] {
			seen[pin] = true
			rules.pins = append(rules.pins, pin)
		}
	}
	for _, app := range params.AppRoutes {
		if !app.Enabled {
			continue
		}
		if rule, ok := appRouteRule(app, params.Chains); ok {
			add(rule, app.Policy, app.Node, app.Provider)
		} else if app.Policy == clashscript.PolicyProxyOnly {
			return customRules{}, errors.New("仅走代理需要有效的进程名或应用目录")
		} else if app.Policy == "node" || app.Policy == "chain" {
			return customRules{}, fmt.Errorf("无效的应用节点绑定")
		}
	}
	sites := make([]clashscript.SiteRoute, 0, len(params.SiteRoutes))
	for _, site := range params.SiteRoutes {
		if !site.Enabled {
			continue
		}
		if err := site.Normalize(); err != nil {
			return customRules{}, err
		}
		sites = append(sites, site)
	}
	// Most specific domain first; exact beats suffix at the same domain.
	sort.SliceStable(sites, func(i, j int) bool {
		a, b := sites[i], sites[j]
		if len(a.Domain) != len(b.Domain) {
			return len(a.Domain) > len(b.Domain)
		}
		return a.MatchMode < b.MatchMode
	})
	for _, site := range sites {
		target := policyTarget(site.Policy, site.Node, site.Provider, site.ChainID, params.Chains)
		if target == "" {
			return customRules{}, fmt.Errorf("无效的网站节点绑定")
		}
		kind := "DOMAIN"
		if site.MatchMode == "suffix" {
			kind = "DOMAIN-SUFFIX"
		}
		add(kind+","+site.Domain+","+target, site.Policy, site.Node, site.Provider)
	}
	return rules, nil
}

// Provider nodes cannot be referenced as static proxies. A singleton
// selector remains pinned even when the main selector changes.
func (p nodePin) write(b *strings.Builder, providers []ProviderSpec) {
	for _, s := range providers {
		if s.ID != p.provider {
			continue
		}
		name := s.NodePrefix(len(providers)) + p.node
		// mihomo uses a backtick to split multiple filter expressions.
		pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(name), "\x60", "\\x60") + "$"
		writeGroup(b, p.group(), "select", nil, []string{s.ID}, "", "")
		fmt.Fprintf(b, "    filter: %s\n    empty-fallback: REJECT\n    hidden: true\n", yamlSingle(pattern))
		return
	}
	writeGroup(b, p.group(), "select", []string{"REJECT"}, nil, "", "")
	b.WriteString("    hidden: true\n")
}
