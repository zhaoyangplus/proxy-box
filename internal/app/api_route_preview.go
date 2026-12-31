package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"proxy-box/internal/clashscript"
	"proxy-box/internal/configstore"
	"proxy-box/internal/core"
	"proxy-box/internal/mihomo"
	"proxy-box/internal/web"
)

// The submitted address is only a matcher input. The optional lookup reads
// existing group choices from the local controller and never probes a target.
func (a *appRuntime) handleRoutePreview(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		web.WriteJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "请使用 POST"})
		return
	}
	var req struct{ Target, Process, Channel string }
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 32<<10))
	if err != nil || json.Unmarshal(body, &req) != nil {
		writeErr(w, errors.New("模拟参数无效或过长"))
		return
	}
	cfg, err := configstore.LoadConfig()
	if err != nil {
		writeErr(w, errors.New("无法读取分流规则，请检查应用配置"))
		return
	}
	settings, err := configstore.LoadCoreSettings()
	if err != nil {
		writeErr(w, errors.New("无法读取内核设置"))
		return
	}
	st := core.Status{}
	if a.core != nil {
		st = a.core.Status()
	}
	params := a.coreParamsFrom(settings, cfg)
	if st.Running {
		if st.Mode != "" {
			params.Mode = st.Mode
		}
		if st.Ports.Mixed > 0 {
			params.MixedPort = st.Ports.Mixed
		}
		if st.Ports.AIDedicated > 0 {
			params.AIDedicatedPort = st.Ports.AIDedicated
		}
	}
	preview, err := core.PreviewRoute(params, req.Channel, req.Target, req.Process)
	if err != nil {
		writeUserErr(w, err)
		return
	}
	if !st.Running {
		preview.Notes = append(preview.Notes, "内核未运行，结果基于已保存的规则。")
	}
	if preview.Target != "" && preview.Target != core.DirectName && preview.Target != "REJECT" {
		var choices map[string]mihomo.RouteChoice
		if st.Running {
			if mc, err := a.controller(); err == nil {
				ctx, cancel := context.WithTimeout(r.Context(), 1500*time.Millisecond)
				defer cancel()
				choices, _ = mc.RouteSnapshot(ctx)
			}
		}
		explainRouteChoice(&preview, params, choices, st.Running)
	}
	web.WriteJSON(w, http.StatusOK, struct {
		core.RoutePreview
		Running bool `json:"running"`
	}{preview, st.Running})
}

func explainRouteChoice(out *core.RoutePreview, params core.ConfigParams, choices map[string]mihomo.RouteChoice, running bool) {
	choice, known := choices[out.Target]
	// The leaf alone cannot reveal a rejected entry hop behind nested
	// selectors such as GLOBAL -> PROXY -> PB-CHAIN-x.
	seen := map[string]bool{}
	var chainID string
	for name := out.Target; name != ""; name = choices[name].Selected {
		if seen[name] {
			known = false
			break
		}
		seen[name] = true
		if id, bound := strings.CutPrefix(name, clashscript.ChainPrefix); bound {
			chainID = id
			break
		}
	}
	chain, isChain := clashscript.FindChain(params.Chains, chainID)
	blocked := choice.Leaf == "REJECT"
	if isChain {
		for i := range chain.Hops {
			step, ok := choices[core.ChainStep(chain, i)]
			blocked = blocked || step.Leaf == "REJECT" || step.Selected == "REJECT"
			known = known && ok && step.Leaf != "" && step.Leaf != "COMPATIBLE"
		}
	}
	if !known && (out.PinProvider != "" || isChain) {
		if subs, err := configstore.LoadSubscriptions(); err == nil {
			missing := func(id string) bool {
				return !slices.ContainsFunc(subs, func(s configstore.Subscription) bool { return s.Enabled && s.ID == id })
			}
			blocked = blocked || (out.PinProvider != "" && missing(out.PinProvider))
			for _, h := range chain.Hops {
				blocked = blocked || missing(h.Provider)
			}
		}
	}
	switch {
	case blocked:
		out.Notes = append(out.Notes, "策略「"+out.Policy+"」当前不可用，请检查绑定的订阅、节点或链路。")
		out.Policy = "阻止连接"
	case !known || choice.Leaf == "" || choice.Leaf == "COMPATIBLE":
		if running || out.PinProvider != "" || isChain {
			out.Notes = append(out.Notes, "暂时无法确认出口节点，结果仅表示配置的策略。")
		}
	case isChain && len(chain.Hops) > 0:
		out.Notes = append(out.Notes, "当前链路「"+clashscript.DiagnosticLabel(chain.Name, params.Secret)+"」的出口节点为 "+clashscript.DiagnosticLabel(chain.Hops[len(chain.Hops)-1].Node, params.Secret)+"。")
	case choice.Leaf == core.DirectName:
		out.Notes = append(out.Notes, "该策略组当前选择直连。")
	default:
		out.Notes = append(out.Notes, "当前出口节点为 "+clashscript.DiagnosticLabel(choice.Leaf, params.Secret)+"。")
	}
}
