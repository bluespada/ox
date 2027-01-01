package mcp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type captureRT struct{ ua string }

func (c *captureRT) RoundTrip(req *http.Request) (*http.Response, error) {
	c.ua = req.Header.Get("User-Agent")
	if c.ua == "" {
		c.ua = req.UserAgent()
	}
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}")), Header: make(http.Header)}, nil
}

func TestShouldSendDefaultUserAgentWhenRequestHasNone(t *testing.T) {
	cap := &captureRT{}
	tr := &headerTransport{base: cap}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x.test/mcp", nil)
	_, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if cap.ua != "ox/1.0" {
		t.Fatalf("User-Agent = %q, want ox/1.0", cap.ua)
	}
}

func TestShouldKeepConfiguredUserAgentWhenSet(t *testing.T) {
	cap := &captureRT{}
	tr := &headerTransport{base: cap, headers: map[string]string{"User-Agent": "custom/9"}}
	req, _ := http.NewRequestWithContext(context.Background(), http.MethodGet, "https://x.test/mcp", nil)
	_, err := tr.RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	if cap.ua != "custom/9" {
		t.Fatalf("User-Agent = %q, want custom/9", cap.ua)
	}
}

func TestShouldSendUserAgentWhenProbingChallenge(t *testing.T) {
	var gotUA string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotUA = r.Header.Get("User-Agent")
		if gotUA == "" {
			gotUA = r.UserAgent()
		}
		w.Header().Set("WWW-Authenticate", `Bearer resource_metadata="https://x.test/.well-known/oauth-protected-resource", scope="x"`)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()

	ch, asked, err := probeChallenge(context.Background(), srv.URL, srv.Client())
	if err != nil || !asked || ch == nil {
		t.Fatalf("probe = %+v asked=%v err=%v", ch, asked, err)
	}
	if gotUA != "ox/1.0" {
		t.Fatalf("probe User-Agent = %q, want ox/1.0", gotUA)
	}
}
