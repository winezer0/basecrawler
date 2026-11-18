package testfill

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/winezer0/basecrawler"
	"github.com/winezer0/basecrawler/fetcher"
)

func TestSourceMapTemplateFilling(t *testing.T) {
	for _, tc := range []struct {
		raw, want string
		blocked   bool
	}{
		{"/api/items/EXPR", "/api/items/1", false},
		{"/api/items/EXPR?page=EXPR&size=EXPR", "/api/items/1?page=2&size=3", false},
		{"/api/items/EXPR?p={p}", "/api/items/1?p=2", false},
		{"/api/items/a%2Fb", "/api/items/a%2Fb", false},
		{"/api/items/%7Bid%7D?q=%7Bquery%7D", "/api/items/1?q=sample-1", false},
		{"/api/items/{id}?next={callback}", "/api/items/1?next=https%3A%2F%2Fexample.com%2Fcallback", false},
		{"/api/items?EXPR", "", true},
		{"/api/items?EXPR=value", "", true},
		{"/api/EXPRsuffix", "", true},
	} {
		t.Run(tc.raw, func(t *testing.T) {
			got, reason := fillURLTemplate("https://example.test"+tc.raw, NewSeededSource(1))
			if (reason != "") != tc.blocked {
				t.Fatalf("got %s reason=%s, blocked=%t", got, reason, tc.blocked)
			}
			if !tc.blocked && got != "https://example.test"+tc.want {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestSourceMapTestfillSendAndFallback(t *testing.T) {
	var received []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received = append(received, r.Method+" "+r.URL.String())
		w.Header().Set("Content-Type", "text/html")
		w.Write([]byte("<html>SPA fallback</html>"))
	}))
	defer server.Close()
	results := []basecrawler.Result{
		{URL: server.URL + "/api/items/EXPR?page=EXPR", Method: "GET", Confidence: "template"},
		{URL: server.URL + "/api/items/EXPR?page=EXPR", Method: "POST", Confidence: "template", Params: []string{"name"}},
		{URL: server.URL + "/api/other/EXPR", Method: "GET", Confidence: "template"},
		{URL: server.URL + "/api/search?EXPR", Method: "GET", Confidence: "template"},
	}
	reqs := GenerateRequests(results, Config{CasesPerInterface: 1})
	f, err := fetcher.New(fetcher.Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cfs := SendRequests(context.Background(), reqs, SendOptions{Fetcher: f, AllowUnsafe: true})
	if len(received) != 3 {
		t.Fatalf("received %v, confirmations=%+v", received, cfs)
	}
	for _, raw := range received {
		if strings.Contains(raw, "EXPR") {
			t.Fatalf("sent placeholder: %s", raw)
		}
	}
	for i := 0; i < 3; i++ {
		if cfs[i].ResponseKind != "repeated_html" || cfs[i].BodySHA256 == "" {
			t.Fatalf("missing fallback evidence: %+v", cfs[i])
		}
	}
	if cfs[3].Sent || !strings.HasPrefix(cfs[3].SkipReason, "unresolved_template:") {
		t.Fatalf("unknown query was sent: %+v", cfs[3])
	}
	s := Summarize(cfs)
	if s.Sent != 3 || s.Unresolved != 1 || s.Filled != 3 {
		t.Fatalf("bad counts: %+v", s)
	}
}
