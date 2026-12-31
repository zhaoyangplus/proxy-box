package mihomo

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"proxy-box/internal/clashscript"
)

func TestRankingAndCooldown(t *testing.T) {
	var stable, bad proxyItem
	json.Unmarshal([]byte(`{"history":[{"delay":90},{"delay":93},{"delay":94},{"delay":95}]}`), &stable)
	json.Unmarshal([]byte(`{"history":[{"delay":1000},{"delay":0},{"delay":0},{"delay":0}]}`), &bad)
	opt := PickOptions{Group: AIGroupName}
	if rankNode("A", stable, 96, opt).Score <= rankNode("B", bad, 32, opt).Score {
		t.Fatal("unstable node won")
	}
	daily := PickOptions{Group: "PROXY", Speed: map[string]float64{"A": 25, "B": .2}}
	if rankNode("A", stable, 110, daily).Score <= rankNode("B", stable, 90, daily).Score {
		t.Fatal("speed ignored")
	}
	ranks := []Rank{{Name: "best", Score: 80}, {Name: "current", Score: 72}}
	opt.Automatic = true
	opt.Cooldown = 3 * time.Minute
	opt.MinGain = 5
	opt.LastSwitch = time.Now()
	if v, _ := winner(ranks, "current", opt); v.Name != "current" {
		t.Fatal("cooldown ignored")
	}
	if v, _ := winner(ranks, "failed", opt); v.Name != "best" {
		t.Fatal("failure must bypass cooldown")
	}
	opt.LastSwitch = time.Time{}
	ranks[1].Score = 78
	if v, _ := winner(ranks, "current", opt); v.Name != "current" {
		t.Fatal("switched without meaningful gain")
	}
}

func TestAutomaticRechecksCachedShortlist(t *testing.T) {
	for _, tc := range []struct {
		name      string
		fresh     bool
		cooldown  bool
		responses map[string]int
		want      string
		wantError bool
	}{
		{"second choice passes", false, false, map[string]int{"B": 60, "C": 100}, "B", false},
		{"fresh scores change order", false, false, map[string]int{"A": 190, "C": 60}, "C", false},
		{"new gain too small", false, false, map[string]int{"A": 490}, "old", false},
		{"fourth place cannot bypass checks", false, false, nil, "old", true},
		{"fresh group needs no recheck", true, false, nil, "A", false},
		{"cooldown needs no recheck", false, true, nil, "old", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var mu sync.Mutex
			selected := "old"
			var probes []string
			writes := 0
			delays := map[string]int{"old": 500, "A": 10, "B": 20, "C": 30, "D": 40, "HK": 1}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch {
				case r.URL.Path == "/proxies":
					p := map[string]proxyItem{}
					for name := range delays {
						p[name] = proxyItem{Name: name, Type: "Vless"}
					}
					p[AIGroupName] = proxyItem{Name: AIGroupName, Type: "Selector", Now: selected, All: []string{"old", "A", "B", "C", "D", "HK"}}
					json.NewEncoder(w).Encode(proxiesResponse{Proxies: p})
				case strings.HasSuffix(r.URL.Path, "/delay"):
					name := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/proxies/"), "/delay")
					probes = append(probes, name)
					if r.URL.Query().Get("url") != "https://test.invalid/health" {
						t.Error("configured test URL was not used")
					}
					if d := tc.responses[name]; d > 0 {
						json.NewEncoder(w).Encode(map[string]int{"delay": d})
					} else {
						w.WriteHeader(http.StatusGatewayTimeout)
					}
				case r.Method == http.MethodPut:
					var req struct{ Name string }
					json.NewDecoder(r.Body).Decode(&req)
					selected = req.Name
					writes++
					w.WriteHeader(http.StatusNoContent)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			mc := NewClient(srv.URL, "")
			mc.SetDelayTestURL("https://test.invalid/health")
			opt := PickOptions{Group: AIGroupName, Automatic: true, Delays: delays, FreshDelays: tc.fresh, MinGain: 5}
			if tc.cooldown {
				opt.Cooldown, opt.LastSwitch = time.Minute, time.Now()
			}
			result, err := mc.Optimize(t.Context(), opt)
			mu.Lock()
			defer mu.Unlock()
			if (err != nil) != tc.wantError || result == nil || result.PreviousNode != "old" || selected != tc.want || (writes > 0) != (tc.want != "old") {
				t.Fatalf("result=%+v error=%v selected=%s writes=%d", result, err, selected, writes)
			}
			if tc.wantError && !strings.Contains(result.Reason, "复测") {
				t.Fatal(result.Reason)
			}
			if d := tc.responses[tc.want]; d != 0 && result.DelayMs != d {
				t.Fatalf("fresh delay=%d, result=%+v", d, result)
			}
			slices.Sort(probes)
			if tc.fresh || tc.cooldown {
				if len(probes) != 0 {
					t.Fatal("unnecessary recheck", probes)
				}
			} else if !slices.Equal(probes, []string{"A", "B", "C"}) {
				t.Fatal("wrong shortlist", probes)
			}
		})
	}
}

