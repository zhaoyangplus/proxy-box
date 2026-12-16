// Package web provides HTTP session and request handling for both application hosts.
package web

import (
	"net"
	"net/http"
)

// StartLocal serves the desktop UI on a private loopback port and returns its bootstrap URL.
func StartLocal(mux http.Handler) (string, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	token, err := NewSessionToken()
	if err != nil {
		_ = ln.Close()
		return "", err
	}
	guard := newAPIGuard(token, ln.Addr().String())
	go func() {
		_ = http.Serve(ln, guard.wrap(mux))
	}()
	return guard.bootstrapURL(), nil
}
