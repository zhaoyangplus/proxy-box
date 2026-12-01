package tunservice

import (
	"bytes"
	"context"
	"net/http"
)

func httpNew(ctx context.Context, rawURL string, body []byte) (*http.Request, error) {
	return http.NewRequestWithContext(ctx, http.MethodPost, "http://"+trimHTTP(rawURL), bytes.NewReader(body))
}

func trimHTTP(raw string) string {
	if len(raw) > 7 && raw[:7] == "http://" {
		return raw[7:]
	}
	return raw
}