func TestHeartbeatResolvesActualNodeAndIgnoresStaleAutoResults(t *testing.T) {
	for _, target := range []string{"DIRECT", "REJECT", clashscript.ChainPrefix + "a", "automatic", "changed"} {
		t.Run(target, func(t *testing.T) {
			var mu sync.Mutex
			leaf := "A"
			calls := 0
			auto := target == "automatic" || target == "changed"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				defer mu.Unlock()
				switch r.URL.Path {
				case "/proxies/" + AIGroupName:
					current := target
					if auto {
						current = AIAutoName
					}
					json.NewEncoder(w).Encode(map[string]string{"now": current})
				case "/proxies/" + AIAutoName:
					json.NewEncoder(w).Encode(map[string]string{"now": leaf})
				case "/proxies":
					selection := target
					if auto {
						selection = AIAutoName
					}
					json.NewEncoder(w).Encode(proxiesResponse{Proxies: map[string]proxyItem{
						AIGroupName: {Name: AIGroupName, Type: "Selector", Now: selection},
						AIAutoName:  {Name: AIAutoName, Type: "URLTest", Now: leaf},
					}})
				case "/proxies/A/delay":
					calls++
					if target == "changed" {
						leaf = "B"
					}
					json.NewEncoder(w).Encode(map[string]int{"delay": 18})
				case "/providers/proxies":
					http.NotFound(w, r)
				default:
					t.Errorf("unexpected heartbeat request %s", r.URL.Path)
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			result, err := NewClient(srv.URL, "").ProbeChannel(t.Context(), AIGroupName, false)
			mu.Lock()
			defer mu.Unlock()
			if err != nil || (auto && calls != 1) || (!auto && calls != 0) || result.Delays != nil {
				t.Fatalf("result=%+v error=%v calls=%d", result, err, calls)
			}
			if target == "automatic" {
				if result.Node != "A" || result.Delay != 18 {
					t.Fatal(result)
				}
			} else if result.Node != "" {
				t.Fatalf("inactive or changed node reported: %+v", result)
			}
		})
	}
}

func TestHeartbeatDistinguishesControllerErrorsFromOfflineResults(t *testing.T) {
	for _, status := range []int{http.StatusInternalServerError, http.StatusGatewayTimeout, http.StatusOK} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/proxies":
				json.NewEncoder(w).Encode(proxiesResponse{Proxies: map[string]proxyItem{
					"PROXY": {Name: "PROXY", Type: "Selector", Now: "A", All: []string{"A"}},
					"A":     {Name: "A", Type: "Http"},
				}})
			case "/proxies/PROXY":
				json.NewEncoder(w).Encode(map[string]string{"now": "A"})
			case "/group/PROXY/delay", "/proxies/A/delay":
				w.WriteHeader(status)
				if status == http.StatusOK {
					w.Write([]byte("invalid-json"))
				}
			default:
				http.NotFound(w, r)
			}
		}))
		mc := NewClient(srv.URL, "")
		for _, full := range []bool{false, true} {
			probe, err := mc.ProbeChannel(t.Context(), "PROXY", full)
			if status == http.StatusGatewayTimeout {
				if err != nil || probe.Node != "A" || probe.Delay != 0 {
					t.Errorf("full=%t real timeout: %+v %v", full, probe, err)
				}
			} else if err == nil || probe.Node != "" {
				t.Errorf("full=%t HTTP %d reported a failed node: %+v %v", full, status, probe, err)
			}
		}
		srv.Close()
	}
}

