//go:build stealth

package updater

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestStealthCheckLatestNeverContactsGitHub(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	u := New("v1.0.0")
	u.APIBaseURL = srv.URL
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	res, err := u.CheckLatest(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if res.HasUpdate {
		t.Fatalf("stealth build reported an update: %+v", res)
	}
	if hits.Load() != 0 {
		t.Fatalf("stealth build contacted the update endpoint %d times", hits.Load())
	}
}
