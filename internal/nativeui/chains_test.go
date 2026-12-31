//go:build gio && !webonly

package nativeui

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"proxy-box/internal/clashscript"
)

func TestNativeChainHopValidation(t *testing.T) {
	h1 := clashscript.Hop{Provider: "one", Node: "US"}
	h2 := clashscript.Hop{Provider: "two", Node: "US"}
	var p chainsPage
	p.draft = clashscript.Chain{Hops: []clashscript.Hop{h1, h2}, UDPMode: "auto"}
	p.targets = []chainNode{{Hop: h1}, {Hop: h2}}
	p.index = map[clashscript.Hop]int{h1: 0, h2: 1}
	if _, err := p.payload(false); err == nil {
		t.Fatal("missing chain name")
	}
	if c, err := p.payload(true); err != nil || c.ID != "" || c.Name == "" {
		t.Fatalf("test draft %+v %v", c, err)
	}
	p.name.SetText("Example")
	p.targets[1].NeedsUDP = true
	if _, err := p.payload(false); err == nil {
		t.Fatal("UDP transport after TCP-only hop")
	}
	p.targets[0].UDP = true
	if _, err := p.payload(false); err != nil {
		t.Fatal(err)
	}
	p.draft.UDPMode = "on"
	if _, err := p.payload(false); err == nil {
		t.Fatal("forced UDP requires every hop to support UDP")
	}
	p.insert()
	p.insert()
	p.insert()
	if len(p.draft.Hops) != 4 || p.draft.Hops[3] != h2 {
		t.Fatalf("insertion changed exit: %v", p.draft.Hops)
	}
	p.draft.Hops = []clashscript.Hop{h1, h1}
	if _, err := p.payload(false); err == nil {
		t.Fatal("duplicate hop accepted")
	}
}

func TestNativeChainTestSaveAndUse(t *testing.T) {
	var saved, tested clashscript.Chain
	var selection string
	u := New(Host{Call: func(_ context.Context, method, path string, body []byte) ([]byte, error) {
		switch method + " " + path {
		case "GET /api/chains":
			return []byte(`{"chains":[]}`), nil
		case "GET /api/routes/targets":
			return []byte(`{"targets":[{"provider":"one","node":"US","subscription":"One"},{"provider":"two","node":"JP","subscription":"Two"}]}`), nil
		case "POST /api/chains/test":
			if err := json.Unmarshal(body, &tested); err != nil {
				return nil, err
			}
			return []byte(`{"ok":true,"delayMs":123,"exitIP":"192.0.2.7","region":"JP"}`), nil
		case "POST /api/chains":
			if err := json.Unmarshal(body, &saved); err != nil {
				return nil, err
			}
			return []byte(`{"ok":true,"id":"one","group":"PB-CHAIN-one"}`), nil
		case "POST /api/nodes/select":
			var req struct{ NodeName, Group string }
			if json.Unmarshal(body, &req) != nil || req.Group != "PROXY" {
				return nil, errors.New("wrong channel")
			}
			selection = req.NodeName
			return []byte(`{"ok":true,"message":"已切换"}`), nil
		case "POST /api/nodes/list", "GET /api/speedtest/status":
			return []byte(`{}`), nil
		case "GET /api/core/status":
			return []byte(`{"running":true}`), nil
		default:
			return nil, fmt.Errorf("unexpected path %s", path)
		}
	}})
	defer u.cancel()
	u.Core.Running = true
	u.Go("nodes")
	settleNodeJobs(t, u)
	clickNodeControl(t, u, "nodes.chains")
	clickNodeControl(t, u, "chains.add")
	p := &u.nodes.chains
	p.name.SetText("US-JP")
	clickNodeControl(t, u, "chains.hop.0.pick")
	clickNodeControl(t, u, "chains.target.one.US")
	clickNodeControl(t, u, "chains.hop.1.pick")
	clickNodeControl(t, u, "chains.target.two.JP")
	clickNodeControl(t, u, "chains.test")
	if selection != "" || p.testFailed || p.testResult == "" || tested.Name != "US-JP" {
		t.Fatal("probe changed route or failed")
	}
	clickNodeControl(t, u, "chains.apply")
	want := []clashscript.Hop{{Provider: "one", Node: "US"}, {Provider: "two", Node: "JP"}}
	if !slices.Equal(saved.Hops, want) || !slices.Equal(tested.Hops, want) || selection != "PB-CHAIN-one" || p.view != "" {
		t.Fatalf("save and use failed: %+v %q %q", saved, selection, p.view)
	}
}