func TestSmartRoutingConfirmation(t *testing.T) {
	for _, mode := range []string{"refuse", "stale", "ok", "check", "daily"} {
		t.Run(mode, func(t *testing.T) {
			group := "PROXY"
			if mode != "daily" {
				group = AIGroupName
			}
			selected := "SG"
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.URL.Path == "/proxies":
					json.NewEncoder(w).Encode(map[string]any{"proxies": map[string]any{group: map[string]any{"name": group, "type": "Selector", "now": selected, "all": []string{"DIRECT", "HK", "JP", "SG"}}, "HK": map[string]string{"name": "HK"}, "JP": map[string]string{"name": "JP"}, "SG": map[string]string{"name": "SG"}, "DIRECT": map[string]string{"name": "DIRECT"}}})
				case strings.HasPrefix(r.URL.Path, "/group/"):
					json.NewEncoder(w).Encode(map[string]int{"DIRECT": 1, "HK": 5, "JP": 40, "SG": 200})
				case strings.HasSuffix(r.URL.Path, "/delay"):
					if mode != "check" || r.URL.Query().Get("url") != "https://api.openai.com/" {
						t.Error("unexpected probe")
					}
					if strings.Contains(r.URL.Path, "SG") {
						json.NewEncoder(w).Encode(map[string]int{"delay": 150})
					} else {
						http.Error(w, "", 504)
					}
				case r.Method == "PUT":
					if r.URL.Path != "/proxies/"+group {
						t.Error("wrong selector")
					}
					if mode == "refuse" {
						http.Error(w, "", 500)
						return
					}
					var data struct{ Name string }
					json.NewDecoder(r.Body).Decode(&data)
					if mode != "stale" {
						selected = data.Name
					}
					w.WriteHeader(204)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()
			result, err := NewClient(srv.URL, "").Optimize(t.Context(), PickOptions{Group: group, CheckService: mode == "check"})
			if mode == "refuse" || mode == "stale" {
				if err == nil {
					t.Fatalf("false success %+v", result)
				}
				return
			}
			want := map[string]string{"daily": "HK", "check": "SG", "ok": "JP"}[mode]
			if err != nil || result.SelectedNode != want || selected != want {
				t.Fatalf("got %+v err=%v selected=%q", result, err, selected)
			}
		})
	}
}

func TestIndependentSwitchThresholdsAndZeroValues(t *testing.T) {
	ranks := []Rank{{Name: "best", Score: 80.1}, {Name: "current", Score: 75.1}}
	opt := PickOptions{Automatic: true, LastSwitch: time.Now().Add(-time.Minute), Cooldown: 2 * time.Minute, MinGain: 5}
	if got, _ := winner(ranks, "current", opt); got.Name != "current" {
		t.Fatal("ignored custom cooldown")
	}
	opt.Cooldown = 0
	if got, _ := winner(ranks, "current", opt); got.Name != "best" {
		t.Fatal("exact improvement or zero cooldown blocked")
	}
	opt.MinGain = 6
	if got, _ := winner(ranks, "current", opt); got.Name != "current" {
		t.Fatal("ignored custom minimum gain")
	}
	opt.MinGain = 0
	if got, _ := winner(ranks, "current", opt); got.Name != "best" {
		t.Fatal("zero threshold should allow switching")
	}
	opt.Automatic = false
	opt.MinGain = 30
	opt.Cooldown = 30 * time.Minute
	if got, _ := winner(ranks, "current", opt); got.Name != "best" {
		t.Fatal("user-requested pick should bypass thresholds")
	}
}
