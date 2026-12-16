package core

import (
	"fmt"
	"regexp"
	"strings"

	"proxy-box/internal/brand"
	"proxy-box/internal/clashscript"
)

// Each hop uses the original subscription cache with its own outbound options.
// Only the last selector is exposed to the two channels and routing rules.
type chainPlan struct {
	chain     clashscript.Chain
	providers map[string]ProviderSpec
	blocked   bool
}

func planChains(chains []clashscript.Chain, providers []ProviderSpec) ([]chainPlan, error) {
	byID := map[string]ProviderSpec{}
	for _, p := range providers {
		byID[p.ID] = p
	}
	seen := map[string]bool{}
	var plans []chainPlan
	for _, c := range chains {
		if err := c.Validate(); err != nil {
			return nil, err
		}
		if seen[c.ID] {
			return nil, fmt.Errorf("链路 ID 重复")
		}
		seen[c.ID] = true
		plan := chainPlan{chain: c, providers: byID}
		for _, h := range c.Hops {
			if _, ok := byID[h.Provider]; !ok {
				plan.blocked = true
			}
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

func ChainStep(c clashscript.Chain, i int) string {
	if i == len(c.Hops)-1 {
		return c.Group()
	}
	return fmt.Sprintf("%s%s-%d", brand.Current().HopPrefix, c.ID, i+1)
}

// ChainProvider names the isolated subscription used for a single hop.
func ChainProvider(c clashscript.Chain, i int) string {
	return brand.Current().SrcPrefix + ChainStep(c, i)
}

func (p chainPlan) writeProviders(b *strings.Builder, providerKey string) {
	if p.blocked {
		return
	}
	for i, h := range p.chain.Hops {
		key := ChainProvider(p.chain, i)
		source := p.providers[h.Provider]
		name := strings.ReplaceAll(regexp.QuoteMeta(h.Node), "\x60", "\\x60")
		// mihomo evaluates exclude-filter on original names, before adding prefixes.
		writeProviderFile(b, key, source.ID, providerKey)
		if source.Filter != "" {
			fmt.Fprintf(b, "    filter: %s\n", yamlSingle(source.Filter))
		}
		fmt.Fprintf(b, "    exclude-filter: %s\n", yamlSingle("^(?!"+name+"\\z)"))
		prev := ""
		if i > 0 {
			prev = ChainStep(p.chain, i-1)
		}
		fmt.Fprintf(b, "    override:\n      additional-prefix: %s\n      dialer-proxy: %s\n", yamlSingle(key+" "), yamlSingle(prev))
	}
}

func (p chainPlan) writeGroups(b *strings.Builder) {
	if p.blocked {
		writeGroup(b, p.chain.Group(), "select", []string{"REJECT"}, nil, "", "")
		b.WriteString("    hidden: true\n")
		return
	}
	for i := range p.chain.Hops {
		name := ChainStep(p.chain, i)
		writeGroup(b, name, "select", nil, []string{ChainProvider(p.chain, i)}, "", "")
		b.WriteString("    empty-fallback: REJECT\n    hidden: true\n")
		if i == len(p.chain.Hops)-1 && (p.chain.UDPMode == "off" || (p.chain.UDPMode != "on" && p.chain.AutoTCPOnly)) {
			b.WriteString("    disable-udp: true\n")
		}
	}
}
