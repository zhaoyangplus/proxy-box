package web

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
)

// RestrictSettings keeps desktop launch paths, managed apps and user environment out of remote writes.
func RestrictSettings(save http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
		var fields map[string]json.RawMessage
		if err != nil || json.Unmarshal(body, &fields) != nil || fields == nil {
			writeGuardError(w, 400, "设置格式错误")
			return
		}
		for key := range fields {
			switch key {
			case "autoOptimizeNode", "autoOptimizeDaily", "dailyRouting", "aiRouting", "delayTestURL", "speedTestURL", "speedTestMaxMB", "backgroundNetwork":
			default:
				writeGuardError(w, 403, "服务器模式不支持该设置")
				return
			}
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		save(w, r)
	}
}
