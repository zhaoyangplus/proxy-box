package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"proxy-box/internal/configstore"
	"proxy-box/internal/launcher"
	"proxy-box/internal/web"
)

var openAppOrPathFn = launcher.OpenAppOrPath
var openURLFn = launcher.OpenURL

func handleOpenBackups(rw http.ResponseWriter, r *http.Request) {
	dir, err := configstore.BaseDir()
	if err != nil {
		writeErr(rw, err)
		return
	}
	if err := openAppOrPathFn(dir); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func handleOpenPath(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		Path   string `json:"path"`
		Parent bool   `json:"parent"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	target := strings.TrimSpace(req.Path)
	if target == "" {
		writeUserErr(rw, fmt.Errorf("路径为空"))
		return
	}
	target = filepath.Clean(target)
	if req.Parent {
		target = filepath.Dir(target)
	}
	if err := os.MkdirAll(target, 0755); err != nil {
		writeUserErr(rw, err)
		return
	}
	if err := openAppOrPathFn(target); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true})
}

func handleOpenURL(rw http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeErr(rw, err)
		return
	}
	if err := openURLFn(req.URL); err != nil {
		writeUserErr(rw, err)
		return
	}
	web.WriteJSON(rw, http.StatusOK, map[string]any{"ok": true})
}
