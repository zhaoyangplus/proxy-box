package app

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"proxy-box/internal/diagnostics"
	"proxy-box/internal/web"
)

func (a *appRuntime) handleDiagnostics(rw http.ResponseWriter, r *http.Request) {
	if a == nil || a.core == nil || !a.core.Status().Running {
		writeUserErr(rw, errors.New("内核未运行，无法诊断"))
		return
	}
	channel, explicit, err := diagRequest(r)
	if err != nil {
		writeUserErr(rw, err)
		return
	}
	if !explicit && !backgroundNetworkPermissions().HealthChecks {
		web.WriteJSON(rw, http.StatusForbidden, map[string]string{"error": "后台联网诊断已关闭，请手动开始诊断"})
		return
	}
	port := a.core.Status().Ports.AIDedicated
	if channel == "daily" {
		port = a.core.Status().Ports.Mixed
	}
	if port <= 0 {
		writeUserErr(rw, errors.New("内核端口未知，无法诊断"))
		return
	}
	run := diagnostics.RunDiagnostics
	if a.runDiag != nil {
		run = a.runDiag
	}
	rep := run("内置内核", "127.0.0.1", port)
	rep.Channel = channel
	rep.Port = port
	web.WriteJSON(rw, http.StatusOK, rep)
}

func diagRequest(r *http.Request) (string, bool, error) {
	ch := ""
	if r.URL != nil {
		ch = strings.TrimSpace(r.URL.Query().Get("channel"))
	}
	explicit := false
	if r.Body != nil && (r.Method == http.MethodPost || r.Method == http.MethodPut) {
		var body struct {
			Channel       string `json:"channel"`
			UserInitiated bool   `json:"userInitiated"`
		}
		err := json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&body)
		if err != nil && !errors.Is(err, io.EOF) {
			return "", false, errors.New("请求格式不正确")
		}
		if ch == "" {
			ch = body.Channel
		}
		explicit = r.Method == http.MethodPost && body.UserInitiated
	}
	switch strings.ToLower(strings.TrimSpace(ch)) {
	case "", "ai":
		return "ai", explicit, nil
	case "daily":
		return "daily", explicit, nil
	default:
		return "", false, errors.New("诊断通道只能是 ai 或 daily")
	}
}
