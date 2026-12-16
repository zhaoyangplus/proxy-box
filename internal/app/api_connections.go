package app

import (
	"context"
	"net/http"
	"slices"
	"time"

	"proxy-box/internal/configstore"
	"proxy-box/internal/web"
)

func (a *appRuntime) handleConnections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	mc, err := a.controller()
	if err != nil {
		writeUserErr(w, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2500*time.Millisecond)
	defer cancel()
	snap, err := mc.Connections(ctx)
	if err != nil {
		writeUserErr(w, err)
		return
	}
	if r.URL.Query().Get("summary") == "1" {
		web.WriteJSON(w, 200, map[string]any{"uploadTotal": snap.UploadTotal, "downloadTotal": snap.DownloadTotal, "count": len(snap.Connections)})
		return
	}
	cfg, _ := configstore.LoadConfig()
	for i := range snap.Connections {
		conn := &snap.Connections[i]
		for _, chain := range cfg.ProxyChains {
			if slices.Contains(conn.Chains, chain.Group()) {
				conn.ChainName = chain.Name
				for _, h := range chain.Hops {
					conn.ChainPath = append(conn.ChainPath, h.Node)
				}
				break
			}
		}
	}
	web.WriteJSON(w, 200, snap)
}
