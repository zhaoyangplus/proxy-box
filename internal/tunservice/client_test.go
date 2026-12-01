package tunservice

import (
	"net/http"
	"testing"
	"time"
)

func TestLoopbackClientIgnoresProxy(t *testing.T) {
	if loopbackClient.Timeout != 5*time.Second {
		t.Fatalf("timeout %s", loopbackClient.Timeout)
	}
	transport, ok := loopbackClient.Transport.(*http.Transport)
	if !ok || transport.Proxy != nil {
		t.Fatal("loopback client still uses a proxy")
	}
}
