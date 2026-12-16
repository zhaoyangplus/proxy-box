package web

import (
	"encoding/json"
	"net/http"
)

// WriteJSON sends a JSON response with an explicit HTTP status.
func WriteJSON(rw http.ResponseWriter, code int, v any) {
	rw.Header().Set("Content-Type", "application/json; charset=utf-8")
	rw.WriteHeader(code)
	_ = json.NewEncoder(rw).Encode(v)
}
