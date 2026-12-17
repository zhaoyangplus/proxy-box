//go:build stealth

package updater

import (
	"context"
	"errors"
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
	if !errors.Is(err, errUpdatesDisabled) || res != nil || u.LastCheck() != nil {
		t.Fatalf("unsupported check must not claim the build is current: %+v, %v", res, err)
	}
	if _, err := u.PrepareDownload(ctx, ""); !errors.Is(err, errUpdatesDisabled) {
		t.Fatalf("unsupported download returned %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("stealth build contacted the update endpoint %d times", hits.Load())
	}
}
