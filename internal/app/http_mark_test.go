package app

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"testing"

	"proxy-box/internal/updater"
	"proxy-box/ui"
)

func TestActiveMarkRouteServesEmbeddedProfileMark(t *testing.T) {
	mux := newWebMux(nil, nil, updater.New("test-build"), nil, nil)

	get := httptest.NewRequest(http.MethodGet, "http://127.0.0.1/mark.png", nil)
	getRec := httptest.NewRecorder()
	mux.ServeHTTP(getRec, get)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /mark.png status = %d, want 200", getRec.Code)
	}
	if got := getRec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("Content-Type = %q, want image/png", got)
	}
	if !bytes.Equal(getRec.Body.Bytes(), ui.Mark()) {
		t.Fatal("served mark does not match the active build profile")
	}

	head := httptest.NewRequest(http.MethodHead, "http://127.0.0.1/mark.png", nil)
	headRec := httptest.NewRecorder()
	mux.ServeHTTP(headRec, head)
	if headRec.Code != http.StatusOK || headRec.Body.Len() != 0 {
		t.Fatalf("HEAD /mark.png = status %d, %d body bytes", headRec.Code, headRec.Body.Len())
	}
	if got := headRec.Header().Get("Content-Type"); got != "image/png" {
		t.Fatalf("HEAD Content-Type = %q, want image/png", got)
	}

	post := httptest.NewRequest(http.MethodPost, "http://127.0.0.1/mark.png", nil)
	postRec := httptest.NewRecorder()
	mux.ServeHTTP(postRec, post)
	if postRec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST /mark.png status = %d, want 405", postRec.Code)
	}
	if got := postRec.Header().Get("Allow"); got != "GET, HEAD" {
		t.Fatalf("Allow = %q, want GET, HEAD", got)
	}
}
