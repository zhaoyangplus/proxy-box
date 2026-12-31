package diagnostics

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
)

type probeTransport func(*http.Request) (*http.Response, error)

func (f probeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestEndpointAdviceSeparatesTransportFromServiceResponse(t *testing.T) {
	for _, tc := range []struct {
		status              int
		body, level, advice string
	}{
		{401, "", "ok", "账号权限"},
		{403, "unsupported country", "warn", "地区限制"},
		{403, "forbidden", "warn", "访问权限"},
		{429, "", "warn", "限流"},
		{503, "", "warn", "上游网关"},
	} {
		client := &http.Client{Transport: probeTransport(func(*http.Request) (*http.Response, error) {
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body + " private-body"))}, nil
		})}
		item := probeEndpoint(t.Context(), client, "test", "test", "https://service.invalid/")
		if item.Status != tc.level || !strings.Contains(item.Detail, tc.advice) || strings.Contains(item.Detail, "private-body") {
			t.Fatalf("HTTP %d: %+v", tc.status, item)
		}
	}
}

func TestFailureAdviceDoesNotEchoURLsOrPaths(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want string
	}{
		{&net.DNSError{Err: "private", Name: "private.invalid"}, "DNS"},
		{errors.New("TLS certificate failure at /private/file"), "证书"},
		{context.DeadlineExceeded, "超时"},
		{errors.New("GET https://private.invalid/?token=test"), "分流"},
	} {
		if got := failureAdvice(tc.err); !strings.Contains(got, tc.want) || strings.Contains(got, "private") {
			t.Fatalf("unsafe or missing advice %s", got)
		}
	}
}
