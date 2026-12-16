package clashscript

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"proxy-box/internal/brand"
)

// ChainPrefix is the generated proxy-group prefix for the active build profile.
var ChainPrefix = brand.Current().ChainPrefix

var chainKey = regexp.MustCompile("^[a-z0-9_-]{1,64}$")

type Hop struct {
	Provider string `json:"provider"`
	Node     string `json:"node"`
}

type Chain struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Hops        []Hop  `json:"hops"`
	UDPMode     string `json:"udpMode"`
	AutoTCPOnly bool   `json:"autoTCPOnly,omitempty"`
}

func ValidChainID(id string) bool { return chainKey.MatchString(id) }
func (c Chain) Group() string     { return ChainPrefix + c.ID }

func (c Chain) Validate() error {
	if !ValidChainID(c.ID) || strings.TrimSpace(c.Name) == "" || utf8.RuneCountInString(c.Name) > 64 || strings.ContainsAny(c.Name, "\r\n\x00") {
		return errors.New("请填写 1～64 个字符的链路名称")
	}
	if len(c.Hops) < 2 || len(c.Hops) > 4 {
		return errors.New("请为链路选择 2～4 个节点")
	}
	if c.UDPMode != "" && c.UDPMode != "auto" && c.UDPMode != "off" && c.UDPMode != "on" {
		return errors.New("UDP 设置无效")
	}
	seen := map[Hop]bool{}
	for i, h := range c.Hops {
		if !chainKey.MatchString(h.Provider) || !ValidNode(h.Node) || strings.HasPrefix(h.Node, ChainPrefix) {
			return fmt.Errorf("请重新选择第 %d 个节点", i+1)
		}
		if seen[h] {
			return errors.New("同一个节点只能使用一次，请换一个节点")
		}
		seen[h] = true
	}
	return nil
}

func FindChain(chains []Chain, id string) (Chain, bool) {
	for _, c := range chains {
		if c.ID == id {
			return c, true
		}
	}
	return Chain{}, false
}
