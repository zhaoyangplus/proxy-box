package mihomo

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"testing"
)

// Measure the controller read and JSON decode without loopback scheduling noise.
type connectionResponse []byte

func (data connectionResponse) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != "GET" || req.URL.Path != "/connections" || req.Header.Get("Authorization") != "Bearer controller" {
		return nil, fmt.Errorf("unexpected controller request")
	}
	return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func connectionFixture(data []byte) *Client {
	c := NewClient("127.0.0.1:27891", "controller")
	c.client.Transport = connectionResponse(data)
	return c
}

func BenchmarkConnectionRead(b *testing.B) {
	for _, n := range []int{1000, 5000} {
		var out bytes.Buffer
		out.WriteString(`{"uploadTotal":1234567,"downloadTotal":7654321,"connections":[`)
		for i := range n {
			if i > 0 {
				out.WriteByte(',')
			}
			fmt.Fprintf(&out, `{"id":"row-%d","metadata":{"host":"api-%d.example.org","network":"tcp","type":"Mixed","process":"Editor.exe","processPath":"C:\\Apps\\Editor\\Editor.exe","sourceIP":"127.0.0.1","destinationIP":"192.0.2.1","destinationPort":"443"},"start":"2026-01-01T00:00:00Z","upload":200,"download":1200,"chains":["Tokyo","PROXY"],"rule":"DomainSuffix","rulePayload":"example.org"}`, i, i)
		}
		out.WriteString("]}")
		client := connectionFixture(out.Bytes())
		b.Run(fmt.Sprintf("%d/summary", n), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(out.Len()))
			for b.Loop() {
				s, err := client.ConnectionSummary(b.Context())
				if err != nil || s.Count != n || s.UploadTotal != 1234567 || s.DownloadTotal != 7654321 {
					b.Fatal("incorrect summary", err)
				}
			}
		})
		b.Run(fmt.Sprintf("%d/full", n), func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(out.Len()))
			for b.Loop() {
				s, err := client.Connections(b.Context())
				if err != nil || len(s.Connections) != n || s.UploadTotal != 1234567 || s.DownloadTotal != 7654321 {
					b.Fatal("incorrect snapshot", err)
				}
			}
		})
	}
}

func TestConnectionSummary(t *testing.T) {
	for _, tc := range []struct {
		array string
		want  int
	}{
		{"null", 0},
		{"[]", 0},
		{`[{"id":"1","metadata":{"host":"}],[ { escaped \""},"chains":["a","b"]},{"id":"2","nested":[{},{}]},{"id":"3"}]`, 3},
	} {
		client := connectionFixture([]byte(`{"connections":` + tc.array + `,"uploadTotal":9876543210,"extra":{"connections":[1,2]},"downloadTotal":42}`))
		got, err := client.ConnectionSummary(t.Context())
		if err != nil || got.Count != tc.want || got.UploadTotal != 9876543210 || got.DownloadTotal != 42 {
			t.Fatalf("%s got %+v %v", tc.array, got, err)
		}
		details, err := client.Connections(t.Context())
		if err != nil || len(details.Connections) != got.Count {
			t.Fatalf("details differ: %+v %v", details, err)
		}
	}
	for _, raw := range []string{`{"connections":[{}`, `{"connections":[1]}`, `{"connections":{}}`, `{"uploadTotal":"bad"}`, `{"connections":[]}{}`} {
		if _, err := connectionFixture([]byte(raw)).ConnectionSummary(t.Context()); err == nil {
			t.Fatalf("malformed response accepted: %s", raw)
		}
	}
}

func TestConnectionPathRuleIdentity(t *testing.T) {
	client := connectionFixture([]byte(`{"connections":[
		{"rule":"ProcessPathRegex","rulePayload":"private-A"},
		{"rule":"ProcessPathRegex","rulePayload":"private-B"},
		{"rule":"PROCESS-PATH-REGEX","rulePayload":"private-A"},
		{"rule":"Domain","rulePayload":"example.org","ruleId":"private-C"}
	]}`))
	snap, err := client.Connections(t.Context())
	if err != nil || len(snap.Connections) != 4 {
		t.Fatal(err, snap)
	}
	rows := snap.Connections
	if rows[0].RuleID == "" || rows[0].RuleID != rows[2].RuleID || rows[0].RuleID == rows[1].RuleID || rows[3].RuleID != "" || rows[3].RulePayload != "example.org" {
		t.Fatal(rows)
	}
	if encoded, err := json.Marshal(snap); err != nil || bytes.Contains(encoded, []byte("private")) {
		t.Fatal("private rule exposed")
	}
}
